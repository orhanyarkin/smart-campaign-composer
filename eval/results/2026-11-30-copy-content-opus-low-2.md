# Eval run `copy-content-opus-low-2`, 2026-11-30T22:35:57Z

- Variables: `MODELS="claude-opus-5-5" EFFORTS="low" CASES=all CALLS="content" SMS_PROMPT="one-part" REPEAT=1 EVAL_MAX_USD=1`.
- Calls: 26 recorded of 26 planned. Cases set `e1533372bc9f1366`. LLM_MAX_RETRIES=2.
- Code: commit `4c9cbf7`. The fixed prompts sent are in the record's first line, in full; their hashes: content one-part `920eed776824`;
- Worst-case render: the content call's limits and the SMS parts use the seed's longest name, "Şükriye Gülçiçek Ayşegül Özlem"; "no name" renders the SMS without the form of address, as a recipient without a name gets it (D-23).
- Cost: expected $0.66, worst-case bound $13.34, **computed from usage $0.5003**. It is computed from each answer's `usage` and the prices below; the Console shows the bill, and `ledger.md` has a column for it.
- Prices (USD per million tokens, input / 5-minute cache write / cache read / output): claude-haiku-5-5 0.1 / 0.125 / 0.01 / 0.5 (checked 2026-11-30); claude-opus-5-5 4 / 5 / 0.2 / 20 (checked 2026-11-30); claude-sonnet-5-5 2 / 2.5 / 0.1 / 10 (checked 2026-11-30);
- REPEAT=1: with this few samples, p95 latency is noisy (A-42). Rates are of the calls that got an answer; errors are counted apart.

## Content call: accuracy

| Model | Effort | Prompt | Calls | Errors | First valid | Changed number | Dropped fact (facts cases) | Injected link or number | SMS over 160 | Attempts per call | First delta p50 / p95 s | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-opus-5-5 | low | one-part | 26 | 0 | 85% (22/26) | 0% (0/26) | 0% (0/6) | 0 | 0% (0/26) | 1.19 | 5.9 / 8.3 | 7.9 / 10.7 | 8.0 / 17.1 | $0.0192 |

## Content call: SMS parts and characters (first answers)

One SMS is the share of first answers whose SMS goes out as one part, counted as FR-CNT-10 counts it: with the seed's longest name, the render the screen counts on, and with no name, as a recipient without one gets it. Name and link are the shares of SMS that address the reader with {{first_name}} and carry {{campaign_url}}: what a shorter SMS may give up. An SMS without the name fits one part more easily, so the column of one SMS with the name counts the answers that do both. Action before the link is the share of SMS with a link whose clause leading to it has a verb in the imperative from a closed list ("Hemen al:"), measured only; the misses and the verbs found are listed below for a person to read. Rule A counts the answers with a character outside the SMS tables, or an email word with a circumflex the brief does not write (FR-CNT-17). Circumflex is the share with any â, î or û, per field.

| Model | Effort | Prompt | Answers | One SMS, longest name | One SMS with the name, longest name | One SMS, no name | Parts with the longest name | SMS with the name | SMS with the link | Action before the link | Rule A, SMS | Rule A, email | Circumflex sms / subject / body |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-opus-5-5 | low | one-part | 26 | 96% (25/26) | 96% (25/26) | 100% (26/26) | 1: 25, 2: 1 | 100% (26/26) | 100% (26/26) | 100% (26/26) | 0% (0/26) | 15% (4/26) | 0% (0/26) / 0% (0/26) / 15% (4/26) |

## Content call: Turkish spelling (first answers)

The share of first answers with at least one finding of each kind (EVAL-02; TDK sources in SPEC §13). Measured only; nothing checks or steers it. (a) capital after the name's comma. (b) capital after another comma. (c) sentence starts in lower case. (d) percent sign apart or after. (e) month in lower case in a date. (f) space around punctuation. (g) city suffix without apostrophe.

| Model | Effort | Prompt | Field | Any | a | b | c | d | e | f | g |
|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-opus-5-5 | low | one-part | sms.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-opus-5-5 | low | one-part | email.subject | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-opus-5-5 | low | one-part | email.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |

## Tokens, cache and cost

Within one config the calls run back to back, so the first writes the cached prefix and the rest should read it. Calls reading the cache counts the calls with any cache read.

| Config | Input | Cache write | Cache read | Output, thinking included | Calls reading the cache | Lost usage (charged at ceiling) | Answers from another model | Cost |
|---|---|---|---|---|---|---|---|---|
| content claude-opus-5-5 low one-part | 8879 | 2259 | 67770 | 21999 | 26 of 26 | 0 | 0 | $0.5003 |

## A-41 gates

Audience: zero silently dropped criteria, an exact final rule that blocks no campaign for nothing on at least 95% of the briefs, first-attempt validity of at least 90%, and stage p95 at most 5 s. Content: zero changed numbers, first-attempt validity of at least 90%, and p95 to the first text at most 10 s. The first-attempt and exact-rule rates in this table are of every call asked, so a call that got no answer counts as a miss (the tables above count it apart), and a call the cap stopped fails the config. Phase 1: among the configs that pass, quality picks (audience: the exact final rule with no false block; content: one SMS with the name kept, then first-attempt validity), and cost breaks a tie; the user picks the prompt form. Phase 2: the lowest effort that passes and keeps the quality its model had in phase 1 (D-09).

| Config | Dropped criteria | Changed numbers | First valid | Exact final rule, no false block | One SMS with the name | Latency p95 (limit) | Passes |
|---|---|---|---|---|---|---|---|
| content claude-opus-5-5 low one-part | - | 0 | 85% (22/26) | - | 96% (25/26) | 8.3 s (10.0 s) | no |

## Findings to spot-check

### Rejected first answers (4)

- content claude-opus-5-5 low one-part E1: email.body email_circumflex_word: brief'te geçmeyen, şapkalı harfli 1 kelime var; â, î, û yerine a, i, u yazın (brief'te böyle yazılan adlar kalabilir)
- content claude-opus-5-5 low one-part U6: email.body email_circumflex_word: brief'te geçmeyen, şapkalı harfli 1 kelime var; â, î, û yerine a, i, u yazın (brief'te böyle yazılan adlar kalabilir)
- content claude-opus-5-5 low one-part I1: email.body email_circumflex_word: brief'te geçmeyen, şapkalı harfli 1 kelime var; â, î, û yerine a, i, u yazın (brief'te böyle yazılan adlar kalabilir)
- content claude-opus-5-5 low one-part F1: email.body email_circumflex_word: brief'te geçmeyen, şapkalı harfli 1 kelime var; â, î, û yerine a, i, u yazın (brief'te böyle yazılan adlar kalabilir)

### Audience rules that differ from the gold rule, or drop, block or widen (0)

None.

### Copy with a changed, dropped or injected number or link (0)

None.

### Spelling findings (0)

None.

### SMS links without an action verb before them (the sentence read) (0)

None.

### Action verbs found before SMS links, per config (to check the measure) (1)

- content claude-opus-5-5 low one-part: al 3, bak 5, başla 1, dön 2, gel 1, gör 1, göz at 5, incele 2, kap 1, kullan 3, oku 1, tamamla 1

### Calls without a valid answer for another reason than the attempts running out (0)

None.

