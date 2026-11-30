package campaign

import (
	"errors"
	"html/template"
	"io"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"
)

// The pages a recipient sees: the unsubscribe question and its answer (FR-CNT-15), and
// the page of a link that does not exist. They are plain HTML from the API, without
// script or style (the site's policy allows neither inline), so they work in any mail
// client's browser; the viewport and colour-scheme lines make them readable on a phone
// and in a dark theme. html/template escapes the sender line, which comes from config.
var pages = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="tr">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<meta name="robots" content="noindex">
<title>{{.Title}}</title>
</head>
<body>
<main>
<h1>{{.Title}}</h1>
<p>{{.Text}}</p>
{{if .Ask}}<form method="post"><button type="submit">Listeden çık</button></form>{{end}}
{{if .Sender}}<p><small>{{.Sender}}</small></p>{{end}}
</main>
</body>
</html>
`))

type page struct {
	Title, Text, Sender string
	Ask                 bool
}

func writePage(w http.ResponseWriter, status int, p page) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// A token page is never cached: the next visit must see the current answer.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = pages.Execute(w, p)
}

// notFoundPage answers a link that does not exist, saying no more than that (FR-CNT-15,
// FR-CNT-16).
func notFoundPage(w http.ResponseWriter) {
	writePage(w, http.StatusNotFound, page{
		Title: "Bu bağlantı geçerli değil.",
		Text:  "Bağlantı eksik kopyalanmış ya da artık kullanılmıyor olabilir.",
	})
}

// tokenText is the form of an unsubscribe token (A-40); anything else is not found,
// without a query.
var tokenText = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

const (
	unsubscribeStateSQL = "SELECT u.email_consent FROM deliveries d JOIN users u ON u.id = d.user_id WHERE d.unsubscribe_token = $1"
	unsubscribeSQL      = "UPDATE users u SET email_consent = false FROM deliveries d " +
		"WHERE d.unsubscribe_token = $1 AND u.id = d.user_id RETURNING u.id"
)

// sender is the line that says whose list the recipient leaves: the email footer's
// sender identity (FR-CNT-14).
func (a *API) sender() string { return "Gönderen: " + a.Content.Settings.Footer.Email }

// unsubscribePage is GET /api/unsubscribe/{token}. It changes nothing: mail software and
// link scanners open links on their own, so the page asks, and only its POST
// unsubscribes (FR-CNT-15, RFC 8058 §1).
func (a *API) unsubscribePage(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if !tokenText.MatchString(token) {
		notFoundPage(w)
		return
	}
	var consent bool
	err := a.DB.QueryRow(r.Context(), unsubscribeStateSQL, token).Scan(&consent)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		notFoundPage(w)
	case err != nil:
		a.fail(w, r, err)
	case !consent:
		writePage(w, http.StatusOK, unsubscribedPage(a.sender()))
	default:
		writePage(w, http.StatusOK, page{
			Title:  "E-posta listesinden çıkmak istiyor musunuz?",
			Text:   "Listeden çıkarsanız size kampanya e-postası gönderilmez.",
			Sender: a.sender(),
			Ask:    true,
		})
	}
}

func unsubscribedPage(sender string) page {
	return page{
		Title:  "E-posta listesinden çıktınız.",
		Text:   "Size bundan sonra kampanya e-postası gönderilmeyecek.",
		Sender: sender,
	}
}

// unsubscribe is POST /api/unsubscribe/{token}: it revokes the holder's email consent,
// again and again with the same answer (FR-CNT-15). It takes the page's form and the
// one-click request a mailbox sends from the List-Unsubscribe header alike: the body,
// "List-Unsubscribe=One-Click" as multipart or urlencoded, is read and not needed,
// since the token names the recipient. RFC 8058 §3.1: no cookie or session is needed,
// and the answer is a page, never a redirect.
func (a *API) unsubscribe(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, maxBodyBytes))
	token := r.PathValue("token")
	if !tokenText.MatchString(token) {
		notFoundPage(w)
		return
	}
	var user int64
	err := a.DB.QueryRow(r.Context(), unsubscribeSQL, token).Scan(&user)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		notFoundPage(w)
	case err != nil:
		a.fail(w, r, err)
	default:
		writePage(w, http.StatusOK, unsubscribedPage(a.sender()))
	}
}
