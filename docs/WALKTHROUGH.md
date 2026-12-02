# How the app works

The long form of the README's [Architecture](../README.md#architecture) and
[Run](../README.md#run) sections: how the parts fit, what the marketer sees at each step
after `docker compose up`, and what the app does behind it.

## Architecture
- **Seven compose services**, all from this repo: Postgres, two one-shot jobs
  (migrations, seed data), the api, the worker, the mock provider, and nginx serving
  the Vue app and proxying the api. One Go module builds every backend binary into one
  image (`backend/cmd/*`).
- **One campaign row carries the flow:** brief, audience rule, copy, approval, send.
  The rule and the copy come from Claude as JSON that the backend decodes strictly and
  validates before anything uses it; a failed check goes back to Claude, up to 3
  attempts (D-03). The rule is a flat list of whitelisted field and operator pairs,
  compiled to fixed SQL fragments with bound values; consent is added by code, never
  by the rule (D-02).
- **Approval is one transaction:** it checks the content hash, counts the audience
  again, and writes the approval record and one `deliveries` row per person and
  channel. Those rows are the queue: there is no separate broker and no step between
  "approved" and "queued" (D-01, D-06, D-07).
- **The worker** claims batches with `FOR UPDATE SKIP LOCKED` and a lease, at most 100
  messages a second per channel, and sends each message in its own request with an
  idempotency key, after checking consent again (D-05, D-24). One worker sends at a
  time, under a Postgres advisory lock.
- **The dashboard** is an event stream from the api that reads the deliveries once a
  second (D-26); the api, the worker and the mock provider serve `/healthz`, `/readyz`
  and `/metrics`.
- **What runs where in tests:** the LLM is always the mock and the provider the mock
  provider, so no test needs a key (D-10).

## The brief and the audience
Open http://localhost:8080 and write a brief, for example the CASE sample: "Son 30
günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim
hatırlatması gönder." "Kitleyi çıkar" turns it into an audience rule, shows it as one
plain Turkish sentence with its conditions, and counts the users per channel (consent
and a contact applied). A brief that asks for something the rule cannot express, such
as income or gender, is blocked and the screen lists the fields that can be used.

## The messages
"Mesajları üret" then writes the SMS and the email. The brief stays in view on the
left; on the right the SMS and the email fill as Claude writes them, shown as the
audience's longest name gets them, with the link and the legal footer, and with what
the app adds marked. A status line says what is happening ("Mesajlar yazılıyor"), with
the attempt and the elapsed time against the 3-minute limit beside it in words, and
"İptal". The screen names no model: the model comes from the configuration, and the
messages carry one plain label, "Yapay zekâ ile hazırlandı". Once the copy has passed
the checks, the SMS says how many messages it goes out as for the longest name ("En
uzun isimle 2 SMS olarak gidecek."), and its "SMS ayrıntıları" holds the worst-case
length against the limit (SMS 160, subject 80) and why: with the Turkish character
table, seven Turkish letters (ç, ğ, ı, ş, Ğ, İ, Ş) cost two units and ö, ü, Ö, Ü and Ç
one (155 units in one part, 149 per part when split), and a character outside the
table turns the SMS into Unicode (70 and 67). These numbers come
from 3GPP TS 23.038 as Android's `GsmAlphabet.java` implements it, and Turkish networks
turn that table on; the sources, checked 2026-11-29, are in SPEC §13 ("SMS encoding").
The count is information: operators may bill differently (SPEC S-10). The backend
checks the copy before anything uses it: the JSON shape, the two variables
`{{first_name}}` and `{{campaign_url}}`, no link of its own, every percentage, amount
and date from the brief, the limits, and plain characters (no â, î or û, and in the SMS
no typographic punctuation, ₺ or emoji). A rejected answer stays on screen, dimmed,
while Claude gets the problems back for a second and a third attempt; it is not shown
as an error, since the marketer has nothing to fix (D-21). "Onaya geç" appears only
after the backend has validated the copy.

When a generation ends without copy, the partial text is cleared and the panel says
what happened, that nothing was saved, and what to do next: Claude could not meet the
rules in 3 attempts (with the last problems, in the marketer's words), refused the
brief, ran out of time, could not be reached, or the connection broke; "İptal" stops it
at once. When the Claude API rejects the request itself (a wrong key, model or setting),
both steps say that a technical problem occurred and to tell the technical team, and
what stayed as it was; trying again gets the same answer until the setting is fixed, so
the retry is not the main action (`llm_rejected`). An audience whose longest name
leaves too little room in the SMS is stopped before any call to Claude.

## Review and approval
Then the marketer reviews and approves. A switch above the checked messages renders
them for the audience's longest name or for someone without a name, who gets them
without the form of address: "{{first_name}}, sepetinde ..." becomes "Sepetinde ..."
(D-23). "Düzenle" turns a message into its edit field in place; while the marketer
types, the SMS says how many messages it goes out as and why, and names the characters
that cost more (an emoji, a circumflex), with what it would cost without them. An edit
may hold those characters: the plain-character rule binds only what Claude writes
(D-19), and every save is checked again with the other rules over the copy it was based
on, so a save from a stale tab gets the current copy instead (FR-CNT-11). "Onaya geç"
opens the approval: the channels come selected from the brief, each with its count made
again, and the messages that will go out are shown. "Onayla" counts the audience once
more and freezes it into the send queue in one transaction (D-06, D-07). If it grew,
nothing is approved and the screen shows both counts and asks again; if it shrank, it
passes and both counts stay on screen; if a longer name made a message too long, the
message's edit opens and says by how much. After approval the brief, the audience and
the messages cannot change (the API answers 409, and a database trigger refuses it
too), and the screens show the frozen counts.

**Scheduled send** (B-1, D-29). Above "Onayla", "Ne zaman gönderilsin?" is "Hemen" by
default, and the approval is then the one above. "İleri bir tarihte" opens a date and
time in Türkiye time, 5 minutes to 7 days ahead: the wall time goes to the server as
typed and is read in `DISPLAY_TZ`, whatever zone the browser is in. The approval still
counts and freezes the audience at once; each delivery is due at the chosen time, and
the claim also checks the approval's time, so nothing leaves before it, and a worker
that restarts meanwhile still sends on time. Consent is read again before each message,
as always, so whoever revokes it while the send waits drops out. Until the worker takes
the first message, "Gönderimi iptal et" on the dashboard cancels every delivery in one
transaction that locks the rows in the claim's order: either all are cancelled and
none sent, or the cancel is refused and the send goes on. A send whose time passed
while the worker was down is shown as "Gecikti" and still goes out when the worker is
back, unless the marketer cancels it; a cancelled campaign cannot be approved again.

## The send
The worker then sends. It claims the frozen deliveries from the Postgres queue in
batches, one channel at a time, and sends each message in a request of its own to the
mock provider, at most 100 a second per channel (D-01, D-24). The limiter lives in the
worker, so one worker sends at a time: it holds a Postgres advisory lock while it sends,
and a second worker on the same database stands by until the first stops. Every
attempt reads the recipient's consent again right before the call; the first one
renders the message for its recipient, checks its length and stores it, and every
retry sends that same body with the same idempotency key, so a lost answer or a worker
killed mid-send never delivers a message twice (D-05). Like a real provider, the mock
fails, answers late and says 429 now and then (`MOCK_*` in `.env.example`, A-21): a
5xx, a timeout or a lost answer is tried again after a growing, random wait (up to 5
attempts), a 429 pauses the whole channel for its Retry-After (up to 20 times), and a
refused address fails at once. When the last attempt ends without an answer, the
message may have gone, so one confirming call with the same key follows: the provider
answers with its original result if it took the message. If that call gets no answer
either, the delivery ends "sonucu bilinmiyor", never "failed" (D-05). This relies on
the mock honouring the key; most real SMS providers take none, and their adapter would
ask for the message's status by its id instead. Each SMS is counted in parts on the
text that goes out. The SMS carries the sender ID `SMS_SENDER_ID` (at most 11 ASCII
letters, digits and spaces), not `SENDER_NAME`, which signs the email (D-25).

## The dashboard
**The dashboard** (FR-OBS-01, D-26). Once approved, the "Gönderim" step is the
"Gönderim panosu". It follows `GET /api/campaigns/{id}/events`, an event stream that
sends the send's state on connect and each change within a second, and ends once the
campaign completed or was cancelled. A table holds the counts, a column per channel:
approved, sent (for SMS with the SMS that went out, each counted on the text sent),
still to send (with the retries), outcome unknown, and not sent (each kind apart);
below it the throughput over the last 10 s, how many 429 answers the provider's rate
limit gave (each pauses the channel; answers to calls in flight together share one
pause), and a pause that lasts. The status word says what the send waits for: "Durdu"
with a banner when the worker's heartbeat (written every 5 s) is more than 15 s old;
"Gönderiliyor" while messages go out; "Sırada" while other campaigns' messages go
first, with their count; "Bekliyor", with the cause, when none went out for a minute.
A scheduled send shows "Zamanlandı" until its time and "Gecikti" when the time passed
and nothing went (above). The end is "Tamamlandı" or "İptal edildi". At the end one
line per channel says the result ("SMS: onaylanan 246 kişiden 240 kişiye 251 SMS
gönderildi, 6 kişiye gönderilmedi."). "Gönderildi" means the provider accepted the
message; no delivery report says it reached the phone (§2.2 of the spec). The status
page shows the heartbeat too. There is no frequency cap yet (S-04): a new campaign is a
new send, so people who got an earlier campaign get the new one too.

## Demo mode
**Demo mode.** With no API key the app uses a demo LLM. It reads the brief with keyword
rules over a small Turkish vocabulary: city names, "son N gün/hafta/ay", sepet,
alışveriş or satın alma, ürün görüntüleme, ages ("25-40 yaş", "30 yaş üstü"), "en az N
kez", SMS and e-posta. It is not language understanding: a brief outside that
vocabulary comes back as unsupported. Its copy is a few fixed Turkish sentences around
the brief's own percentage, amount and date, with the longest SMS variant that fits
the audience's budget, streamed in small pieces so the screen fills the way it does
with Claude. To use Claude instead, put `LLM_PROVIDER=anthropic` and
`ANTHROPIC_API_KEY` in `.env`. Then one audience or content run makes at most
`3 × (1 + LLM_MAX_RETRIES)` HTTP requests, 9 by default, and gets at most 3 billed
answers, assuming that a request failing with 429, 5xx or a dropped connection is not
billed.

## The status page
http://localhost:8080/durum shows whether the UI reaches the api through nginx, whether
the api reaches the database, whether the migrations are current, how many users the
seed loaded, and which LLM provider is active. `make status` asks the same from a
terminal.

## Ports and metrics
The UI is on `127.0.0.1:8080`, the api on `8081`, the worker on `8082` and the mock
provider on `8090`; the last three serve `/healthz`, `/readyz` and `/metrics`. Postgres
is not published to the host; the opt-in developer tools add Swagger UI on `8088` and a
proxy to Postgres on `5433`, also on 127.0.0.1 (README "Developer tools", D-28). Every
process counts its HTTP requests
(`scc_http_requests_total`); the api's `/metrics` adds the LLM calls
(`scc_llm_attempts_total`, `scc_llm_request_duration_seconds`), and the worker's the send:
`scc_deliveries_total` (each delivery the worker ends: a cancel is the api's, and not
counted), `scc_provider_requests_total` and `scc_provider_request_duration_seconds`
(each provider call and what its answer meant),
`scc_queue_depth` and `scc_channel_paused` (FR-OBS-02). Labels come from fixed sets
(channel, state, answer class, route pattern), never a campaign, a user or a path.
