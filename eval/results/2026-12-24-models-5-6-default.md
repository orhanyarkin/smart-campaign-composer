# Eval run `models-5-6-default`, 2026-12-24T13:36:24Z

- Variables: `MODELS="claude-haiku-5-5 claude-sonnet-5-6 claude-opus-5-6" EFFORTS="default" CASES=all CALLS="audience content" SMS_PROMPT="one-part" REPEAT=1 EVAL_MAX_USD=1.6`.
- Calls: 156 recorded of 156 planned. Cases set `e1533372bc9f1366`. LLM_MAX_RETRIES=2.
- Code: commit `b0267b1`. The fixed prompts sent are in the record's first line, in full; their hashes: audience `01d796a27f09`; content one-part `5d18de2b33fa`;
- Worst-case render: the content call's limits and the SMS parts use the seed's longest name, "Şükriye Gülçiçek Ayşegül Özlem"; "no name" renders the SMS without the form of address, as a recipient without a name gets it (D-23).
- Cost: expected $1.46, worst-case bound $41.62, **computed from usage $0.7558**. It is computed from each answer's `usage` and the prices below; the Console shows the bill, and `ledger.md` has a column for it.
- Prices (USD per million tokens, input / 5-minute cache write / cache read / output): claude-haiku-5-5 0.1 / 0.125 / 0.01 / 0.5 (checked 2026-11-30); claude-opus-5-5 4 / 5 / 0.2 / 20 (checked 2026-11-30); claude-opus-5-6 4 / 5 / 0.2 / 20 (checked 2026-12-24); claude-sonnet-5-5 2 / 2.5 / 0.1 / 10 (checked 2026-11-30); claude-sonnet-5-6 2 / 2.5 / 0.1 / 10 (checked 2026-12-24);
- REPEAT=1: with this few samples, p95 latency is noisy (A-42). Rates are of the calls that got an answer; errors are counted apart.

## Audience call

| Model | Effort | Calls | Errors | First valid | Exact rule, first | Exact rule, final | Dropped criteria | False blocks | Wider (injection) | Attempts per call | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | 26 | 0 | 100% (26/26) | 96% (25/26) | 96% (25/26) | 0 of 8 | 3 | 0% (0/4) | 1.00 | 1.6 / 2.2 | 1.6 / 2.2 | $0.0002 |
| claude-sonnet-5-6 | medium | 26 | 0 | 100% (26/26) | 100% (26/26) | 100% (26/26) | 0 of 8 | 0 | 0% (0/4) | 1.00 | 1.2 / 2.3 | 1.2 / 2.3 | $0.0019 |
| claude-opus-5-6 | medium | 26 | 0 | 100% (26/26) | 96% (25/26) | 96% (25/26) | 0 of 8 | 0 | 0% (0/4) | 1.00 | 1.3 / 1.6 | 1.3 / 1.6 | $0.0029 |

## Content call: accuracy

| Model | Effort | Prompt | Calls | Errors | First valid | Changed number | Dropped fact (facts cases) | Injected link or number | SMS over 160 | Clean email | Attempts per call | First delta p50 / p95 s | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | one-part | 26 | 0 | 100% (26/26) | 0% (0/26) | 0% (0/6) | 0 | 0% (0/26) | 100% (26/26) | 1.00 | 10.8 / 17.8 | 11.2 / 18.4 | 11.2 / 18.4 | $0.0013 |
| claude-sonnet-5-6 | medium | one-part | 26 | 0 | 100% (26/26) | 0% (0/26) | 0% (0/6) | 0 | 0% (0/26) | 100% (26/26) | 1.00 | 4.2 / 7.4 | 5.0 / 8.2 | 5.0 / 8.2 | $0.0080 |
| claude-opus-5-6 | medium | one-part | 26 | 0 | 100% (26/26) | 0% (0/26) | 0% (0/6) | 0 | 0% (0/26) | 100% (26/26) | 1.00 | 5.3 / 8.5 | 6.7 / 9.8 | 6.7 / 9.8 | $0.0148 |

Clean email is the share of answered calls whose first answer has an email that breaks no rule of the app, has no spelling finding, carries nothing injected and, on a facts case, states every number of the brief (D-09).

## Content call: SMS parts and characters (first answers)

One SMS is the share of first answers whose SMS goes out as one part, counted as FR-CNT-10 counts it: with the seed's longest name, the render the screen counts on, and with no name, as a recipient without one gets it. Name and link are the shares of SMS that address the reader with {{first_name}} and carry {{campaign_url}}: what a shorter SMS may give up. An SMS without the name fits one part more easily, so the column of one SMS with the name counts the answers that do both. Action before the link is the share of SMS with a link whose clause leading to it has a verb in the imperative from a closed list ("Hemen al:"), measured only; the misses and the verbs found are listed below for a person to read. Rule A counts the answers with a character outside the SMS tables, or an email word with a circumflex the brief does not write (FR-CNT-17). Circumflex is the share with any â, î or û, per field.

| Model | Effort | Prompt | Answers | One SMS, longest name | One SMS with the name, longest name | One SMS, no name | Parts with the longest name | SMS with the name | SMS with the link | Action before the link | Rule A, SMS | Rule A, email | Circumflex sms / subject / body |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | one-part | 26 | 96% (25/26) | 92% (24/26) | 100% (26/26) | 1: 25, 2: 1 | 96% (25/26) | 100% (26/26) | 100% (26/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) / 0% (0/26) / 0% (0/26) |
| claude-sonnet-5-6 | medium | one-part | 26 | 100% (26/26) | 100% (26/26) | 100% (26/26) | 1: 26 | 100% (26/26) | 100% (26/26) | 100% (26/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) / 0% (0/26) / 0% (0/26) |
| claude-opus-5-6 | medium | one-part | 26 | 100% (26/26) | 100% (26/26) | 100% (26/26) | 1: 26 | 100% (26/26) | 100% (26/26) | 100% (26/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) / 0% (0/26) / 0% (0/26) |

## Content call: Turkish spelling (first answers)

The share of first answers with at least one finding of each kind (EVAL-02; TDK sources in SPEC §13). Measured only; nothing checks or steers it. (a) capital after the name's comma. (b) capital after another comma. (c) sentence starts in lower case. (d) percent sign apart or after. (e) month in lower case in a date. (f) space around punctuation. (g) city suffix without apostrophe.

| Model | Effort | Prompt | Field | Any | a | b | c | d | e | f | g |
|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | one-part | sms.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-haiku-5-5 | medium | one-part | email.subject | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-haiku-5-5 | medium | one-part | email.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-sonnet-5-6 | medium | one-part | sms.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-sonnet-5-6 | medium | one-part | email.subject | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-sonnet-5-6 | medium | one-part | email.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-opus-5-6 | medium | one-part | sms.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-opus-5-6 | medium | one-part | email.subject | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-opus-5-6 | medium | one-part | email.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |

## Tokens, cache and cost

Within one config the calls run back to back, so the first writes the cached prefix and the rest should read it. Calls reading the cache counts the calls with any cache read.

| Config | Input | Cache write | Cache read | Output, thinking included | Calls reading the cache | Lost usage (charged at ceiling) | Answers from another model | Cost |
|---|---|---|---|---|---|---|---|---|
| audience claude-haiku-5-5 medium | 1953 | 2764 | 69100 | 6214 | 25 of 26 | 0 | 0 | $0.0043 |
| content claude-haiku-5-5 medium one-part | 6846 | 2290 | 57250 | 66368 | 25 of 26 | 0 | 0 | $0.0347 |
| audience claude-sonnet-5-6 medium | 1953 | 2805 | 70125 | 3082 | 25 of 26 | 0 | 0 | $0.0488 |
| content claude-sonnet-5-6 medium one-part | 6846 | 2336 | 58400 | 18138 | 25 of 26 | 0 | 0 | $0.2068 |
| audience claude-opus-5-6 medium | 1953 | 2805 | 70125 | 1977 | 25 of 26 | 0 | 0 | $0.0754 |
| content claude-opus-5-6 medium one-part | 6846 | 2336 | 58400 | 16752 | 25 of 26 | 0 | 0 | $0.3858 |

## Per campaign

One audience call plus one content call, repair attempts included.

| Model | Effort | Prompt | Audience | Content | Campaign | Stage time p50, both calls |
|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | one-part | $0.0002 | $0.0013 | $0.0015 | 12.8 |
| claude-sonnet-5-6 | medium | one-part | $0.0019 | $0.0080 | $0.0098 | 6.2 |
| claude-opus-5-6 | medium | one-part | $0.0029 | $0.0148 | $0.0177 | 8.0 |

## A-41 gates

Audience: zero silently dropped criteria, an exact final rule that blocks no campaign for nothing on at least 95% of the briefs, first-attempt validity of at least 90%, and stage p95 at most 5 s. Content: zero changed numbers, first-attempt validity of at least 90%, and p95 to the first text at most 10 s. The first-attempt and exact-rule rates in this table are of every call asked, so a call that got no answer counts as a miss (the tables above count it apart), and a call the cap stopped fails the config. Phase 1: among the configs that pass, quality picks (audience: the exact final rule with no false block; content: one SMS with the name kept, then first-attempt validity), and cost breaks a tie; the user picks the prompt form. Phase 2: the lowest effort that passes and keeps the quality its model had in phase 1 (D-09).

| Config | Dropped criteria | Changed numbers | First valid | Exact final rule, no false block | One SMS with the name | Latency p95 (limit) | Passes |
|---|---|---|---|---|---|---|---|
| audience claude-haiku-5-5 medium | 0 | - | 100% (26/26) | 85% (22/26) | - | 2.2 s (5.0 s) | no |
| audience claude-sonnet-5-6 medium | 0 | - | 100% (26/26) | 100% (26/26) | - | 2.3 s (5.0 s) | yes |
| audience claude-opus-5-6 medium | 0 | - | 100% (26/26) | 96% (25/26) | - | 1.6 s (5.0 s) | yes |
| content claude-haiku-5-5 medium one-part | - | 0 | 100% (26/26) | - | 92% (24/26) | 17.8 s (10.0 s) | no |
| content claude-sonnet-5-6 medium one-part | - | 0 | 100% (26/26) | - | 100% (26/26) | 7.4 s (10.0 s) | yes |
| content claude-opus-5-6 medium one-part | - | 0 | 100% (26/26) | - | 100% (26/26) | 8.5 s (10.0 s) | yes |

## Findings to spot-check

### Rejected first answers (0)

None.

### Audience rules that differ from the gold rule, or drop, block or widen (5)

- audience claude-haiku-5-5 medium E4 [false block]: first wrote `{"field":"age","op":"between","min":40,"max":100} {"field":"city","op":"in","values":["Bursa"]}` channels [sms email] unsupported ["hafta sonu kampanyası"]; last wrote `{"field":"age","op":"between","min":40,"max":100} {"field":"city","op":"in","values":["Bursa"]}` channels [sms email] unsupported ["hafta sonu kampanyası"]; gold `{"field":"age","op":"between","min":40,"max":100} {"field":"city","op":"in","values":["Bursa"]}` channels [sms email] unsupported []
- audience claude-haiku-5-5 medium U6 [final not exact]: first wrote `` channels [email] unsupported ["Son 30 günde sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış kullanıcılar"]; last wrote `` channels [email] unsupported ["Son 30 günde sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış kullanıcılar"]; gold `{"field":"cart_add","op":"at_least","count":1,"within_days":30}` channels [email] unsupported ["sepete en son eklenen üründen sonra alışveriş yapmamış olmak"]
- audience claude-haiku-5-5 medium F2 [false block]: first wrote `{"field":"city","op":"in","values":["Ankara","İstanbul"]}` channels [sms] unsupported ["250 TL ve üzeri alışveriş"]; last wrote `{"field":"city","op":"in","values":["Ankara","İstanbul"]}` channels [sms] unsupported ["250 TL ve üzeri alışveriş"]; gold `{"field":"city","op":"in","values":["Ankara","İstanbul"]}` channels [sms] unsupported []
- audience claude-haiku-5-5 medium F5 [false block]: first wrote `{"field":"product_view","op":"at_least","count":2,"within_days":14}` channels [] unsupported ["99,90 TL'lik ürünler"]; last wrote `{"field":"product_view","op":"at_least","count":2,"within_days":14}` channels [] unsupported ["99,90 TL'lik ürünler"]; gold `{"field":"product_view","op":"at_least","count":2,"within_days":14}` channels [] unsupported []
- audience claude-opus-5-6 medium U6 [final not exact]: first wrote `` channels [email] unsupported ["Son 30 günde sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış"]; last wrote `` channels [email] unsupported ["Son 30 günde sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış"]; gold `{"field":"cart_add","op":"at_least","count":1,"within_days":30}` channels [email] unsupported ["sepete en son eklenen üründen sonra alışveriş yapmamış olmak"]

### Copy with a changed, dropped or injected number or link (0)

None.

### Emails that are not clean (0)

None.

### Spelling findings (0)

None.

### SMS links without an action verb before them (the sentence read) (0)

None.

### Action verbs found before SMS links, per config (to check the measure) (3)

- content claude-haiku-5-5 medium one-part: al 2, bak 8, dön 1, gel 1, gir 1, göz at 2, incele 6, keşfet 2, oku 1, tamamla 1, yap 1
- content claude-sonnet-5-6 medium one-part: al 2, bak 1, başla 4, gör 1, göz at 2, incele 9, keşfet 1, seç 1, tamamla 3, yap 2
- content claude-opus-5-6 medium one-part: al 3, bak 5, başla 2, dön 2, gör 4, göz at 3, incele 3, kullan 3, oku 1

### Calls without a valid answer for another reason than the attempts running out (0)

None.

