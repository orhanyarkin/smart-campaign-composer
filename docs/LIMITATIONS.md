# Known limitations

The long form of the README's [Known limitations](../README.md#known-limitations)
section: what the app leaves out on purpose, and what a real system would do (SPEC §2.2
holds the same table).

| Item | Reason, and what a real system would do |
|---|---|
| Login, roles, SSO, four-eyes approval | One local operator is assumed, and the API has no authentication. A real system signs users in with SSO and has the campaign approved by someone other than its author; the approval record already keeps what was approved (the content hash, the channels, the counts, the time), so it would add who approved it |
| Real SMS and email providers | CASE asks for a mock. The provider adapter (`internal/provider`) is the seam |
| Delivery reports | Only the provider's acceptance is known: "gönderildi" means accepted, not that it reached the phone or the inbox |
| İYS | The consent fields on the user table stand in for İYS (below) |
| DKIM, SPF and DMARC | The sending provider signs; RFC 8058 needs its signature to cover the unsubscribe headers (FR-CNT-15). The mock signs nothing |
| A third-party or branded short link | Our own `/r/{code}` redirect covers the SMS link (below) |
| Several sending workers | One worker sends at a time, under an advisory lock; a second stands by. Scaling out needs a distributed limiter first (below). If the sending worker's host drops off the network without closing its connection, the lock stays with it until TCP notices, which with the operating system's default keepalive can take well over a minute (assumption; D-01) |
| SMS sender ID registration | Turkish networks block messages with an unregistered sender ID from 2026-11-18 (Twilio's Turkey guidelines, https://www.twilio.com/en-us/guidelines/tr/sms, checked 2026-12-01); the sending provider registers it. `SMS_SENDER_ID` is an obvious placeholder (D-25) |
| A mock provider that survives a restart | Its dedupe record and delivery counts live in memory, so a mock restarted during a send forgets them. A real provider keeps them |
| Editing the rule by hand, event order, OR across fields | The rule comes only from the brief (S-01, S-02) |
| HTML email | Plain text only, marked `tr` |
| Pausing or cancelling a campaign that is sending | Not built (S-07). A scheduled send can be cancelled until the worker takes its first message (B-1) |
| Changing a scheduled send's time, approving a cancelled campaign again | Not built (the user's decision, 2026-12-02): a campaign has one approval and it is final (D-06, D-29), so a cancelled campaign stays cancelled. To send it after all, the marketer starts a new campaign from the same brief. A real system would let the approver move the time, with a new approval record |
| A late scheduled send expiring by itself | Not built (the user's decision, 2026-12-02, D-29): a send whose time passed while the worker was not running goes out as soon as the worker is back. The dashboard says it is late and why, and the marketer cancels it if late is too late. A real system might let the marketer set a "do not send after" time per campaign |
| Sending again what used up its retries | Not built (S-05) |
| Frequency capping | Not built (S-04): a new campaign is a new send, and people who got an earlier one get it too; the screen does not warn |
| Several tenants, a UI in other languages | One tenant, Turkish UI |
| Data retention and KVKK deletion | Not part of the case |
| Monitoring, alerting and tracing | The api, the worker and the mock provider serve `/metrics` in the Prometheus text format, ready to be scraped, with `/healthz` and `/readyz`, and log JSON lines with a request id (FR-OBS-02, FR-OBS-03). Nothing collects them here: there is no Prometheus server, no Grafana, no alert and no tracing, and the dashboard and the status page are the only views. A real system would scrape the three, chart them, alert on a stale worker heartbeat (today in `/api/status` and the dashboard's stats, not yet a metric), a queue that does not drain, a rise in provider errors, 429s or unknown outcomes, and failing LLM calls, and trace a campaign from the api through the queue to the provider (OpenTelemetry, with the trace id kept on the delivery) |
| Turkish grammar of the copy | No rule checks it and the eval measures only the rules; the marketer catches it at approval ([EVAL.md](EVAL.md)). An LLM judge for the eval is B-4 |

**When to move the queue to RabbitMQ or Kafka.** Today one Postgres holds the data and
the queue: approval writes one row per person and channel, each attempt updates it,
and one worker sends at most 100 a second per channel. The measurements
([MEASUREMENTS.md](MEASUREMENTS.md)) show the limit, not the database, sets the
speed. The thresholds below are assumptions, not measured:
- *A higher send rate* needs several sending workers, and so a limiter they share (S-13),
  in Redis or in a Postgres table, before any broker helps; the advisory lock keeps
  this app to one sender until then. (assumption)
- *Volume.* CASE speaks of messages to millions of people every day. Tens of millions of
  queue rows a day, each written several times, would compete with the app's own
  queries and keep vacuum busy; that is where a broker would take the queue off the
  database. (assumption)
- *Other consumers of the send events* (delivery reports, analytics, a CRM) would fit a
  log such as Kafka better than polling this table. (assumption)
- The price of moving: approve and enqueue are one transaction today. With a broker
  they are not, so the approval would write an outbox row and a relay would publish it
  (D-01).

**İYS.** The Yönetmelik behind İYS asks that commercial consent be recorded in İYS, that
every message carry a way to opt out, honoured within 3 business days, and that an SMS
name its sender (articles 5(3), 7(12), 9(4), 10(1), 8(3); RG 29417, amended by RG 31227,
https://mevzuat.gov.tr/anasayfa/MevzuatFihristDetayIframe?MevzuatNo=20914&MevzuatTertip=5&MevzuatTur=7,
checked 2026-11-28). Here the user table's consent fields stand in for İYS, the SMS
carries a placeholder RET line and sender ID, and the email's unsubscribe link takes
effect at once. A real system would read consent from İYS before the send and write
opt-outs back to it.

**The link shortener.** The SMS link is `/r/{code}`, served by the api: the code is drawn
at approval and redirects only to the campaign URL stored then (NFR-SEC-05). A branded
short domain, or a third-party shortener with click statistics, is S-14. The SMS budget
counts the link's real length.

**Idempotency at real providers.** The mock honours the `Idempotency-Key` header, and the
confirming call after an unknown outcome relies on it (D-05). Most real send APIs take
no such key (checked 2026-11-28, SPEC §13):
- Twilio Messaging: no key; look the message up by its SID, or by To, From and date
  (https://www.twilio.com/docs/messaging/api/message-resource).
- AWS SES v2: no key (https://docs.aws.amazon.com/ses/latest/APIReference-V2/API_SendEmail.html).
- SendGrid: no key; `custom_args` travel with the message
  (https://www.twilio.com/docs/sendgrid/api-reference/mail-send/mail-send).
- Infobip: opt-in idempotency on your own `messageId`
  (https://www.infobip.com/docs/developer-resources/api-fundamentals/idempotent-message-sending).
- Netgsm: no dedupe; a `referenceId` appears in the reports
  (https://api-docs.netgsm.com.tr/sms/sending/send-sms.md).

A real adapter would send its own reference with each message and, after an unknown
outcome, ask the provider for that message's status instead of sending again.

**Found in the code tour and kept** (`ai-sessions/09b-code-tour.txt`, before delivery):
- The count the marketer saw, which approval compares with the frozen count, is the
  one the screen sends back; the server does not keep the last count it showed (B2).
  With no authentication, the person this protects is the marketer themself.
- `rule_hash` is computed over Go's JSON of the rule, while the rule is stored as
  `jsonb`, which reorders keys; the hash cannot be recomputed from the stored bytes
  without decoding the rule first. Nothing checks it today (B3).
- The dashboard reconnects every 2 s forever to a campaign that is gone; a trigger
  keeps an approved campaign from being deleted, so this does not happen (B5).
- The count of other campaigns' messages ahead in the queue is two counts a second per
  open page, and grows with the queue; at millions of rows it would need a bound (B6,
  D-26).
