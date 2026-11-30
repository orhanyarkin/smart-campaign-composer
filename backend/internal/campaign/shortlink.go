package campaign

import (
	"errors"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"
)

// codeText is the form of a campaign code (A-13): 8 base62 characters. Anything else
// is not found, without a query.
var codeText = regexp.MustCompile(`^[0-9A-Za-z]{8}$`)

const shortLinkSQL = "SELECT sms_target_url FROM campaigns WHERE short_code = $1"

// shortLink is GET /r/{code}, the SMS link (FR-CNT-16). It redirects only to the link
// stored on the campaign row, which approval built from CAMPAIGN_BASE_URL: nothing in
// the request, no query parameter, header or path, takes part in the answer, so it can
// never redirect anywhere else (NFR-SEC-05). An unknown code is a plain not-found page.
func (a *API) shortLink(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if !codeText.MatchString(code) {
		a.notFoundPage(w, nextShortLink)
		return
	}
	var target string
	err := a.DB.QueryRow(r.Context(), shortLinkSQL, code).Scan(&target)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		a.notFoundPage(w, nextShortLink)
	case err != nil:
		a.fail(w, r, err)
	default:
		// Set directly: http.Redirect would rework a relative target, and this one is
		// always absolute.
		w.Header().Set("Location", target)
		w.WriteHeader(http.StatusFound)
	}
}
