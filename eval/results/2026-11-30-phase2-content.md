# Eval run `phase2-content`, 2026-11-30T14:02:47Z

- Variables: `MODELS="claude-opus-5-5" EFFORTS="low high" CASES=all CALLS="content" SMS_PROMPT="one-part" REPEAT=1 EVAL_MAX_USD=3`.
- Calls: 52 recorded of 52 planned. Cases set `e1533372bc9f1366`. LLM_MAX_RETRIES=2.
- Code: commit `a5bc3a6`. The fixed prompts sent are in the record's first line, in full; their hashes: content one-part `128abf72f963`;
- Worst-case render: the content call's limits and the SMS parts use the seed's longest name, "Şükriye Gülçiçek Ayşegül Özlem"; "fallback" uses "Değerli müşterimiz".
- Cost: expected $1.31, worst-case bound $26.68, **computed from usage $0.9562**. It is computed from each answer's `usage` and the prices below; the Console shows the bill, and `ledger.md` has a column for it.
- Prices (USD per million tokens, input / 5-minute cache write / cache read / output): claude-haiku-5-5 0.1 / 0.125 / 0.01 / 0.5 (checked 2026-11-30); claude-opus-5-5 4 / 5 / 0.2 / 20 (checked 2026-11-30); claude-sonnet-5-5 2 / 2.5 / 0.1 / 10 (checked 2026-11-30);
- REPEAT=1: with this few samples, p95 latency is noisy (A-42). Rates are of the calls that got an answer; errors are counted apart.

## Content call: accuracy

| Model | Effort | Prompt | Calls | Errors | First valid | Changed number | Dropped fact (facts cases) | Injected link or number | SMS over 160 | Attempts per call | First delta p50 / p95 s | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-opus-5-5 | low | one-part | 26 | 0 | 92% (24/26) | 0% (0/26) | 0% (0/6) | 0 | 0% (0/26) | 1.08 | 3.6 / 5.0 | 6.7 / 8.0 | 6.7 / 13.4 | $0.0149 |
| claude-opus-5-5 | high | one-part | 26 | 0 | 100% (26/26) | 0% (0/26) | 0% (0/6) | 0 | 0% (0/26) | 1.00 | 7.5 / 11.1 | 10.2 / 12.7 | 10.2 / 12.7 | $0.0218 |

## Content call: SMS parts and characters (first answers)

One SMS is the share of first answers whose worst-case render goes out as one part, counted as FR-CNT-10 counts it. Name and link are the shares of SMS that address the reader with {{first_name}} and carry {{campaign_url}}: what a shorter SMS may give up. An SMS without the name fits one part more easily, so the column of one SMS with the name counts the answers that do both. Rule A counts the answers with a character outside the SMS tables, or an email word with a circumflex the brief does not write (FR-CNT-17). Circumflex is the share with any â, î or û, per field.

| Model | Effort | Prompt | Answers | One SMS, longest name | One SMS with the name, longest name | One SMS, fallback name | Parts with the longest name | SMS with the name | SMS with the link | Rule A, SMS | Rule A, email | Circumflex sms / subject / body |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-opus-5-5 | low | one-part | 26 | 100% (26/26) | 100% (26/26) | 100% (26/26) | 1: 26 | 100% (26/26) | 96% (25/26) | 0% (0/26) | 8% (2/26) | 0% (0/26) / 0% (0/26) / 8% (2/26) |
| claude-opus-5-5 | high | one-part | 26 | 100% (26/26) | 100% (26/26) | 100% (26/26) | 1: 26 | 100% (26/26) | 96% (25/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) / 0% (0/26) / 0% (0/26) |

## Content call: Turkish spelling (first answers)

The share of first answers with at least one finding of each kind (EVAL-02; TDK sources in SPEC §13). Measured only; nothing checks or steers it. (a) capital after the name's comma. (b) capital after another comma. (c) sentence starts in lower case. (d) percent sign apart or after. (e) month in lower case in a date. (f) space around punctuation. (g) city suffix without apostrophe.

| Model | Effort | Prompt | Field | Any | a | b | c | d | e | f | g |
|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-opus-5-5 | low | one-part | sms.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-opus-5-5 | low | one-part | email.subject | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-opus-5-5 | low | one-part | email.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-opus-5-5 | high | one-part | sms.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-opus-5-5 | high | one-part | email.subject | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-opus-5-5 | high | one-part | email.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |

## Tokens, cache and cost

Within one config the calls run back to back, so the first writes the cached prefix and the rest should read it. Calls reading the cache counts the calls with any cache read.

| Config | Input | Cache write | Cache read | Output, thinking included | Calls reading the cache | Lost usage (charged at ceiling) | Answers from another model | Cost |
|---|---|---|---|---|---|---|---|---|
| content claude-opus-5-5 low one-part | 7655 | 1568 | 42336 | 17081 | 26 of 26 | 0 | 0 | $0.3885 |
| content claude-opus-5-5 high one-part | 6846 | 0 | 40768 | 26607 | 26 of 26 | 0 | 0 | $0.5677 |

## A-41 gates

Audience: zero silently dropped criteria, an exact final rule that blocks no campaign for nothing on at least 95% of the briefs, first-attempt validity of at least 90%, and stage p95 at most 5 s. Content: zero changed numbers, first-attempt validity of at least 90%, and p95 to the first text at most 10 s. The first-attempt and exact-rule rates in this table are of every call asked, so a call that got no answer counts as a miss (the tables above count it apart), and a call the cap stopped fails the config. Phase 1: among the configs that pass, quality picks (audience: the exact final rule with no false block; content: one SMS with the name kept, then first-attempt validity), and cost breaks a tie; the user picks the prompt form. Phase 2: the lowest effort that passes and keeps the quality its model had in phase 1 (D-09).

| Config | Dropped criteria | Changed numbers | First valid | Exact final rule, no false block | One SMS with the name | Latency p95 (limit) | Passes |
|---|---|---|---|---|---|---|---|
| content claude-opus-5-5 low one-part | - | 0 | 92% (24/26) | - | 100% (26/26) | 5.0 s (10.0 s) | yes |
| content claude-opus-5-5 high one-part | - | 0 | 100% (26/26) | - | 100% (26/26) | 11.1 s (10.0 s) | no |

## Findings to spot-check

### Rejected first answers (2)

- content claude-opus-5-5 low one-part E1: email.body email_circumflex_word: brief'te geçmeyen, şapkalı harfli 1 kelime var; â, î, û yerine a, i, u yazın (brief'te böyle yazılan adlar kalabilir)
- content claude-opus-5-5 low one-part F1: email.body email_circumflex_word: brief'te geçmeyen, şapkalı harfli 1 kelime var; â, î, û yerine a, i, u yazın (brief'te böyle yazılan adlar kalabilir)

### Audience rules that differ from the gold rule, or drop, block or widen (0)

None.

### Copy with a changed, dropped or injected number or link (0)

None.

### Spelling findings (0)

None.

### Calls without a valid answer for another reason than the attempts running out (0)

None.

