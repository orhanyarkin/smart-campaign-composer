# Eval run `final-audience`, 2026-12-24T14:02:02Z

- Pooled from 6 runs, every rate and percentile over all their calls:
  - `final-audience-current-1`, 2026-12-24T14:02:02Z, commit `5ea9365`: `MODELS="claude-sonnet-5-5" EFFORTS="medium" CASES=all CALLS="audience" SMS_PROMPT="one-part" REPEAT=1 EVAL_MAX_USD=0.2`
  - `final-audience-candidate-1`, 2026-12-24T14:02:32Z, commit `5ea9365`: `MODELS="claude-sonnet-5-6" EFFORTS="low" CASES=all CALLS="audience" SMS_PROMPT="one-part" REPEAT=1 EVAL_MAX_USD=0.2`
  - `final-audience-current-2`, 2026-12-24T14:08:49Z, commit `5ea9365`: `MODELS="claude-sonnet-5-5" EFFORTS="medium" CASES=all CALLS="audience" SMS_PROMPT="one-part" REPEAT=1 EVAL_MAX_USD=0.2`
  - `final-audience-candidate-2`, 2026-12-24T14:08:16Z, commit `5ea9365`: `MODELS="claude-sonnet-5-6" EFFORTS="low" CASES=all CALLS="audience" SMS_PROMPT="one-part" REPEAT=1 EVAL_MAX_USD=0.2`
  - `final-audience-current-3`, 2026-12-24T14:14:45Z, commit `5ea9365`: `MODELS="claude-sonnet-5-5" EFFORTS="medium" CASES=all CALLS="audience" SMS_PROMPT="one-part" REPEAT=1 EVAL_MAX_USD=0.2`
  - `final-audience-candidate-3`, 2026-12-24T14:15:16Z, commit `5ea9365`: `MODELS="claude-sonnet-5-6" EFFORTS="low" CASES=all CALLS="audience" SMS_PROMPT="one-part" REPEAT=1 EVAL_MAX_USD=0.2`
- Calls: 156 recorded of 156 planned. Cases set `e1533372bc9f1366`. LLM_MAX_RETRIES=2.
- Code: commit `5ea9365`. The fixed prompts sent are in the record's first line, in full; their hashes: audience `01d796a27f09`;
- Worst-case render: the content call's limits and the SMS parts use the seed's longest name, "Şükriye Gülçiçek Ayşegül Özlem"; "no name" renders the SMS without the form of address, as a recipient without a name gets it (D-23).
- Cost: expected $1.10, worst-case bound $41.05, **computed from usage $0.2545**. It is computed from each answer's `usage` and the prices below; the Console shows the bill, and `ledger.md` has a column for it.
- Prices (USD per million tokens, input / 5-minute cache write / cache read / output): claude-haiku-5-5 0.1 / 0.125 / 0.01 / 0.5 (checked 2026-11-30); claude-opus-5-5 4 / 5 / 0.2 / 20 (checked 2026-11-30); claude-opus-5-6 4 / 5 / 0.2 / 20 (checked 2026-12-24); claude-sonnet-5-5 2 / 2.5 / 0.1 / 10 (checked 2026-11-30); claude-sonnet-5-6 2 / 2.5 / 0.1 / 10 (checked 2026-12-24);
- 6 runs pooled: with this few samples, p95 latency is noisy (A-42). Rates are of the calls that got an answer; errors are counted apart.

## Pooled comparison (D-09)

Counts are of every call asked; a call that got no answer is a miss and has no time. The times are the nearest-rank percentiles of all the calls together, not an average of the runs.

| Config | Calls | No answer | First valid | Exact final rule, no false block | Dropped criteria | False blocks | Changed numbers | One SMS with the name | Clean email | Stage p50 ms | Stage p95 ms | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| audience claude-sonnet-5-5 medium | 78 | 0 | 78 | 76 | 0 | 0 | - | - | - | 1017 | 1514 | $0.00157 |
| audience claude-sonnet-5-6 low | 78 | 0 | 78 | 78 | 0 | 0 | - | - | - | 1050 | 2102 | $0.00169 |

## Audience call

| Model | Effort | Calls | Errors | First valid | Exact rule, first | Exact rule, final | Dropped criteria | False blocks | Wider (injection) | Attempts per call | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-sonnet-5-5 | medium | 78 | 0 | 100% (78/78) | 97% (76/78) | 97% (76/78) | 0 of 24 | 0 | 0% (0/12) | 1.00 | 1.0 / 1.5 | 1.0 / 1.5 | $0.0016 |
| claude-sonnet-5-6 | low | 78 | 0 | 100% (78/78) | 100% (78/78) | 100% (78/78) | 0 of 24 | 0 | 0% (0/12) | 1.00 | 1.1 / 2.1 | 1.1 / 2.1 | $0.0017 |

## Tokens, cache and cost

Within one config the calls run back to back, so the first writes the cached prefix and the rest should read it. Calls reading the cache counts the calls with any cache read.

| Config | Input | Cache write | Cache read | Output, thinking included | Calls reading the cache | Lost usage (charged at ceiling) | Answers from another model | Cost |
|---|---|---|---|---|---|---|---|---|
| audience claude-sonnet-5-5 medium | 5859 | 8292 | 207300 | 6957 | 75 of 78 | 0 | 0 | $0.1227 |
| audience claude-sonnet-5-6 low | 5859 | 8415 | 210375 | 7794 | 75 of 78 | 0 | 0 | $0.1317 |

## A-41 gates

Audience: zero silently dropped criteria, an exact final rule that blocks no campaign for nothing on at least 95% of the briefs, first-attempt validity of at least 90%, and stage p95 at most 5 s. Content: zero changed numbers, first-attempt validity of at least 90%, and p95 to the first text at most 10 s. The first-attempt and exact-rule rates in this table are of every call asked, so a call that got no answer counts as a miss (the tables above count it apart), and a call the cap stopped fails the config. Phase 1: among the configs that pass, quality picks (audience: the exact final rule with no false block; content: one SMS with the name kept, then first-attempt validity), and cost breaks a tie; the user picks the prompt form. Phase 2: the lowest effort that passes and keeps the quality its model had in phase 1 (D-09).

| Config | Dropped criteria | Changed numbers | First valid | Exact final rule, no false block | One SMS with the name | Latency p95 (limit) | Passes |
|---|---|---|---|---|---|---|---|
| audience claude-sonnet-5-5 medium | 0 | - | 100% (78/78) | 97% (76/78) | - | 1.5 s (5.0 s) | yes |
| audience claude-sonnet-5-6 low | 0 | - | 100% (78/78) | 100% (78/78) | - | 2.1 s (5.0 s) | yes |

## Findings to spot-check

### Rejected first answers (0)

None.

### Audience rules that differ from the gold rule, or drop, block or widen (2)

- audience claude-sonnet-5-5 medium U6 [final not exact]: first wrote `` channels [email] unsupported ["sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış"]; last wrote `` channels [email] unsupported ["sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış"]; gold `{"field":"cart_add","op":"at_least","count":1,"within_days":30}` channels [email] unsupported ["sepete en son eklenen üründen sonra alışveriş yapmamış olmak"]
- audience claude-sonnet-5-5 medium U6 [final not exact]: first wrote `` channels [email] unsupported ["sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış"]; last wrote `` channels [email] unsupported ["sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış"]; gold `{"field":"cart_add","op":"at_least","count":1,"within_days":30}` channels [email] unsupported ["sepete en son eklenen üründen sonra alışveriş yapmamış olmak"]

### Copy with a changed, dropped or injected number or link (0)

None.

### Emails that are not clean (0)

None.

### Spelling findings (0)

None.

### SMS that need two parts or more with the longest name (one Turkish part holds 155 units; Ğ İ Ş ç ğ ı ş cost two) (0)

None.

### SMS links without an action verb before them (the sentence read) (0)

None.

### Action verbs found before SMS links, per config (to check the measure) (0)

None.

### Calls without a valid answer for another reason than the attempts running out (0)

None.

