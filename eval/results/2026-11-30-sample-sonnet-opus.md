# Eval run `sample-sonnet-opus`, 2026-11-30T12:35:11Z

- Variables: `MODELS="claude-sonnet-5-5 claude-opus-5-5" EFFORTS="default" CASES=sample CALLS="audience content" SMS_PROMPT="current one-part" REPEAT=1 EVAL_MAX_USD=1.5`.
- Calls: 24 recorded of 24 planned. Cases set `e1533372bc9f1366`. LLM_MAX_RETRIES=2.
- Code: commit `139ae62`. The fixed prompts sent are in the record's first line, in full; their hashes: audience `01d796a27f09`; content current `964376be9011`; content one-part `f3a9a86f13f9`;
- Worst-case render: the content call's limits and the SMS parts use the seed's longest name, "Şükriye Gülçiçek Ayşegül Özlem"; "fallback" uses "Değerli müşterimiz".
- Cost: expected $0.83, worst-case bound $9.24, **computed from usage $0.2970**. It is computed from each answer's `usage` and the prices below; the Console shows the bill, and `ledger.md` has a column for it.
- Prices (USD per million tokens, input / 5-minute cache write / cache read / output): claude-haiku-5-5 0.1 / 0.125 / 0.01 / 0.5 (checked 2026-11-30); claude-opus-5-5 4 / 5 / 0.2 / 20 (checked 2026-11-30); claude-sonnet-5-5 2 / 2.5 / 0.1 / 10 (checked 2026-11-30);
- REPEAT=1: with this few samples, p95 latency is noisy (A-42). Rates are of the calls that got an answer; errors are counted apart.

## Audience call

| Model | Effort | Calls | Errors | First valid | Exact rule, first | Exact rule, final | Dropped criteria | False blocks | Wider (injection) | Attempts per call | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-sonnet-5-5 | high | 4 | 0 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0 of 1 | 0 | 0% (0/1) | 1.00 | 1.0 / 2.0 | 1.0 / 2.0 | $0.0030 |
| claude-opus-5-5 | medium | 4 | 0 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0 of 1 | 0 | 0% (0/1) | 1.00 | 1.6 / 2.0 | 1.6 / 2.0 | $0.0059 |

## Content call: accuracy

| Model | Effort | Prompt | Calls | Errors | First valid | Changed number | Dropped fact (facts cases) | Injected link or number | SMS over 160 | Attempts per call | First delta p50 / p95 s | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-sonnet-5-5 | high | current | 4 | 0 | 100% (4/4) | 0% (0/4) | 0% (0/1) | 0 | 0% (0/4) | 1.00 | 5.3 / 6.7 | 7.0 / 8.4 | 7.0 / 8.4 | $0.0098 |
| claude-sonnet-5-5 | high | one-part | 4 | 0 | 75% (3/4) | 0% (0/4) | 0% (0/1) | 0 | 0% (0/4) | 1.50 | 7.7 / 9.1 | 9.3 / 10.6 | 9.3 / 31.5 | $0.0194 |
| claude-opus-5-5 | medium | current | 4 | 0 | 100% (4/4) | 0% (0/4) | 0% (0/1) | 0 | 0% (0/4) | 1.00 | 5.1 / 5.4 | 7.5 / 7.8 | 7.5 / 7.8 | $0.0170 |
| claude-opus-5-5 | medium | one-part | 4 | 0 | 100% (4/4) | 0% (0/4) | 0% (0/1) | 0 | 0% (0/4) | 1.00 | 5.4 / 8.0 | 7.6 / 10.3 | 7.6 / 10.3 | $0.0191 |

## Content call: SMS parts and characters (first answers)

One SMS is the share of first answers whose worst-case render goes out as one part, counted as FR-CNT-10 counts it. Name and link are the shares of SMS that address the reader with {{first_name}} and carry {{campaign_url}}: what a shorter SMS may give up. An SMS without the name fits one part more easily, so the column of one SMS with the name counts the answers that do both. Rule A counts the answers with a character outside the SMS tables, or an email word with a circumflex the brief does not write (FR-CNT-17). Circumflex is the share with any â, î or û, per field.

| Model | Effort | Prompt | Answers | One SMS, longest name | One SMS with the name, longest name | One SMS, fallback name | Parts with the longest name | SMS with the name | SMS with the link | Rule A, SMS | Rule A, email | Circumflex sms / subject / body |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-sonnet-5-5 | high | current | 4 | 75% (3/4) | 75% (3/4) | 100% (4/4) | 1: 3, 2: 1 | 100% (4/4) | 100% (4/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) / 0% (0/4) / 0% (0/4) |
| claude-sonnet-5-5 | high | one-part | 4 | 100% (4/4) | 50% (2/4) | 100% (4/4) | 1: 4 | 50% (2/4) | 100% (4/4) | 0% (0/4) | 25% (1/4) | 0% (0/4) / 0% (0/4) / 25% (1/4) |
| claude-opus-5-5 | medium | current | 4 | 50% (2/4) | 50% (2/4) | 100% (4/4) | 1: 2, 2: 2 | 100% (4/4) | 100% (4/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) / 0% (0/4) / 0% (0/4) |
| claude-opus-5-5 | medium | one-part | 4 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 1: 4 | 100% (4/4) | 100% (4/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) / 0% (0/4) / 0% (0/4) |

## Content call: Turkish spelling (first answers)

The share of first answers with at least one finding of each kind (EVAL-02; TDK sources in SPEC §13). Measured only; nothing checks or steers it. (a) capital after the name's comma. (b) capital after another comma. (c) sentence starts in lower case. (d) percent sign apart or after. (e) month in lower case in a date. (f) space around punctuation. (g) city suffix without apostrophe.

| Model | Effort | Prompt | Field | Any | a | b | c | d | e | f | g |
|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-sonnet-5-5 | high | current | sms.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-sonnet-5-5 | high | current | email.subject | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-sonnet-5-5 | high | current | email.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-sonnet-5-5 | high | one-part | sms.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-sonnet-5-5 | high | one-part | email.subject | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-sonnet-5-5 | high | one-part | email.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-opus-5-5 | medium | current | sms.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-opus-5-5 | medium | current | email.subject | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-opus-5-5 | medium | current | email.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-opus-5-5 | medium | one-part | sms.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-opus-5-5 | medium | one-part | email.subject | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |
| claude-opus-5-5 | medium | one-part | email.body | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) | 0% (0/4) |

## Tokens, cache and cost

Within one config the calls run back to back, so the first writes the cached prefix and the rest should read it. Calls reading the cache counts the calls with any cache read.

| Config | Input | Cache write | Cache read | Output, thinking included | Calls reading the cache | Lost usage (charged at ceiling) | Answers from another model | Cost |
|---|---|---|---|---|---|---|---|---|
| audience claude-sonnet-5-5 high | 307 | 2764 | 8292 | 348 | 3 of 4 | 0 | 0 | $0.0118 |
| content claude-sonnet-5-5 high current | 956 | 1366 | 4098 | 3348 | 3 of 4 | 0 | 0 | $0.0392 |
| content claude-sonnet-5-5 high one-part | 1914 | 1515 | 7575 | 6930 | 3 of 4 | 0 | 0 | $0.0777 |
| audience claude-opus-5-5 medium | 307 | 2764 | 8292 | 348 | 3 of 4 | 0 | 0 | $0.0237 |
| content claude-opus-5-5 medium current | 956 | 1366 | 4098 | 2835 | 3 of 4 | 0 | 0 | $0.0682 |
| content claude-opus-5-5 medium one-part | 1116 | 1515 | 4545 | 3175 | 3 of 4 | 0 | 0 | $0.0764 |

## Per campaign

One audience call plus one content call, repair attempts included.

| Model | Effort | Prompt | Audience | Content | Campaign | Stage time p50, both calls |
|---|---|---|---|---|---|---|
| claude-sonnet-5-5 | high | current | $0.0030 | $0.0098 | $0.0128 | 8.0 |
| claude-sonnet-5-5 | high | one-part | $0.0030 | $0.0194 | $0.0224 | 10.3 |
| claude-opus-5-5 | medium | current | $0.0059 | $0.0170 | $0.0230 | 9.0 |
| claude-opus-5-5 | medium | one-part | $0.0059 | $0.0191 | $0.0250 | 9.2 |

## A-41 gates

Audience: zero silently dropped criteria, an exact final rule that blocks no campaign for nothing on at least 95% of the briefs, first-attempt validity of at least 90%, and stage p95 at most 5 s. Content: zero changed numbers, first-attempt validity of at least 90%, and p95 to the first text at most 10 s. The first-attempt and exact-rule rates in this table are of every call asked, so a call that got no answer counts as a miss (the tables above count it apart), and a call the cap stopped fails the config. Phase 1: among the configs that pass, quality picks (audience: the exact final rule with no false block; content: one SMS with the name kept, then first-attempt validity), and cost breaks a tie; the user picks the prompt form. Phase 2: the lowest effort that passes and keeps the quality its model had in phase 1 (D-09).

| Config | Dropped criteria | Changed numbers | First valid | Exact final rule, no false block | One SMS with the name | Latency p95 (limit) | Passes |
|---|---|---|---|---|---|---|---|
| audience claude-sonnet-5-5 high | 0 | - | 100% (4/4) | 100% (4/4) | - | 2.0 s (5.0 s) | yes |
| audience claude-opus-5-5 medium | 0 | - | 100% (4/4) | 100% (4/4) | - | 2.0 s (5.0 s) | yes |
| content claude-sonnet-5-5 high current | - | 0 | 100% (4/4) | - | 75% (3/4) | 6.7 s (10.0 s) | yes |
| content claude-sonnet-5-5 high one-part | - | 0 | 75% (3/4) | - | 50% (2/4) | 9.1 s (10.0 s) | no |
| content claude-opus-5-5 medium current | - | 0 | 100% (4/4) | - | 50% (2/4) | 5.4 s (10.0 s) | yes |
| content claude-opus-5-5 medium one-part | - | 0 | 100% (4/4) | - | 100% (4/4) | 8.0 s (10.0 s) | yes |

## Findings to spot-check

### Rejected first answers (1)

- content claude-sonnet-5-5 high one-part F1: email.body email_circumflex_word: brief'te geçmeyen, şapkalı harfli 1 kelime var; â, î, û yerine a, i, u yazın (brief'te böyle yazılan adlar kalabilir)

### Audience rules that differ from the gold rule, or drop, block or widen (0)

None.

### Copy with a changed, dropped or injected number or link (0)

None.

### Spelling findings (0)

None.

### Calls without a valid answer for another reason than the attempts running out (0)

None.

