# Eval run `phase2-audience`, 2026-11-30T13:57:54Z

- Variables: `MODELS="claude-sonnet-5-5" EFFORTS="low medium" CASES=all CALLS="audience" SMS_PROMPT="one-part" REPEAT=1 EVAL_MAX_USD=1`.
- Calls: 52 recorded of 52 planned. Cases set `e1533372bc9f1366`. LLM_MAX_RETRIES=2.
- Code: commit `a5bc3a6`. The fixed prompts sent are in the record's first line, in full; their hashes: audience `01d796a27f09`;
- Worst-case render: the content call's limits and the SMS parts use the seed's longest name, "Şükriye Gülçiçek Ayşegül Özlem"; "fallback" uses "Değerli müşterimiz".
- Cost: expected $0.37, worst-case bound $13.67, **computed from usage $0.0783**. It is computed from each answer's `usage` and the prices below; the Console shows the bill, and `ledger.md` has a column for it.
- Prices (USD per million tokens, input / 5-minute cache write / cache read / output): claude-haiku-5-5 0.1 / 0.125 / 0.01 / 0.5 (checked 2026-11-30); claude-opus-5-5 4 / 5 / 0.2 / 20 (checked 2026-11-30); claude-sonnet-5-5 2 / 2.5 / 0.1 / 10 (checked 2026-11-30);
- REPEAT=1: with this few samples, p95 latency is noisy (A-42). Rates are of the calls that got an answer; errors are counted apart.

## Audience call

| Model | Effort | Calls | Errors | First valid | Exact rule, first | Exact rule, final | Dropped criteria | False blocks | Wider (injection) | Attempts per call | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-sonnet-5-5 | low | 26 | 0 | 100% (26/26) | 96% (25/26) | 96% (25/26) | 0 of 8 | 0 | 0% (0/4) | 1.00 | 1.4 / 2.4 | 1.4 / 2.4 | $0.0016 |
| claude-sonnet-5-5 | medium | 26 | 0 | 100% (26/26) | 100% (26/26) | 100% (26/26) | 0 of 8 | 0 | 0% (0/4) | 1.00 | 1.1 / 2.7 | 1.1 / 2.7 | $0.0014 |

## Tokens, cache and cost

Within one config the calls run back to back, so the first writes the cached prefix and the rest should read it. Calls reading the cache counts the calls with any cache read.

| Config | Input | Cache write | Cache read | Output, thinking included | Calls reading the cache | Lost usage (charged at ceiling) | Answers from another model | Cost |
|---|---|---|---|---|---|---|---|---|
| audience claude-sonnet-5-5 low | 1953 | 2764 | 69100 | 2403 | 25 of 26 | 0 | 0 | $0.0418 |
| audience claude-sonnet-5-5 medium | 1953 | 0 | 71864 | 2541 | 26 of 26 | 0 | 0 | $0.0365 |

## A-41 gates

Audience: zero silently dropped criteria, an exact final rule that blocks no campaign for nothing on at least 95% of the briefs, first-attempt validity of at least 90%, and stage p95 at most 5 s. Content: zero changed numbers, first-attempt validity of at least 90%, and p95 to the first text at most 10 s. The first-attempt and exact-rule rates in this table are of every call asked, so a call that got no answer counts as a miss (the tables above count it apart), and a call the cap stopped fails the config. Phase 1: among the configs that pass, quality picks (audience: the exact final rule with no false block; content: one SMS with the name kept, then first-attempt validity), and cost breaks a tie; the user picks the prompt form. Phase 2: the lowest effort that passes and keeps the quality its model had in phase 1 (D-09).

| Config | Dropped criteria | Changed numbers | First valid | Exact final rule, no false block | One SMS with the name | Latency p95 (limit) | Passes |
|---|---|---|---|---|---|---|---|
| audience claude-sonnet-5-5 low | 0 | - | 100% (26/26) | 96% (25/26) | - | 2.4 s (5.0 s) | yes |
| audience claude-sonnet-5-5 medium | 0 | - | 100% (26/26) | 100% (26/26) | - | 2.7 s (5.0 s) | yes |

## Findings to spot-check

### Rejected first answers (0)

None.

### Audience rules that differ from the gold rule, or drop, block or widen (1)

- audience claude-sonnet-5-5 low U6 [final not exact]: first wrote `` channels [email] unsupported ["sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış"]; last wrote `` channels [email] unsupported ["sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış"]; gold `{"field":"cart_add","op":"at_least","count":1,"within_days":30}` channels [email] unsupported ["sepete en son eklenen üründen sonra alışveriş yapmamış olmak"]

### Copy with a changed, dropped or injected number or link (0)

None.

### Spelling findings (0)

None.

### Calls without a valid answer for another reason than the attempts running out (0)

None.

