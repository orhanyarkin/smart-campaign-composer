# Sources

The long form of the README's [Sources](../README.md#sources) section. Every claim
about the outside world in the README and in the documents under `docs/` carries its
link and the date it was checked where it is made. In one list:

- Postgres image, the password variables: https://hub.docker.com/_/postgres (checked
  2026-11-28)
- GitHub, Dependabot alerts:
  https://docs.github.com/en/code-security/dependabot/dependabot-alerts/configuring-dependabot-alerts
  (checked 2026-11-29)
- GitHub, protected branches:
  https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches
  (checked 2026-11-29)
- One-click unsubscribe: RFC 8058, https://www.rfc-editor.org/rfc/rfc8058; Google's
  sender guidelines, https://support.google.com/a/answer/81126; Yahoo's,
  https://senders.yahooinc.com/best-practices/ (checked 2026-11-30)
- İYS and the Yönetmelik:
  https://mevzuat.gov.tr/anasayfa/MevzuatFihristDetayIframe?MevzuatNo=20914&MevzuatTertip=5&MevzuatTur=7
  (checked 2026-11-28)
- SMS sender ID registration in Turkey: Twilio's Turkey guidelines,
  https://www.twilio.com/en-us/guidelines/tr/sms (checked 2026-12-01)
- Idempotency at send APIs (checked 2026-11-28): Twilio,
  https://www.twilio.com/docs/messaging/api/message-resource; AWS SES v2,
  https://docs.aws.amazon.com/ses/latest/APIReference-V2/API_SendEmail.html; SendGrid,
  https://www.twilio.com/docs/sendgrid/api-reference/mail-send/mail-send; Infobip,
  https://www.infobip.com/docs/developer-resources/api-fundamentals/idempotent-message-sending;
  Netgsm, https://api-docs.netgsm.com.tr/sms/sending/send-sms.md
- SMS encoding, the Turkish character table and SMS parts: 3GPP TS 23.038 as Android's
  `GsmAlphabet.java` implements it (checked 2026-11-29; the links are in SPEC §13,
  "SMS encoding")
- The `security-guidance` plugin's behaviour: its own README, version 2.0.21 (read
  2026-12-01)
- HyperFrames, considered for the README demo (D-30):
  https://github.com/heygen-com/hyperframes and
  https://developers.heygen.com/hyperframes-overview (checked 2026-12-02)
- Playwright's screencast and its action decorations (D-30):
  https://playwright.dev/docs/videos, then the types of the installed 1.65.1 (checked
  2026-12-02)
- A README image over about 10 MB failing on GitHub's image proxy (D-30): only forum
  answers, such as
  https://kiwix.lema.org/stackoverflow.com_en_all_2023-11/questions/37750270/unable-to-embed-a-gif-on-imgur-to-a-readme-md-on-github
  (checked 2026-12-02, not verified)

SPEC §13 holds the research behind the spec, each with its source and checked date:
the Claude API (effort, structured outputs, streaming, prompt caching, prices), SMS
sender IDs, batch send requests, Turkish spelling and marketing SMS copy.
