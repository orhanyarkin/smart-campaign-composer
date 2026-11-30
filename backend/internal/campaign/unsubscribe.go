package campaign

import (
	"errors"
	"html/template"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The pages a customer opens from a link in a message: the unsubscribe question and its
// answer (FR-CNT-15), and a link that does not exist (FR-CNT-16). They are plain HTML
// with the app's look: /assets/recipient.css is built from the app's tokens (web), and
// /theme-init.js picks the light or dark theme as the app does; the site's policy allows
// neither inline. The sender's name opens the page, prominent, so the customer knows
// whose list it is; the question or the answer stands in the middle; the sender's legal
// identity closes it, quiet. html/template escapes every value: the sender lines come
// from config, the address from the user table.
var pages = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="tr">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<meta name="robots" content="noindex">
<title>{{.Title}}</title>
<link rel="stylesheet" href="/assets/recipient.css">
<script src="/theme-init.js"></script>
</head>
<body>
<div class="recipient">
<header class="recipient-sender"><p class="recipient-sender-name">{{.Sender}}</p></header>
<main class="recipient-main">
<h1 class="t-h1">{{.Title}}</h1>
<p class="t-body">{{.Text}}</p>
{{if .Ask}}<form class="recipient-form" method="post"><button class="recipient-button" type="submit">Listeden çık</button></form>{{end}}
{{if .Note}}<p class="t-body">{{.Note}}</p>{{end}}
</main>
<footer class="recipient-legal t-sm t-muted">{{.Legal}}</footer>
</div>
</body>
</html>
`))

// page is one customer page. Title is a heading, so it ends without a period, unless
// it asks (ui-taste "Sentences end with punctuation").
type page struct {
	Title, Text, Note, Sender, Legal string
	Ask                              bool
}

// writePage answers with a customer page, opened by the sender's name and closed by its
// legal identity (FR-CNT-14): the name signs the emails, so the customer knows it.
func (a *API) writePage(w http.ResponseWriter, status int, p page) {
	p.Sender = a.Content.Settings.Footer.Sender
	p.Legal = keepNumbersWithLabels(a.Content.Settings.Footer.Email)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// A token page is never cached: the next visit must see the current answer.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = pages.Execute(w, p)
}

// labelledNumber is a label and the long number after it, such as a MERSİS number.
var labelledNumber = regexp.MustCompile(`(\S)[ \t]+(\d{6,})`)

// keepNumbersWithLabels joins a label to its long number with a no-break space, so a
// narrow screen does not leave "MERSİS" at the end of one line and its number alone on
// the next (the ux-reviewer's U12, 07b). Only the page shows it; the email keeps the
// configured text.
func keepNumbersWithLabels(s string) string {
	return labelledNumber.ReplaceAllString(s, "${1}"+string(rune(0xA0))+"${2}")
}

// notFoundPage answers a link that does not exist, saying no more than that, and the
// one thing the customer can do (FR-CNT-15, FR-CNT-16).
func (a *API) notFoundPage(w http.ResponseWriter, next string) {
	a.writePage(w, http.StatusNotFound, page{
		Title: "Bu bağlantı geçerli değil",
		Text:  "Bağlantı eksik kopyalanmış ya da artık kullanılmıyor olabilir.",
		Note:  next,
	})
}

// The next step on a page for a link that does not exist.
const (
	nextUnsubscribe = "Listeden çıkmak için bu gönderenden aldığınız en son e-postadaki bağlantıyı açın."
	nextShortLink   = "SMS'teki bağlantıyı yeniden açmayı deneyin."
)

// tokenText is the form of an unsubscribe token (A-40); anything else is not found,
// without a query.
var tokenText = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

const (
	unsubscribeStateSQL = "SELECT u.email_consent, coalesce(u.email, '') FROM deliveries d JOIN users u ON u.id = d.user_id " +
		"WHERE d.unsubscribe_token = $1"
	unsubscribeSQL = "UPDATE users u SET email_consent = false FROM deliveries d " +
		"WHERE d.unsubscribe_token = $1 AND u.id = d.user_id RETURNING coalesce(u.email, '')"
)

// maskEmail shows enough of an address for its owner to know it, and little to anyone
// else: the first character of the local part and the domain ("u***@example.com").
func maskEmail(email string) string {
	at := strings.LastIndexByte(email, '@')
	if at < 1 {
		return ""
	}
	first, _ := utf8.DecodeRuneInString(email)
	return string(first) + "***" + email[at:]
}

// unsubscribePage is GET /api/unsubscribe/{token}. It changes nothing: mail software and
// link scanners open links on their own, so the page asks, and only its POST
// unsubscribes (FR-CNT-15, RFC 8058 §1).
func (a *API) unsubscribePage(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if !tokenText.MatchString(token) {
		a.notFoundPage(w, nextUnsubscribe)
		return
	}
	var consent bool
	var email string
	err := a.DB.QueryRow(r.Context(), unsubscribeStateSQL, token).Scan(&consent, &email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		a.notFoundPage(w, nextUnsubscribe)
	case err != nil:
		a.fail(w, r, err)
	case !consent:
		a.writePage(w, http.StatusOK, unsubscribedPage(email))
	default:
		// In the customer's words: "kampanya" is the marketer's word.
		a.writePage(w, http.StatusOK, page{
			Title: "E-posta listesinden çıkmak istiyor musunuz?",
			Text:  "Çıkarsanız " + maskEmail(email) + " adresine bu listeden e-posta gelmez.",
			Ask:   true,
		})
	}
}

func unsubscribedPage(email string) page {
	return page{
		Title: "E-posta listesinden çıktınız",
		Text:  maskEmail(email) + " adresine bu listeden artık e-posta gelmeyecek.",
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
		a.notFoundPage(w, nextUnsubscribe)
		return
	}
	var email string
	err := a.DB.QueryRow(r.Context(), unsubscribeSQL, token).Scan(&email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		a.notFoundPage(w, nextUnsubscribe)
	case err != nil:
		a.fail(w, r, err)
	default:
		a.writePage(w, http.StatusOK, unsubscribedPage(email))
	}
}
