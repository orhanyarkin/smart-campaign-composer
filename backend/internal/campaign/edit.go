package campaign

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
)

// The errors of the review step that the API maps to a status and a code.
var (
	// ErrContentRequired is a campaign with no validated copy yet: nothing to edit or
	// approve.
	ErrContentRequired = errors.New("the campaign has no validated copy yet")
)

// The codes of a ConflictError.
const (
	// codeContentChanged: the copy the request was based on is no longer the current
	// copy (FR-CNT-11, FR-APR-03).
	codeContentChanged = "content_changed"
	// codeCampaignApproved: the campaign was approved meanwhile (FR-APR-03, FR-CNT-11).
	codeCampaignApproved = "campaign_approved"
	// The states that cannot be approved yet (FR-APR-01, FR-AUD-05).
	codeAudienceRequired = "audience_required"
	codeAudienceBlocked  = "audience_blocked"
	codeContentRequired  = "content_required"
)

// ConflictError is a request made on a campaign that changed meanwhile, in another tab
// or by another request. It carries the campaign as it is now, so the screen can show
// the current copy (FR-CNT-11, FR-APR-03, D-06).
type ConflictError struct {
	Code     string
	Campaign Campaign
}

func (e *ConflictError) Error() string { return "the campaign changed meanwhile: " + e.Code }

// InvalidContentError is an edit the validator refused (FR-CNT-11): nothing was saved.
type InvalidContentError struct {
	Problems []content.Problem
}

func (e *InvalidContentError) Error() string { return "the edited copy does not pass the checks" }

const editContentSQL = "UPDATE campaigns SET content = $3, content_hash = $4, content_edited = true, updated_at = $5 " +
	"WHERE id = $1::uuid AND status = 'content_ready' AND content_hash = $2 RETURNING " + columns

// Edit saves the marketer's copy over the copy named by baseHash (FR-CNT-11). It runs
// the checks of generation except rule A (FR-CNT-17), which binds generated copy only:
// a marketer may write a circumflex or an emoji, and the screen shows what it costs.
// The worst case is counted as for the generated copy, with the audience's longest name
// now. Copy that does not pass is an *InvalidContentError, and nothing is saved; copy
// based on an older hash, or a campaign approved meanwhile, is a *ConflictError with the
// current campaign. Saved copy is marked as edited until a new generation replaces it.
func (s *Content) Edit(ctx context.Context, id, baseHash string, c content.Content) (Campaign, error) {
	cur, err := Get(ctx, s.DB, id)
	switch {
	case err != nil:
		return Campaign{}, err
	case cur.Status == Approved || cur.Status == Sending || cur.Status == Completed:
		return Campaign{}, &ConflictError{Code: codeCampaignApproved, Campaign: cur}
	case cur.Content == nil:
		return Campaign{}, ErrContentRequired
	case cur.ContentHash != baseHash:
		return Campaign{}, &ConflictError{Code: codeContentChanged, Campaign: cur}
	}
	rc, err := s.renderContext(ctx, cur)
	if err != nil {
		return Campaign{}, err
	}
	if problems := content.Validate(c, content.Check{Brief: content.ExtractFacts(cur.Brief), Render: rc}); len(problems) > 0 {
		return Campaign{}, &InvalidContentError{Problems: problems}
	}
	hash := content.Hash(c)
	if hash == baseHash {
		// Nothing changed; it stays as it was, generated or edited.
		return cur, nil
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return Campaign{}, err
	}
	saved, err := scan(s.DB.QueryRow(ctx, editContentSQL, cur.ID, baseHash, raw, hash, s.Clock.Now()))
	if errors.Is(err, ErrNotFound) {
		// Another edit, a generation or the approval came first.
		now, err := Get(ctx, s.DB, id)
		switch {
		case err != nil:
			return Campaign{}, err
		case now.Status == Approved || now.Status == Sending || now.Status == Completed:
			return Campaign{}, &ConflictError{Code: codeCampaignApproved, Campaign: now}
		}
		return Campaign{}, &ConflictError{Code: codeContentChanged, Campaign: now}
	}
	return saved, err
}

type editBody struct {
	BaseContentHash string          `json:"base_content_hash"`
	Content         json.RawMessage `json:"content"`
}

// editContent is PUT .../content: {"base_content_hash": ..., "content": {...}}. The
// copy is decoded as strictly as an LLM answer (FR-CNT-01).
func (a *API) editContent(w http.ResponseWriter, r *http.Request) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	var body editBody
	if err := dec.Decode(&body); err != nil || !errors.Is(dec.Decode(&struct{}{}), io.EOF) || body.BaseContentHash == "" {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body",
			"İstek gövdesi {\"base_content_hash\": \"...\", \"content\": {...}} biçiminde bir JSON olmalı.", nil)
		return
	}
	c, err := content.Decode(body.Content)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body",
			"Mesajlar {\"sms\": {\"body\"}, \"email\": {\"subject\", \"body\"}} biçiminde olmalı.", nil)
		return
	}
	saved, err := a.Content.Edit(r.Context(), r.PathValue("id"), body.BaseContentHash, c)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, a.withLimits(saved))
}

// problemList is the field problems of an answer, each with its code; the screen words
// the code (D-21).
func problemList(ps []content.Problem) []fieldError {
	out := make([]fieldError, 0, len(ps))
	for _, p := range ps {
		out = append(out, fieldError{Field: p.Field, Code: p.Code, Message: p.Message})
	}
	return out
}
