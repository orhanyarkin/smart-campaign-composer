// Package campaign holds the campaign: its brief, its state, its audience rule and its
// copy, and the HTTP API over them (FR-BRF, FR-AUD, FR-CNT; SPEC §4.2 for the states).
package campaign

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// Status is a campaign state (SPEC §4.2).
type Status string

// The campaign states.
const (
	Draft         Status = "draft"
	AudienceReady Status = "audience_ready"
	ContentReady  Status = "content_ready"
	Approved      Status = "approved"
	Sending       Status = "sending"
	Completed     Status = "completed"
	// Cancelled is a scheduled send cancelled before the worker took its first message
	// (B-1, D-29). It is final.
	Cancelled Status = "cancelled"
)

// HasApproval reports whether a campaign in state s has its approval: approved,
// sending, completed or cancelled. Nothing approved can change after it (FR-APR-01),
// so every check of "approved" asks this one.
func (s Status) HasApproval() bool {
	return s == Approved || s == Sending || s == Completed || s == Cancelled
}

// Final reports whether a send in state s has ended: completed, or cancelled before
// it started. Nothing about it changes any more.
func (s Status) Final() bool { return s == Completed || s == Cancelled }

// Campaign is one campaign as the API returns it.
type Campaign struct {
	ID     string `json:"id"`
	Brief  string `json:"brief"`
	Status Status `json:"status"`
	// BriefRevision counts brief edits; a generation saves only over the revision it
	// started from.
	BriefRevision int `json:"brief_revision"`
	// Rule is the last validated audience rule, or nil.
	Rule              *segment.Rule `json:"rule"`
	RequestedChannels []string      `json:"requested_channels"`
	// Content is the last validated copy, or nil; ContentHash names it (FR-CNT-11).
	Content     *content.Content `json:"content"`
	ContentHash string           `json:"content_hash,omitempty"`
	// ContentEdited is copy the marketer edited after it was generated (FR-CNT-11).
	ContentEdited bool `json:"content_edited"`
	// ShortCode is the campaign's code, made at approval (A-13); empty before. The links
	// that go out are built from it.
	ShortCode string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// AudienceStageSeconds is how long an audience run may take (LLM_STAGE_TIMEOUT), so
	// the screen can show the elapsed time against it (FR-AUD-11). The API sets it; it is
	// not stored.
	AudienceStageSeconds int `json:"audience_stage_seconds"`
}

// MaxBriefRunes is the longest brief, counted in runes after trimming (FR-BRF-01).
const MaxBriefRunes = 2000

// The errors the API maps to a status and a code.
var (
	ErrNotFound     = errors.New("campaign not found")
	ErrInvalidBrief = errors.New("the brief must be 1 to 2000 characters after trimming")
	ErrApproved     = errors.New("the campaign is approved and cannot change")
	ErrBriefChanged = errors.New("the brief changed while the audience was being generated")
	ErrKeyReused    = errors.New("the idempotency key was used with another brief")
)

// CleanBrief trims the brief and checks its length (FR-BRF-01).
func CleanBrief(brief string) (string, error) {
	brief = strings.TrimSpace(brief)
	if n := utf8.RuneCountInString(brief); n == 0 || n > MaxBriefRunes {
		return "", ErrInvalidBrief
	}
	for _, r := range brief {
		// Line breaks and tabs are text; other control characters (NUL cannot even be
		// stored) and format characters such as a bidirectional override are not. The
		// joiners stay, since emoji sequences use them.
		switch {
		case r == '\n' || r == '\r' || r == '\t' || r == '‌' || r == '‍':
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return "", ErrInvalidBrief
		}
	}
	return brief, nil
}

// uuidText is the text form of a campaign id. An id in any other shape is not found,
// without a query.
var uuidText = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

const columns = "id::text, brief, status, brief_revision, audience_rule, requested_channels, content, coalesce(content_hash, ''), " +
	"content_edited, coalesce(short_code, ''), created_at, updated_at"

func scan(row pgx.Row) (Campaign, error) {
	var c Campaign
	var rule, copyJSON []byte
	if err := row.Scan(&c.ID, &c.Brief, &c.Status, &c.BriefRevision, &rule, &c.RequestedChannels, &copyJSON, &c.ContentHash,
		&c.ContentEdited, &c.ShortCode, &c.CreatedAt, &c.UpdatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Campaign{}, ErrNotFound
		}
		return Campaign{}, err
	}
	if rule != nil {
		// The stored rule was validated before it was saved; decode it strictly anyway.
		r, err := segment.Decode(rule)
		if err != nil {
			// Only validated rules are stored; the decoder's text is left out, since it can
			// repeat a key the model wrote.
			return Campaign{}, fmt.Errorf("campaign %s: the stored rule does not decode", c.ID)
		}
		c.Rule = &r
	}
	if copyJSON != nil {
		// Only validated copy is stored; it decodes strictly like any other.
		copyText, err := content.Decode(copyJSON)
		if err != nil {
			return Campaign{}, fmt.Errorf("campaign %s: the stored content does not decode", c.ID)
		}
		c.Content = &copyText
	}
	return c, nil
}

const (
	createSQL = "INSERT INTO campaigns (idempotency_key, brief, created_at, updated_at) VALUES ($1, $2, $3, $3) " +
		"ON CONFLICT (idempotency_key) DO NOTHING RETURNING " + columns
	byKeySQL = "SELECT " + columns + " FROM campaigns WHERE idempotency_key = $1"
	byIDSQL  = "SELECT " + columns + " FROM campaigns WHERE id = $1::uuid"
)

// Create makes a campaign for an idempotency key, or returns the one the key already
// made (FR-BRF-01, A-37). created is false for a repeat. The unique key makes this safe
// under concurrent requests: one insert wins, and the others read its row (NFR-CON-02).
// A repeat with another brief is ErrKeyReused.
func Create(ctx context.Context, db *pgxpool.Pool, key, brief string, now time.Time) (c Campaign, created bool, err error) {
	c, err = scan(db.QueryRow(ctx, createSQL, key, brief, now))
	if err == nil {
		return c, true, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Campaign{}, false, fmt.Errorf("creating the campaign: %w", err)
	}
	c, err = scan(db.QueryRow(ctx, byKeySQL, key))
	if err != nil {
		return Campaign{}, false, fmt.Errorf("reading the campaign of an idempotency key: %w", err)
	}
	if c.Brief != brief {
		return Campaign{}, false, ErrKeyReused
	}
	return c, false, nil
}

// Get returns a campaign by id.
func Get(ctx context.Context, db *pgxpool.Pool, id string) (Campaign, error) {
	if !uuidText.MatchString(id) {
		return Campaign{}, ErrNotFound
	}
	return scan(db.QueryRow(ctx, byIDSQL, id))
}

const updateBriefSQL = "UPDATE campaigns SET brief = $2, status = 'draft', audience_rule = NULL, " + clearContent + ", " +
	"requested_channels = '{}', brief_revision = brief_revision + 1, updated_at = $3 " +
	"WHERE id = $1::uuid AND status IN ('draft', 'audience_ready', 'content_ready') RETURNING " + columns

// UpdateBrief replaces the brief before approval. The campaign goes back to draft and
// its rule is discarded (FR-BRF-02, A-36); after approval it is ErrApproved.
func UpdateBrief(ctx context.Context, db *pgxpool.Pool, id, brief string, now time.Time) (Campaign, error) {
	if !uuidText.MatchString(id) {
		return Campaign{}, ErrNotFound
	}
	c, err := scan(db.QueryRow(ctx, updateBriefSQL, id, brief, now))
	if errors.Is(err, ErrNotFound) {
		return Campaign{}, whyUnchanged(ctx, db, id, 0)
	}
	return c, err
}

// clearContent drops the copy and stops a running content generation from saving: a
// new brief or audience makes both outdated (A-26, A-36, FR-CNT-12).
const clearContent = "content = NULL, content_hash = NULL, content_generation_id = NULL, content_edited = false"

const saveAudienceSQL = "UPDATE campaigns SET status = $3, audience_rule = $4, requested_channels = $5, " + clearContent + ", updated_at = $6 " +
	"WHERE id = $1::uuid AND brief_revision = $2 AND status IN ('draft', 'audience_ready', 'content_ready') RETURNING " + columns

// SaveAudience stores a validated rule. ready is true when the rule can be used, and the
// campaign moves to audience_ready; a rule that lists unsupported criteria keeps it in
// draft (FR-AUD-05). It saves only over the brief revision the generation started
// from: ErrBriefChanged otherwise, and ErrApproved after approval.
func SaveAudience(ctx context.Context, db *pgxpool.Pool, id string, revision int, rule segment.Rule, ready bool, now time.Time) (Campaign, error) {
	status := Draft
	if ready {
		status = AudienceReady
	}
	raw, err := json.Marshal(rule)
	if err != nil {
		return Campaign{}, fmt.Errorf("encoding the rule: %w", err)
	}
	channels := make([]string, 0, len(rule.RequestedChannels))
	for _, ch := range rule.RequestedChannels {
		channels = append(channels, string(ch))
	}
	c, err := scan(db.QueryRow(ctx, saveAudienceSQL, id, revision, status, raw, channels, now))
	if errors.Is(err, ErrNotFound) {
		return Campaign{}, whyUnchanged(ctx, db, id, revision)
	}
	return c, err
}

// whyUnchanged tells why a guarded update matched no row.
func whyUnchanged(ctx context.Context, db *pgxpool.Pool, id string, revision int) error {
	c, err := Get(ctx, db, id)
	switch {
	case err != nil:
		return err
	case c.Status.HasApproval():
		return ErrApproved
	case revision != 0 && c.BriefRevision != revision:
		return ErrBriefChanged
	}
	return fmt.Errorf("campaign %s: the update matched no row", id)
}

// newRunID returns a random UUID (version 4) that groups the attempts of one run.
func newRunID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}
