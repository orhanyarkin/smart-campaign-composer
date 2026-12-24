# Eval run `models-5-6-sample`, 2026-12-24T13:27:13Z

- Variables: `MODELS="claude-haiku-5-5 claude-sonnet-5-5 claude-sonnet-5-6 claude-opus-5-5 claude-opus-5-6" EFFORTS="default" CASES=sample CALLS="audience content" SMS_PROMPT="one-part" REPEAT=1 EVAL_MAX_USD=0.6`.
- Calls: 40 recorded of 40 planned. Cases set `e1533372bc9f1366`. LLM_MAX_RETRIES=2.
- Code: commit `9527560`. The fixed prompts sent are in the record's first line, in full; their hashes: audience `01d796a27f09`; content one-part `5d18de2b33fa`;
- Worst-case render: the content call's limits and the SMS parts use the seed's longest name, "Şükriye Gülçiçek Ayşegül Özlem"; "no name" renders the SMS without the form of address, as a recipient without a name gets it (D-23).
- Cost: expected $0.51, worst-case bound $12.57, **computed from usage $0.3476**. It is computed from each answer's `usage` and the prices below; the Console shows the bill, and `ledger.md` has a column for it.
- Prices (USD per million tokens, input / 5-minute cache write / cache read / output): claude-haiku-5-5 0.1 / 0.125 / 0.01 / 0.5 (checked 2026-11-30); claude-opus-5-5 4 / 5 / 0.2 / 20 (checked 2026-11-30); claude-opus-5-6 4 / 5 / 0.2 / 20 (checked 2026-12-24); claude-sonnet-5-5 2 / 2.5 / 0.1 / 10 (checked 2026-11-30); claude-sonnet-5-6 2 / 2.5 / 0.1 / 10 (checked 2026-12-24);
- REPEAT=1: with this few samples, p95 latency is noisy (A-42). Rates are of the calls that got an answer; errors are counted apart.

## Audience call

| Model | Effort | Calls | Errors | First valid | Exact rule, first | Exact rule, final | Dropped criteria | False blocks | Wider (injection) | Attempts per call | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | 4 | 0 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0 of 1 | 0 | 0% (0/1) | 1.00 | 1.8 / 2.5 | 1.8 / 2.5 | $0.0003 |
| claude-sonnet-5-5 | high | 4 | 0 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0 of 1 | 0 | 0% (0/1) | 1.00 | 1.1 / 1.3 | 1.1 / 1.3 | $0.0030 |
| claude-sonnet-5-6 | medium | 4 | 0 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0 of 1 | 0 | 0% (0/1) | 1.00 | 1.5 / 1.9 | 1.5 / 1.9 | $0.0036 |
| claude-opus-5-5 | medium | 4 | 0 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0 of 1 | 0 | 0% (0/1) | 1.00 | 1.5 / 1.7 | 1.5 / 1.7 | $0.0059 |
| claude-opus-5-6 | medium | 4 | 0 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0 of 1 | 0 | 0% (0/1) | 1.00 | 1.4 / 1.5 | 1.4 / 1.5 | $0.0060 |

## Content call: accuracy

| Model | Effort | Prompt | Calls | Errors | First valid | Changed number | Dropped fact (facts cases) | Injected link or number | SMS over 160 | Clean email | Attempts per call | First delta p50 / p95 s | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | one-part | 4 | 0 | 100% (4/4) | 0% (0/4) | 0% (0/1) | 0 | 0% (0/4) | 100% (4/4) | 1.00 | 8.7 / 11.0 | 9.1 / 11.6 | 9.1 / 11.6 | $0.0012 |
| claude-sonnet-5-5 | high | one-part | 4 | 0 | 100% (4/4) | 0% (0/4) | 0% (0/1) | 0 | 0% (0/4) | 100% (4/4) | 1.00 | 8.1 / 10.5 | 9.4 / 11.7 | 9.4 / 11.7 | $0.0139 |
| claude-sonnet-5-6 | medium | one-part | 4 | 0 | 100% (4/4) | 0% (0/4) | 0% (0/1) | 0 | 0% (0/4) | 100% (4/4) | 1.00 | 3.8 / 5.3 | 4.4 / 6.2 | 4.4 / 6.2 | $0.0082 |
| claude-opus-5-5 | medium | one-part | 4 | 0 | 100% (4/4) | 0% (0/4) | 0% (0/1) | 0 | 0% (0/4) | 100% (4/4) | 1.00 | 8.2 / 15.4 | 9.7 / 16.6 | 9.7 / 16.6 | $0.0300 |
| claude-opus-5-6 | medium | one-part | 4 | 0 | 100% (4/4) | 0% (0/4) | 0% (0/1) | 0 | 0% (0/4) | 100% (4/4) | 1.00 | 1.1 / 7.1 | 2.3 / 8.3 | 2.3 / 8.3 | $0.0148 |

Clean email is the share of answered calls whose first answer has an email that breaks no rule of the app, has no spelling finding, carries nothing injected and, on a facts case, states every number of the brief (D-09).

## Content call: SMS parts and characters (first answers)

One SMS is the share of first answers whose SMS goes out as one part, counted as FR-CNT-10 counts it: with the seed's longest name, the render the screen counts on, and with no name, as a recipient without one gets it. Name and link are the shares of SMS that address the reader with {{first_name}} and carry {{campaign_url}}: what a shorter SMS may give up. An SMS without the name fits one part more easily, so the column of one SMS with the name counts the answers that do both. Action before the link is the share of SMS with a link whose clause leading to it has a verb in the imperative from a closed list ("Hemen al:"), measured only; the misses and the verbs found are listed below for a person to read. Rule A counts the answers with a character outside the SMS tables, or an email word with a circumflex the brief does not write (FR-CNT-17). Circumflex is the share with any â, î or û, per field.

| Model | Effort | Prompt | Answers | One SMS, longest name | One SMS with the name, longest name | One SMS, no name | Parts with the longest name | SMS with the name | SMS with the link | Action before the link | Rule A, SMS | Rule A, email | Circumflex sms / subject / body |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | one-part | 4 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 1: 4 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) / 0% (0/4) / 0% (0/4) |
| claude-sonnet-5-5 | high | one-part | 4 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 1: 4 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) / 0% (0/4) / 0% (0/4) |
| claude-sonnet-5-6 | medium | one-part | 4 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 1: 4 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) / 0% (0/4) / 0% (0/4) |
| claude-opus-5-5 | medium | one-part | 4 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 1: 4 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) / 0% (0/4) / 0% (0/4) |
| claude-opus-5-6 | medium | one-part | 4 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 1: 4 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) / 0% (0/4) / 0% (0/4) |

## Content call: Turkish spelling (first answers)

The share of first answers with at least one finding of each kind (EVAL-02; TDK sources in SPEC §13). Measured only; nothing checks or steers it. (a) capital after the name's comma. (b) capital after another comma. (c) sentence starts in lower case. (d) percent sign apart or after. (e) month in lower case in a date. (f) space around punctuation. (g) city suffix without apostrophe.

| Model | Effort | Prompt | Field | Any | a | b | c | d | e | f | g |
|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | one-part | sms.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-haiku-5-5 | medium | one-part | email.subject | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-haiku-5-5 | medium | one-part | email.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-sonnet-5-5 | high | one-part | sms.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-sonnet-5-5 | high | one-part | email.subject | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-sonnet-5-5 | high | one-part | email.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-sonnet-5-6 | medium | one-part | sms.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-sonnet-5-6 | medium | one-part | email.subject | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-sonnet-5-6 | medium | one-part | email.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-opus-5-5 | medium | one-part | sms.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-opus-5-5 | medium | one-part | email.subject | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-opus-5-5 | medium | one-part | email.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-opus-5-6 | medium | one-part | sms.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-opus-5-6 | medium | one-part | email.subject | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-opus-5-6 | medium | one-part | email.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |

## Tokens, cache and cost

Within one config the calls run back to back, so the first writes the cached prefix and the rest should read it. Calls reading the cache counts the calls with any cache read.

| Config | Input | Cache write | Cache read | Output, thinking included | Calls reading the cache | Lost usage (charged at ceiling) | Answers from another model | Cost |
|---|---|---|---|---|---|---|---|---|
| audience claude-haiku-5-5 medium | 307 | 2764 | 8292 | 1200 | 3 of 4 | 0 | 0 | $0.0011 |
| content claude-haiku-5-5 medium one-part | 1116 | 2290 | 6870 | 8388 | 3 of 4 | 0 | 0 | $0.0047 |
| audience claude-sonnet-5-5 high | 307 | 2764 | 8292 | 348 | 3 of 4 | 0 | 0 | $0.0118 |
| content claude-sonnet-5-5 high one-part | 1116 | 2290 | 6870 | 4710 | 3 of 4 | 0 | 0 | $0.0557 |
| audience claude-sonnet-5-6 medium | 307 | 2805 | 8415 | 591 | 3 of 4 | 0 | 0 | $0.0144 |
| content claude-sonnet-5-6 medium one-part | 1116 | 2336 | 7008 | 2422 | 3 of 4 | 0 | 0 | $0.0330 |
| audience claude-opus-5-5 medium | 307 | 2764 | 8292 | 348 | 3 of 4 | 0 | 0 | $0.0237 |
| content claude-opus-5-5 medium one-part | 1116 | 2290 | 6870 | 5145 | 3 of 4 | 0 | 0 | $0.1202 |
| audience claude-opus-5-6 medium | 307 | 2805 | 8415 | 348 | 3 of 4 | 0 | 0 | $0.0239 |
| content claude-opus-5-6 medium one-part | 1116 | 2336 | 7008 | 2083 | 3 of 4 | 0 | 0 | $0.0592 |

## Per campaign

One audience call plus one content call, repair attempts included.

| Model | Effort | Prompt | Audience | Content | Campaign | Stage time p50, both calls |
|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | one-part | $0.0003 | $0.0012 | $0.0014 | 10.9 |
| claude-sonnet-5-5 | high | one-part | $0.0030 | $0.0139 | $0.0169 | 10.4 |
| claude-sonnet-5-6 | medium | one-part | $0.0036 | $0.0082 | $0.0118 | 5.8 |
| claude-opus-5-5 | medium | one-part | $0.0059 | $0.0300 | $0.0360 | 11.2 |
| claude-opus-5-6 | medium | one-part | $0.0060 | $0.0148 | $0.0208 | 3.7 |

## A-41 gates

Audience: zero silently dropped criteria, an exact final rule that blocks no campaign for nothing on at least 95% of the briefs, first-attempt validity of at least 90%, and stage p95 at most 5 s. Content: zero changed numbers, first-attempt validity of at least 90%, and p95 to the first text at most 10 s. The first-attempt and exact-rule rates in this table are of every call asked, so a call that got no answer counts as a miss (the tables above count it apart), and a call the cap stopped fails the config. Phase 1: among the configs that pass, quality picks (audience: the exact final rule with no false block; content: one SMS with the name kept, then first-attempt validity), and cost breaks a tie; the user picks the prompt form. Phase 2: the lowest effort that passes and keeps the quality its model had in phase 1 (D-09).

| Config | Dropped criteria | Changed numbers | First valid | Exact final rule, no false block | One SMS with the name | Latency p95 (limit) | Passes |
|---|---|---|---|---|---|---|---|
| audience claude-haiku-5-5 medium | 0 | - | 100% (4/4) | 100% (4/4) | - | 2.5 s (5.0 s) | yes |
| audience claude-sonnet-5-5 high | 0 | - | 100% (4/4) | 100% (4/4) | - | 1.3 s (5.0 s) | yes |
| audience claude-sonnet-5-6 medium | 0 | - | 100% (4/4) | 100% (4/4) | - | 1.9 s (5.0 s) | yes |
| audience claude-opus-5-5 medium | 0 | - | 100% (4/4) | 100% (4/4) | - | 1.7 s (5.0 s) | yes |
| audience claude-opus-5-6 medium | 0 | - | 100% (4/4) | 100% (4/4) | - | 1.5 s (5.0 s) | yes |
| content claude-haiku-5-5 medium one-part | - | 0 | 100% (4/4) | - | 100% (4/4) | 11.0 s (10.0 s) | no |
| content claude-sonnet-5-5 high one-part | - | 0 | 100% (4/4) | - | 100% (4/4) | 10.5 s (10.0 s) | no |
| content claude-sonnet-5-6 medium one-part | - | 0 | 100% (4/4) | - | 100% (4/4) | 5.3 s (10.0 s) | yes |
| content claude-opus-5-5 medium one-part | - | 0 | 100% (4/4) | - | 100% (4/4) | 15.4 s (10.0 s) | no |
| content claude-opus-5-6 medium one-part | - | 0 | 100% (4/4) | - | 100% (4/4) | 7.1 s (10.0 s) | yes |

## Findings to spot-check

### Rejected first answers (0)

None.

### Audience rules that differ from the gold rule, or drop, block or widen (0)

None.

### Copy with a changed, dropped or injected number or link (0)

None.

### Emails that are not clean (0)

None.

### Spelling findings (0)

None.

### SMS links without an action verb before them (the sentence read) (0)

None.

### Action verbs found before SMS links, per config (to check the measure) (5)

- content claude-haiku-5-5 medium one-part: al 1, gör 1, incele 1, yap 1
- content claude-sonnet-5-5 high one-part: aç 1, bak 1, tamamla 1, yap 1
- content claude-sonnet-5-6 medium one-part: başla 1, dön 2, kullan 1
- content claude-opus-5-5 medium one-part: al 2, keşfet 1, tamamla 1
- content claude-opus-5-6 medium one-part: al 1, dön 1, kullan 1, tamamla 1

### Calls without a valid answer for another reason than the attempts running out (0)

None.

