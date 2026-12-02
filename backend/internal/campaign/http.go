package campaign

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// API serves the campaign routes.
type API struct {
	DB        *pgxpool.Pool
	Clock     clock.Clock
	Logger    *slog.Logger
	Audience  *Audience
	Content   *Content
	Approvals *Approvals
	// StreamPoll is how often the dashboard's stream reads the send's state; zero
	// means DefaultStreamPoll (A-22).
	StreamPoll time.Duration
}

// maxBodyBytes bounds a request body. A brief is at most 2000 runes, 8 KB in UTF-8.
const maxBodyBytes = 64 << 10

// Register adds the campaign routes and the catalog to mux. backend/api/openapi.yaml
// describes each of them; a test keeps the two equal (D-27).
func (a *API) Register(mux obs.Mux) {
	mux.HandleFunc("POST /api/campaigns", a.create)
	mux.HandleFunc("GET /api/campaigns/{id}", a.get)
	mux.HandleFunc("PUT /api/campaigns/{id}/brief", a.updateBrief)
	mux.HandleFunc("POST /api/campaigns/{id}/audience", a.audience)
	mux.HandleFunc("GET /api/campaigns/{id}/audience", a.showAudience)
	mux.HandleFunc("POST /api/campaigns/{id}/content/generate", a.generateContent)
	mux.HandleFunc("GET /api/campaigns/{id}/content", a.showContent)
	mux.HandleFunc("PUT /api/campaigns/{id}/content", a.editContent)
	mux.HandleFunc("POST /api/campaigns/{id}/approve", a.approve)
	mux.HandleFunc("GET /api/campaigns/{id}/approval", a.showApproval)
	mux.HandleFunc("POST /api/campaigns/{id}/cancel", a.cancel)
	mux.HandleFunc("GET /api/campaigns/{id}/stats", a.stats)
	mux.HandleFunc("GET /api/campaigns/{id}/events", a.events)
	mux.HandleFunc("GET /api/segment/catalog", a.catalog)
	// The links in the messages (FR-CNT-15, FR-CNT-16): pages for a recipient, not JSON.
	mux.HandleFunc("GET /r/{code}", a.shortLink)
	mux.HandleFunc("GET /api/unsubscribe/{token}", a.unsubscribePage)
	mux.HandleFunc("POST /api/unsubscribe/{token}", a.unsubscribe)
}

type briefBody struct {
	Brief string `json:"brief"`
}

// readBrief decodes {"brief": ...} strictly and checks the brief. It writes the error
// answer itself and reports whether the handler can go on.
func readBrief(w http.ResponseWriter, r *http.Request) (string, bool) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	var body briefBody
	if err := dec.Decode(&body); err != nil || !errors.Is(dec.Decode(&struct{}{}), io.EOF) {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "İstek gövdesi {\"brief\": \"...\"} biçiminde bir JSON olmalı.", nil)
		return "", false
	}
	brief, err := CleanBrief(body.Brief)
	if err != nil {
		httpapi.WriteError(w, http.StatusUnprocessableEntity, "invalid_brief", "Brief 1 ile 2000 karakter arasında olmalı.",
			map[string]any{"max_runes": MaxBriefRunes})
		return "", false
	}
	return brief, true
}

// The Idempotency-Key of a create (A-37): printable ASCII, 1 to 200 characters.
func validKey(k string) bool {
	if k == "" || len(k) > 200 {
		return false
	}
	for i := range len(k) {
		if k[i] < 0x21 || k[i] > 0x7e {
			return false
		}
	}
	return true
}

func (a *API) create(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	if !validKey(key) {
		httpapi.WriteError(w, http.StatusBadRequest, "idempotency_key_required",
			"İstek, 1 ile 200 karakter arasında yazdırılabilir ASCII bir Idempotency-Key başlığı taşımalı.", nil)
		return
	}
	brief, ok := readBrief(w, r)
	if !ok {
		return
	}
	c, created, err := Create(r.Context(), a.DB, key, brief, a.Clock.Now())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpapi.WriteJSON(w, status, a.withLimits(c))
}

func (a *API) get(w http.ResponseWriter, r *http.Request) {
	c, err := Get(r.Context(), a.DB, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, a.withLimits(c))
}

func (a *API) updateBrief(w http.ResponseWriter, r *http.Request) {
	brief, ok := readBrief(w, r)
	if !ok {
		return
	}
	c, err := UpdateBrief(r.Context(), a.DB, r.PathValue("id"), brief, a.Clock.Now())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, a.withLimits(c))
}

func (a *API) audience(w http.ResponseWriter, r *http.Request) {
	// The run may take the whole stage limit, longer than the server's write timeout.
	httpapi.ExtendWriteDeadline(w, a.Audience.StageTimeout+15*time.Second)
	p, err := a.Audience.Run(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	p.Campaign = a.withLimits(p.Campaign)
	httpapi.WriteJSON(w, http.StatusOK, p)
}

type catalogBody struct {
	Fields []segment.FieldInfo `json:"fields"`
	Cities []string            `json:"cities"`
}

func (a *API) catalog(w http.ResponseWriter, r *http.Request) {
	cat, err := segment.LoadCatalog(r.Context(), a.DB)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, catalogBody{Fields: segment.FieldCatalog(), Cities: cat.Cities})
}

// fail maps an error to the error envelope (NFR-REL-01). Anything it does not know is a
// generic 500, logged with the request id.
func (a *API) fail(w http.ResponseWriter, r *http.Request, err error) {
	var runErr *RunError
	var budgetErr *BudgetError
	var conflict *ConflictError
	var invalid *InvalidContentError
	var changed *AudienceChangedError
	var empty *EmptyAudienceError
	var tooLong *ContentTooLongError
	var window *SendAtError
	attempts := map[string]any(nil)
	if errors.As(err, &runErr) {
		attempts = map[string]any{"attempts": runErr.Attempts}
	}
	switch {
	case errors.As(err, &conflict):
		httpapi.WriteError(w, http.StatusConflict, conflict.Code, conflictMessages[conflict.Code],
			map[string]any{"campaign": a.withLimits(conflict.Campaign)})
	case errors.As(err, &invalid):
		httpapi.WriteError(w, http.StatusUnprocessableEntity, "invalid_content", "Mesajlar kurallara uymuyor. Hiçbir şey kaydedilmedi.",
			map[string]any{"errors": problemList(invalid.Problems)})
	case errors.As(err, &changed):
		httpapi.WriteError(w, http.StatusConflict, "audience_changed", "Kitle onay anında yeniden sayıldı ve büyüdü. Hiçbir şey onaylanmadı.",
			map[string]any{"preview_counts": changed.Preview, "frozen_counts": changed.Frozen, "counted_at": changed.CountedAt})
	case errors.As(err, &empty):
		httpapi.WriteError(w, http.StatusUnprocessableEntity, "empty_audience", "Seçili kanallarda gönderilecek kimse yok. Hiçbir şey onaylanmadı.",
			map[string]any{"frozen_counts": empty.Frozen, "counted_at": empty.CountedAt})
	case errors.As(err, &tooLong):
		httpapi.WriteError(w, http.StatusUnprocessableEntity, "content_too_long",
			"Onay anındaki kitlede daha uzun bir isim var ve mesaj bu isimle sınırı aşıyor. Hiçbir şey onaylanmadı.",
			map[string]any{"errors": problemList(tooLong.Problems), "lengths": tooLong.Lengths})
	case errors.As(err, &window):
		httpapi.WriteError(w, http.StatusUnprocessableEntity, window.Code, sendAtMessages[window.Code],
			map[string]any{"earliest": window.Earliest, "latest": window.Latest, "zone": a.Approvals.Zone.String()})
	case errors.Is(err, ErrNoApproval):
		httpapi.WriteError(w, http.StatusNotFound, "no_approval", "Bu kampanya henüz onaylanmadı.", nil)
	case errors.Is(err, ErrContentRequired):
		httpapi.WriteError(w, http.StatusConflict, "content_required", "Önce mesajları üretin.", nil)
	case errors.Is(err, ErrChannelsRequired):
		httpapi.WriteError(w, http.StatusUnprocessableEntity, "channels_required", "En az bir kanal seçin.", nil)
	case errors.Is(err, errBadApproveRequest):
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body",
			"İstek gövdesi content_hash, channels ve seçili her kanal için preview_counts taşımalı. "+
				"send_at verilirse YYYY-AA-GGTSS:DD biçiminde bir saat olmalı.", nil)
	case errors.Is(err, ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "not_found", "Kampanya bulunamadı.", nil)
	case errors.Is(err, ErrApproved):
		httpapi.WriteError(w, http.StatusConflict, "campaign_approved", "Onaylanmış bir kampanya değiştirilemez.", nil)
	case errors.Is(err, ErrBriefChanged):
		httpapi.WriteError(w, http.StatusConflict, "brief_changed", "Brief bu sırada değişti. Kitleyi yeniden çıkarın.", nil)
	case errors.Is(err, ErrNoAudience):
		httpapi.WriteError(w, http.StatusNotFound, "no_audience", "Bu kampanyanın henüz bir kitle kuralı yok.", nil)
	case errors.Is(err, ErrKeyReused):
		httpapi.WriteError(w, http.StatusConflict, "idempotency_key_reused", "Bu form başka bir brief ile gönderilmiş. Sayfayı yenileyip yeniden deneyin.", nil)
	case errors.Is(err, ErrAudienceRequired):
		httpapi.WriteError(w, http.StatusConflict, "audience_required", "Önce kitleyi çıkarın.", nil)
	case errors.Is(err, ErrAudienceBlocked):
		httpapi.WriteError(w, http.StatusConflict, "audience_blocked", "Kitle, uygulamanın hedefleyemediği ölçütler içeriyor. Önce brief'i düzenleyin.", nil)
	case errors.As(err, &budgetErr):
		httpapi.WriteError(w, http.StatusUnprocessableEntity, "sms_budget_too_small",
			fmt.Sprintf("Kitledeki en uzun isimle SMS'e %d karakter kalıyor. Mesaj için en az %d karakter gerekli.", budgetErr.WithoutLink, content.MinSMSBudget),
			map[string]any{"budget_without_link": budgetErr.WithoutLink, "min": content.MinSMSBudget})
	default:
		switch runCode(err) {
		case llm.CodeGenerationFailed:
			httpapi.WriteError(w, http.StatusUnprocessableEntity, string(llm.CodeGenerationFailed), "3 denemede kurallara uyan bir kitle çıkarılamadı.", attempts)
		case llm.CodeRefused:
			httpapi.WriteError(w, http.StatusUnprocessableEntity, string(llm.CodeRefused), "Bu brief için kitle çıkarma isteği reddedildi.", attempts)
		case llm.CodeTimeout:
			httpapi.WriteError(w, http.StatusGatewayTimeout, string(llm.CodeTimeout), "Yanıt süresi içinde gelmedi.", attempts)
		case llm.CodeUnavailable:
			httpapi.WriteError(w, http.StatusServiceUnavailable, string(llm.CodeUnavailable), "Yapay zekâ hizmetine şu an ulaşılamıyor.", attempts)
		case llm.CodeRejected:
			// Our request is at fault (a key, a model or a setting), not the service: a retry
			// gets the same answer, so the operator has to fix the configuration (B1).
			httpapi.WriteError(w, http.StatusBadGateway, string(llm.CodeRejected), rejectedMessage, attempts)
		case llm.CodeCanceled:
			// The client went away (İptal); there is nobody to answer. The status is the one
			// nginx logs for that case, so the access log and the metrics do not count the
			// cancel as a success.
			w.WriteHeader(statusClientClosedRequest)
			a.Logger.InfoContext(r.Context(), "request canceled by the client", "request_id", httpapi.RequestID(r.Context()))
		default:
			httpapi.InternalError(w, r, a.Logger, err)
		}
	}
}

// conflictMessages are the messages of the 409s that carry the campaign as it is now.
var conflictMessages = map[string]string{
	codeContentChanged:   "Mesajlar bu sırada başka bir yerde değişti.",
	codeCampaignApproved: "Kampanya bu sırada onaylandı.",
	codeAudienceRequired: "Önce kitleyi çıkarın.",
	codeAudienceBlocked:  "Kitle, uygulamanın hedefleyemediği ölçütler içeriyor. Önce brief'i düzenleyin.",
	codeContentRequired:  "Önce mesajları üretin.",
	// The cancel of a scheduled send, and an approval after it (B-1).
	codeSendStarted:       "Gönderim başladığı için artık iptal edilemez.",
	codeNotScheduled:      "Bu kampanyanın başlamayı bekleyen zamanlanmış bir gönderimi yok.",
	codeCampaignCancelled: "Bu kampanyanın gönderimi iptal edildi. Kampanya yeniden onaylanamaz.",
}

// sendAtMessages say why a send time was refused (B-1, D-29).
var sendAtMessages = map[string]string{
	codeSendAtTooSoon: "Gönderim zamanı en erken 5 dakika sonrası olabilir. Hiçbir şey onaylanmadı.",
	codeSendAtTooLate: "Gönderim zamanı en geç 7 gün sonrası olabilir. Hiçbir şey onaylanmadı.",
}

// withLimits fills the fields of a campaign that come from the configuration.
func (a *API) withLimits(c Campaign) Campaign {
	c.AudienceStageSeconds = int(a.Audience.StageTimeout / time.Second)
	return c
}

// statusClientClosedRequest is the status nginx logs when the client closes the
// connection before the answer (it is not in the HTTP standard).
const statusClientClosedRequest = 499

// rejectedMessage is what the marketer reads when the LLM API rejects our request
// (llm_rejected), in the user's words of 2026-12-01. It names no key or model, which the
// marketer does not know; a technical problem is not theirs to fix, so they do not edit
// the brief, which would clear the audience and meet the same error (the ux-reviewer's
// U2).
const rejectedMessage = "Teknik bir sorun oluştu. Teknik ekibe haber verin."

func (a *API) showAudience(w http.ResponseWriter, r *http.Request) {
	p, err := a.Audience.Show(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	p.Campaign = a.withLimits(p.Campaign)
	httpapi.WriteJSON(w, http.StatusOK, p)
}
