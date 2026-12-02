package campaign

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// Approvals runs the approval (FR-APR, SPEC §4.1 step 5): the marketer's explicit yes,
// which freezes the audience, enqueues it and fixes the copy, all in one transaction
// (D-06, D-07). Nothing is sent without it.
type Approvals struct {
	DB       *pgxpool.Pool
	Clock    clock.Clock
	Settings content.Settings
	// Zone formats the approval time for the screen (FR-AUD-08).
	Zone *time.Location
}

// ChannelCounts holds one count per selected channel; a channel that was not selected
// has none.
type ChannelCounts struct {
	SMS   *int `json:"sms,omitempty"`
	Email *int `json:"email,omitempty"`
}

func (c ChannelCounts) of(ch segment.Channel) *int {
	if ch == segment.ChannelSMS {
		return c.SMS
	}
	return c.Email
}

func (c ChannelCounts) total() int {
	n := 0
	for _, v := range []*int{c.SMS, c.Email} {
		if v != nil {
			n += *v
		}
	}
	return n
}

// Approval is the approval record as the API returns it (FR-APR-01). The record also
// keeps the approved rule; the screen shows it through the audience view.
type Approval struct {
	ID string `json:"id"`
	// ApprovedAt is RFC 3339 in the display zone.
	ApprovedAt  string          `json:"approved_at"`
	Zone        string          `json:"zone"`
	Channels    []string        `json:"channels"`
	Preview     ChannelCounts   `json:"preview_counts"`
	Frozen      ChannelCounts   `json:"frozen_counts"`
	ContentHash string          `json:"content_hash"`
	RuleHash    string          `json:"rule_hash"`
	Content     content.Content `json:"content"`
	// SendAt is when the send starts, RFC 3339 in the display zone; null for a send on
	// approval (B-1).
	SendAt *string `json:"send_at"`

	approvedAt time.Time
	sendAt     *time.Time
}

// ApproveRequest is what the marketer approves: the copy they saw, by its hash, the
// channels, the count of each selected channel they saw (FR-APR-01, FR-APR-05), and,
// for a send at a later time, that time (B-1).
type ApproveRequest struct {
	ContentHash   string        `json:"content_hash"`
	Channels      []string      `json:"channels"`
	PreviewCounts ChannelCounts `json:"preview_counts"`
	// SendAt is the wall time the marketer typed, SendAtLayout in the display zone; nil
	// sends on approval.
	SendAt *string `json:"send_at,omitempty"`
}

// The window of a scheduled send (B-1, D-29), counted from the approval's own time.
// migration 0010 holds the same bounds as a check.
const (
	// MinSendLead: a time sooner than this is what a send on approval is for, and it
	// leaves time to cancel a time picked by mistake.
	MinSendLead = 5 * time.Minute
	// MaxSendLead bounds how stale the audience, frozen at approval, gets by the send.
	MaxSendLead = 7 * 24 * time.Hour
	// SendAtLayout is the wall time of ApproveRequest.SendAt, to the minute.
	SendAtLayout = "2006-01-02T15:04"
)

// The codes of a *SendAtError.
const (
	codeSendAtTooSoon = "send_at_too_soon"
	codeSendAtTooLate = "send_at_too_late"
)

// SendAtError is a scheduled time outside the window (B-1): nothing was approved.
type SendAtError struct {
	Code string
	// Earliest and Latest are the window at the approval's time, RFC 3339 in the display
	// zone, so the screen can say which times it takes.
	Earliest, Latest string
}

func (e *SendAtError) Error() string { return "the send time is outside the window: " + e.Code }

// sendAt reads the request's send time in zone: nil for a send on approval, and
// errBadApproveRequest for a time that is not SendAtLayout. A wall time that the zone
// skips at a clock change does not read back as typed, and is refused the same way.
func (req ApproveRequest) sendAt(zone *time.Location) (*time.Time, error) {
	if req.SendAt == nil {
		return nil, nil
	}
	t, err := time.ParseInLocation(SendAtLayout, *req.SendAt, zone)
	if err != nil || t.Format(SendAtLayout) != *req.SendAt {
		return nil, errBadApproveRequest
	}
	t = t.UTC()
	return &t, nil
}

// sameSendAt reports whether two send times are the same: both on approval, or the same
// instant.
func sameSendAt(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// The errors of the approval that the API maps to a status and a code.
var (
	// ErrNoApproval is a campaign that is not approved yet.
	ErrNoApproval = errors.New("the campaign is not approved yet")
	// ErrChannelsRequired is an approval with no channel selected (FR-APR-01).
	ErrChannelsRequired = errors.New("select at least one channel")
	// errBadApproveRequest is a request the screen would never send.
	errBadApproveRequest = errors.New("the approve request is malformed")
)

// AudienceChangedError is a frozen audience larger than the count the marketer saw for
// a selected channel (FR-APR-05, D-07): nothing was approved, and the marketer is asked
// again with both counts.
type AudienceChangedError struct {
	Preview, Frozen ChannelCounts
	// CountedAt is when the approval counted, RFC 3339 in the display zone.
	CountedAt string
}

func (e *AudienceChangedError) Error() string { return "the audience grew since it was counted" }

// EmptyAudienceError is a frozen audience with nobody in the selected channels (A-25).
type EmptyAudienceError struct {
	Frozen    ChannelCounts
	CountedAt string
}

func (e *EmptyAudienceError) Error() string { return "the frozen audience is empty" }

// ContentTooLongError is copy that a longer name in the frozen audience takes over a
// limit (FR-CNT-03, the user's decision 3A): nothing was approved.
type ContentTooLongError struct {
	Problems []content.Problem
	// Lengths are the worst-case lengths of the selected channels' fields with the
	// frozen audience's longest name, by field.
	Lengths map[string]int
}

func (e *ContentTooLongError) Error() string {
	return "the copy is over a limit with the frozen audience's longest name"
}

// channels returns the request's channels in their fixed order, or an error.
func (req ApproveRequest) channels() ([]segment.Channel, error) {
	if len(req.Channels) == 0 {
		return nil, ErrChannelsRequired
	}
	var out []segment.Channel
	for _, ch := range segment.Channels {
		if slices.Contains(req.Channels, string(ch)) {
			n := req.PreviewCounts.of(ch)
			if n == nil || *n < 0 {
				return nil, errBadApproveRequest
			}
			out = append(out, ch)
		}
	}
	if len(out) != len(req.Channels) || req.ContentHash == "" {
		// An unknown or a repeated channel.
		return nil, errBadApproveRequest
	}
	return out, nil
}

const (
	lockCampaignSQL    = "SELECT " + columns + " FROM campaigns WHERE id = $1::uuid FOR UPDATE"
	approveCampaignSQL = "UPDATE campaigns SET status = 'approved', short_code = $2, sms_target_url = $3, updated_at = $4 " +
		"WHERE id = $1::uuid AND status = 'content_ready' RETURNING " + columns
	// The approval copies the copy and the rule from the row the transaction locked, so
	// it keeps exactly what the hash names.
	insertApprovalSQL = "INSERT INTO approvals (campaign_id, content, content_hash, rule, rule_hash, channels, " +
		"preview_sms, preview_email, frozen_sms, frozen_email, approved_at, send_at) " +
		"SELECT id, content, content_hash, audience_rule, $2, $3, $4, $5, $6, $7, $8, $9 FROM campaigns WHERE id = $1::uuid"
	approvalColumns = "id::text, content, content_hash, rule_hash, channels, preview_sms, preview_email, frozen_sms, frozen_email, " +
		"approved_at, send_at"
	approvalSQL = "SELECT " + approvalColumns + " FROM approvals WHERE campaign_id = $1::uuid"
)

// shortCodeTries bounds the draws of a campaign code. Two campaigns drawing the same of
// 62^8 codes is all but impossible; the bound only keeps a broken generator from looping.
const shortCodeTries = 5

// Approve approves campaign id as req describes it (FR-APR-01..05, D-06, D-07). One
// transaction locks the campaign row, so parallel approvals queue up behind the first:
//   - an approved campaign answers its approval again when the hash and the send time
//     are the ones approved, also once that time has passed, and a *ConflictError
//     otherwise; a cancelled one is a *ConflictError (B-1);
//   - the copy must be the current validated copy, by hash (*ConflictError);
//   - a send time must be at least MinSendLead and at most MaxSendLead after now
//     (*SendAtError, B-1, D-29);
//   - the rule runs again with now as the approval time, and its audience in the
//     selected channels is written to the deliveries, due at the send time
//     (FR-APR-02, B-1);
//   - a frozen count larger than the one the marketer saw is an *AudienceChangedError,
//     and an empty audience an *EmptyAudienceError;
//   - the limits are checked again with the frozen audience's longest name, per
//     selected channel (*ContentTooLongError, FR-CNT-03);
//   - the campaign gets its code and becomes approved, and the approval row keeps the
//     copy, the rule, their hashes, the channels, both counts and the send time.
//
// Any error rolls the whole transaction back: no delivery, no code, no approval.
func (s *Approvals) Approve(ctx context.Context, id string, req ApproveRequest) (Approval, Campaign, error) {
	if !uuidText.MatchString(id) {
		return Approval{}, Campaign{}, ErrNotFound
	}
	channels, err := req.channels()
	if err != nil {
		return Approval{}, Campaign{}, err
	}
	sendAt, err := req.sendAt(s.Zone)
	if err != nil {
		return Approval{}, Campaign{}, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return Approval{}, Campaign{}, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	c, err := scan(tx.QueryRow(ctx, lockCampaignSQL, id))
	if err != nil {
		return Approval{}, Campaign{}, err
	}
	switch c.Status {
	case Approved, Sending, Completed:
		a, err := s.load(ctx, tx, c.ID)
		if err != nil {
			return Approval{}, Campaign{}, err
		}
		// The repeat is checked before the send time's window, so a retry of the same
		// approval after its time returns it rather than a 422 (FR-APR-03, B-1).
		if a.ContentHash != req.ContentHash || !sameSendAt(a.sendAt, sendAt) {
			return Approval{}, Campaign{}, &ConflictError{Code: codeCampaignApproved, Campaign: c}
		}
		return a, c, nil
	case Cancelled:
		return Approval{}, Campaign{}, &ConflictError{Code: codeCampaignCancelled, Campaign: c}
	case Draft:
		// A wrong state is a conflict like a stale hash: the answer carries the campaign
		// as it is now, so the screen can show it (FR-APR-03).
		if c.Rule == nil {
			return Approval{}, Campaign{}, &ConflictError{Code: codeAudienceRequired, Campaign: c}
		}
		return Approval{}, Campaign{}, &ConflictError{Code: codeAudienceBlocked, Campaign: c}
	case AudienceReady:
		return Approval{}, Campaign{}, &ConflictError{Code: codeContentRequired, Campaign: c}
	}
	if c.ContentHash != req.ContentHash {
		return Approval{}, Campaign{}, &ConflictError{Code: codeContentChanged, Campaign: c}
	}

	now := s.Clock.Now().UTC().Truncate(time.Microsecond)
	due := now
	if sendAt != nil {
		if err := s.window(*sendAt, now); err != nil {
			return Approval{}, Campaign{}, err
		}
		due = *sendAt
	}
	counts, err := segment.FreezeAudience(ctx, tx, c.ID, *c.Rule, channels, now, due)
	if err != nil {
		return Approval{}, Campaign{}, err
	}
	// Only the selected channels have counts, in the record and in the answers.
	var preview, frozen ChannelCounts
	for _, ch := range channels {
		if ch == segment.ChannelSMS {
			preview.SMS, frozen.SMS = req.PreviewCounts.SMS, &counts.SMS
		} else {
			preview.Email, frozen.Email = req.PreviewCounts.Email, &counts.Email
		}
	}
	for _, ch := range channels {
		if *frozen.of(ch) > *preview.of(ch) {
			return Approval{}, Campaign{}, &AudienceChangedError{Preview: preview, Frozen: frozen, CountedAt: s.at(now)}
		}
	}
	if frozen.total() == 0 {
		return Approval{}, Campaign{}, &EmptyAudienceError{Frozen: frozen, CountedAt: s.at(now)}
	}
	if tooLong := s.recheck(c, channels, counts.Longest); tooLong != nil {
		return Approval{}, Campaign{}, tooLong
	}

	approved, err := s.claimCode(ctx, tx, c.ID, now)
	if err != nil {
		return Approval{}, Campaign{}, err
	}
	ruleJSON, err := json.Marshal(*c.Rule)
	if err != nil {
		return Approval{}, Campaign{}, err
	}
	ruleHash := sha256.Sum256(ruleJSON)
	names := make([]string, 0, len(channels))
	for _, ch := range channels {
		names = append(names, string(ch))
	}
	if _, err := tx.Exec(ctx, insertApprovalSQL, c.ID, hex.EncodeToString(ruleHash[:]), names,
		preview.SMS, preview.Email, frozen.SMS, frozen.Email, now, sendAt); err != nil {
		return Approval{}, Campaign{}, fmt.Errorf("recording the approval: %w", err)
	}
	a, err := s.load(ctx, tx, c.ID)
	if err != nil {
		return Approval{}, Campaign{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Approval{}, Campaign{}, fmt.Errorf("committing the approval: %w", err)
	}
	return a, approved, nil
}

// recheck counts the limits again with the frozen audience's longest name, for each
// selected channel's fields with that channel's name (FR-CNT-03, decision 3A). The copy
// passed the same checks at preview; only the name can have grown.
func (s *Approvals) recheck(c Campaign, channels []segment.Channel, longest segment.Names) *ContentTooLongError {
	facts := content.ExtractFacts(c.Brief)
	var problems []content.Problem
	lengths := map[string]int{}
	for _, ch := range channels {
		name := longest.SMS
		if ch == segment.ChannelEmail {
			name = longest.Email
		}
		rc := content.NewRenderContext(s.Settings, name)
		n := rc.Lengths(*c.Content)
		for _, p := range content.Validate(*c.Content, content.Check{Brief: facts, Render: rc}) {
			// Only the name changed since the copy passed every check, so only a length
			// can fail now; anything else would not be about the frozen audience.
			if fieldChannel(p.Field) == ch && p.Code == content.CodeTooLong {
				problems = append(problems, p)
			}
		}
		if ch == segment.ChannelSMS {
			lengths[content.FieldSMSBody] = n.SMS
		} else {
			lengths[content.FieldEmailSubject], lengths[content.FieldEmailBody] = n.EmailSubject, n.EmailBody
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return &ContentTooLongError{Problems: problems, Lengths: lengths}
}

// at formats a time for the screen, RFC 3339 in the display zone.
func (s *Approvals) at(t time.Time) string { return t.In(s.Zone).Format(time.RFC3339) }

// window checks a send time against the window at now (B-1, D-29): at least
// MinSendLead and at most MaxSendLead later, both ends included.
func (s *Approvals) window(sendAt, now time.Time) *SendAtError {
	earliest, latest := now.Add(MinSendLead), now.Add(MaxSendLead)
	// The bounds the answer names are times the marketer can type, to the minute: the
	// earliest rounded up, so a refused minute is never named as the earliest, and the
	// latest down (the slice-reviewer's m1).
	shown := earliest.Truncate(time.Minute)
	if shown.Before(earliest) {
		shown = shown.Add(time.Minute)
	}
	bounds := func(code string) *SendAtError {
		return &SendAtError{Code: code, Earliest: s.at(shown), Latest: s.at(latest.Truncate(time.Minute))}
	}
	switch {
	case sendAt.Before(earliest):
		return bounds(codeSendAtTooSoon)
	case sendAt.After(latest):
		return bounds(codeSendAtTooLate)
	}
	return nil
}

// fieldChannel is the channel a content field goes out on.
func fieldChannel(field string) segment.Channel {
	if field == content.FieldSMSBody {
		return segment.ChannelSMS
	}
	return segment.ChannelEmail
}

// claimCode draws the campaign's code and approves the row with it, inside a savepoint
// per draw, so a code another campaign already has costs a new draw, not the
// transaction (FR-CNT-16).
func (s *Approvals) claimCode(ctx context.Context, tx pgx.Tx, id string, now time.Time) (Campaign, error) {
	for range shortCodeTries {
		code, err := newShortCode()
		if err != nil {
			return Campaign{}, err
		}
		target := content.CampaignURL(s.Settings.CampaignBaseURL, code, "sms")
		sp, err := tx.Begin(ctx)
		if err != nil {
			return Campaign{}, err
		}
		c, err := scan(sp.QueryRow(ctx, approveCampaignSQL, id, code, target, now))
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "campaigns_short_code_key" {
			if err := sp.Rollback(ctx); err != nil {
				return Campaign{}, err
			}
			continue
		}
		if err != nil {
			return Campaign{}, err
		}
		return c, sp.Commit(ctx)
	}
	return Campaign{}, errors.New("no free campaign code after several draws")
}

const base62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// newShortCode draws a random base62 code of content.CodeLength characters from
// crypto/rand (FR-CNT-16).
func newShortCode() (string, error) {
	b := make([]byte, content.CodeLength)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(base62))))
		if err != nil {
			return "", err
		}
		b[i] = base62[n.Int64()]
	}
	return string(b), nil
}

// load reads the approval of campaign id through q.
func (s *Approvals) load(ctx context.Context, q segment.Querier, id string) (Approval, error) {
	return loadApproval(ctx, q, id, s.Zone)
}

func loadApproval(ctx context.Context, q segment.Querier, id string, zone *time.Location) (Approval, error) {
	var a Approval
	var copyJSON []byte
	var at time.Time
	err := q.QueryRow(ctx, approvalSQL, id).Scan(&a.ID, &copyJSON, &a.ContentHash, &a.RuleHash, &a.Channels,
		&a.Preview.SMS, &a.Preview.Email, &a.Frozen.SMS, &a.Frozen.Email, &at, &a.sendAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Approval{}, ErrNoApproval
	}
	if err != nil {
		return Approval{}, fmt.Errorf("reading the approval: %w", err)
	}
	if a.Content, err = content.Decode(copyJSON); err != nil {
		return Approval{}, fmt.Errorf("campaign %s: the approved content does not decode", id)
	}
	a.approvedAt, a.ApprovedAt, a.Zone = at, at.In(zone).Format(time.RFC3339), zone.String()
	if a.sendAt != nil {
		s := a.sendAt.In(zone).Format(time.RFC3339)
		a.SendAt = &s
	}
	return a, nil
}

// Show returns the approval of campaign id; ErrNoApproval before approval, ErrNotFound
// for no such campaign.
func (s *Approvals) Show(ctx context.Context, id string) (Approval, error) {
	if !uuidText.MatchString(id) {
		return Approval{}, ErrNotFound
	}
	return s.load(ctx, s.DB, id)
}

type approveAnswer struct {
	Approval Approval `json:"approval"`
	Campaign Campaign `json:"campaign"`
}

// approve is POST .../approve.
func (a *API) approve(w http.ResponseWriter, r *http.Request) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	var req ApproveRequest
	if err := dec.Decode(&req); err != nil || !errors.Is(dec.Decode(&struct{}{}), io.EOF) {
		a.fail(w, r, errBadApproveRequest)
		return
	}
	approval, c, err := a.Approvals.Approve(r.Context(), r.PathValue("id"), req)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, approveAnswer{Approval: approval, Campaign: a.withLimits(c)})
}

// showApproval is GET .../approval, for a page reloaded after approval.
func (a *API) showApproval(w http.ResponseWriter, r *http.Request) {
	approval, err := a.Approvals.Show(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, approval)
}
