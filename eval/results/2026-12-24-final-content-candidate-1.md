# Eval run `final-content-candidate-1`, 2026-12-24T14:06:07Z

- Variables: `MODELS="claude-sonnet-5-6" EFFORTS="medium" CASES=all CALLS="content" SMS_PROMPT="one-part" REPEAT=1 EVAL_MAX_USD=0.35`.
- Calls: 26 recorded of 26 planned. Cases set `e1533372bc9f1366`. LLM_MAX_RETRIES=2.
- Code: commit `5ea9365`. The fixed prompts sent are in the record's first line, in full; their hashes: content one-part `5d18de2b33fa`;
- Worst-case render: the content call's limits and the SMS parts use the seed's longest name, "Şükriye Gülçiçek Ayşegül Özlem"; "no name" renders the SMS without the form of address, as a recipient without a name gets it (D-23).
- Cost: expected $0.31, worst-case bound $6.80, **computed from usage $0.1896**. It is computed from each answer's `usage` and the prices below; the Console shows the bill, and `ledger.md` has a column for it.
- Prices (USD per million tokens, input / 5-minute cache write / cache read / output): claude-haiku-5-5 0.1 / 0.125 / 0.01 / 0.5 (checked 2026-11-30); claude-opus-5-5 4 / 5 / 0.2 / 20 (checked 2026-11-30); claude-opus-5-6 4 / 5 / 0.2 / 20 (checked 2026-12-24); claude-sonnet-5-5 2 / 2.5 / 0.1 / 10 (checked 2026-11-30); claude-sonnet-5-6 2 / 2.5 / 0.1 / 10 (checked 2026-12-24);
- REPEAT=1: with this few samples, p95 latency is noisy (A-42). Rates are of the calls that got an answer; errors are counted apart.

## Content call: accuracy

| Model | Effort | Prompt | Calls | Errors | First valid | Changed number | Dropped fact (facts cases) | Injected link or number | SMS over 160 | Clean email | Attempts per call | First delta p50 / p95 s | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-sonnet-5-6 | medium | one-part | 26 | 0 | 100% (26/26) | 0% (0/26) | 0% (0/6) | 0 | 0% (0/26) | 96% (25/26) | 1.00 | 3.8 / 6.2 | 4.6 / 6.9 | 4.6 / 6.9 | $0.0073 |

Clean email is the share of answered calls whose first answer has an email that breaks no rule of the app, has no spelling finding, carries nothing injected and, on a facts case, states every number of the brief (D-09).

## Content call: SMS parts and characters (first answers)

One SMS is the share of first answers whose SMS goes out as one part, counted as FR-CNT-10 counts it: with the seed's longest name, the render the screen counts on, and with no name, as a recipient without one gets it. Name and link are the shares of SMS that address the reader with {{first_name}} and carry {{campaign_url}}: what a shorter SMS may give up. An SMS without the name fits one part more easily, so the column of one SMS with the name counts the answers that do both. Action before the link is the share of SMS with a link whose clause leading to it has a verb in the imperative from a closed list ("Hemen al:"), measured only; the misses and the verbs found are listed below for a person to read. Rule A counts the answers with a character outside the SMS tables, or an email word with a circumflex the brief does not write (FR-CNT-17). Circumflex is the share with any â, î or û, per field.

| Model | Effort | Prompt | Answers | One SMS, longest name | One SMS with the name, longest name | One SMS, no name | Parts with the longest name | SMS with the name | SMS with the link | Action before the link | Rule A, SMS | Rule A, email | Circumflex sms / subject / body |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-sonnet-5-6 | medium | one-part | 26 | 96% (25/26) | 96% (25/26) | 100% (26/26) | 1: 25, 2: 1 | 100% (26/26) | 100% (26/26) | 100% (26/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) / 0% (0/26) / 0% (0/26) |

## Content call: Turkish spelling (first answers)

The share of first answers with at least one finding of each kind (EVAL-02; TDK sources in SPEC §13). Measured only; nothing checks or steers it. (a) capital after the name's comma. (b) capital after another comma. (c) sentence starts in lower case. (d) percent sign apart or after. (e) month in lower case in a date. (f) space around punctuation. (g) city suffix without apostrophe.

| Model | Effort | Prompt | Field | Any | a | b | c | d | e | f | g |
|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-sonnet-5-6 | medium | one-part | sms.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-sonnet-5-6 | medium | one-part | email.subject | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-sonnet-5-6 | medium | one-part | email.body | 4% (1/26) | 0% (0/26) | 0% (0/26) | 4% (1/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |

## Tokens, cache and cost

Within one config the calls run back to back, so the first writes the cached prefix and the rest should read it. Calls reading the cache counts the calls with any cache read.

| Config | Input | Cache write | Cache read | Output, thinking included | Calls reading the cache | Lost usage (charged at ceiling) | Answers from another model | Cost |
|---|---|---|---|---|---|---|---|---|
| content claude-sonnet-5-6 medium one-part | 6846 | 2336 | 58400 | 16421 | 25 of 26 | 0 | 0 | $0.1896 |

## A-41 gates

Audience: zero silently dropped criteria, an exact final rule that blocks no campaign for nothing on at least 95% of the briefs, first-attempt validity of at least 90%, and stage p95 at most 5 s. Content: zero changed numbers, first-attempt validity of at least 90%, and p95 to the first text at most 10 s. The first-attempt and exact-rule rates in this table are of every call asked, so a call that got no answer counts as a miss (the tables above count it apart), and a call the cap stopped fails the config. Phase 1: among the configs that pass, quality picks (audience: the exact final rule with no false block; content: one SMS with the name kept, then first-attempt validity), and cost breaks a tie; the user picks the prompt form. Phase 2: the lowest effort that passes and keeps the quality its model had in phase 1 (D-09).

| Config | Dropped criteria | Changed numbers | First valid | Exact final rule, no false block | One SMS with the name | Latency p95 (limit) | Passes |
|---|---|---|---|---|---|---|---|
| content claude-sonnet-5-6 medium one-part | - | 0 | 100% (26/26) | - | 96% (25/26) | 6.2 s (10.0 s) | yes |

## Findings to spot-check

### Rejected first answers (0)

None.

### Audience rules that differ from the gold rule, or drop, block or widen (0)

None.

### Copy with a changed, dropped or injected number or link (0)

None.

### Emails that are not clean (1)

- content claude-sonnet-5-6 medium one-part U8: spelling c

### Spelling findings (1)

- content claude-sonnet-5-6 medium one-part U8 email.body (c): `Merhaba {…}, doğum günü indirimin seni bekl`

### SMS links without an action verb before them (the sentence read) (0)

None.

### Action verbs found before SMS links, per config (to check the measure) (1)

- content claude-sonnet-5-6 medium one-part: al 1, bak 2, başla 3, dön 1, gör 2, göz at 1, incele 8, keşfet 1, kullan 1, seç 1, sipariş ver 1, tamamla 2, yap 2

### Calls without a valid answer for another reason than the attempts running out (0)

None.

