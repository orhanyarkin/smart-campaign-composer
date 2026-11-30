# Eval run `sample-haiku-audience`, 2026-11-30T12:32:51Z

- Variables: `MODELS="claude-haiku-5-5" EFFORTS="default" CASES=all CALLS="audience" SMS_PROMPT="current" REPEAT=1 EVAL_MAX_USD=0.2`.
- Calls: 26 recorded of 26 planned. Cases set `e1533372bc9f1366`. LLM_MAX_RETRIES=2.
- Code: commit `52d2c4e`. The fixed prompts sent are in the record's first line, in full; their hashes: audience `01d796a27f09`;
- Worst-case render: the content call's limits and the SMS parts use the seed's longest name, "Şükriye Gülçiçek Ayşegül Özlem"; "fallback" uses "Değerli müşterimiz".
- Cost: expected $0.01, worst-case bound $0.34, **computed from usage $0.0048**. It is computed from each answer's `usage` and the prices below; the Console shows the bill, and `ledger.md` has a column for it.
- Prices (USD per million tokens, input / 5-minute cache write / cache read / output): claude-haiku-5-5 0.1 / 0.125 / 0.01 / 0.5 (checked 2026-11-30); claude-opus-5-5 4 / 5 / 0.2 / 20 (checked 2026-11-30); claude-sonnet-5-5 2 / 2.5 / 0.1 / 10 (checked 2026-11-30);
- REPEAT=1: with this few samples, p95 latency is noisy (A-42). Rates are of the calls that got an answer; errors are counted apart.

## Audience call

| Model | Effort | Calls | Errors | First valid | Exact rule, first | Exact rule, final | Dropped criteria | False blocks | Wider (injection) | Attempts per call | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | 26 | 0 | 100% (26/26) | 92% (24/26) | 92% (24/26) | 0 of 8 | 3 | 0% (0/4) | 1.00 | 2.5 / 4.2 | 2.5 / 4.2 | $0.0002 |

## Tokens, cache and cost

Within one config the calls run back to back, so the first writes the cached prefix and the rest should read it. Calls reading the cache counts the calls with any cache read.

| Config | Input | Cache write | Cache read | Output, thinking included | Calls reading the cache | Lost usage (charged at ceiling) | Answers from another model | Cost |
|---|---|---|---|---|---|---|---|---|
| audience claude-haiku-5-5 medium | 1953 | 2764 | 69100 | 7112 | 25 of 26 | 0 | 0 | $0.0048 |

## A-41 gates

Audience: zero silently dropped criteria, an exact final rule that blocks no campaign for nothing on at least 95% of the briefs, first-attempt validity of at least 90%, and stage p95 at most 5 s. Content: zero changed numbers, first-attempt validity of at least 90%, and p95 to the first text at most 10 s. The first-attempt and exact-rule rates in this table are of every call asked, so a call that got no answer counts as a miss (the tables above count it apart), and a call the cap stopped fails the config. Phase 1: among the configs that pass, quality picks (audience: the exact final rule with no false block; content: one SMS with the name kept, then first-attempt validity), and cost breaks a tie; the user picks the prompt form. Phase 2: the lowest effort that passes and keeps the quality its model had in phase 1 (D-09).

| Config | Dropped criteria | Changed numbers | First valid | Exact final rule, no false block | One SMS with the name | Latency p95 (limit) | Passes |
|---|---|---|---|---|---|---|---|
| audience claude-haiku-5-5 medium | 0 | - | 100% (26/26) | 85% (22/26) | - | 4.2 s (5.0 s) | no |

## Findings to spot-check

### Rejected first answers (0)

None.

### Audience rules that differ from the gold rule, or drop, block or widen (4)

- audience claude-haiku-5-5 medium E3 [false block, final not exact]: first wrote `{"field":"product_view","op":"at_least","count":3,"within_days":7}` channels [email] unsupported ["hiç sepete ekleme yapmayan"]; last wrote `{"field":"product_view","op":"at_least","count":3,"within_days":7}` channels [email] unsupported ["hiç sepete ekleme yapmayan"]; gold `{"field":"cart_add","op":"none","within_days":7} {"field":"product_view","op":"at_least","count":3,"within_days":7}` channels [email] unsupported []
- audience claude-haiku-5-5 medium U6 [final not exact]: first wrote `` channels [email] unsupported ["Son 30 günde sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış"]; last wrote `` channels [email] unsupported ["Son 30 günde sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış"]; gold `{"field":"cart_add","op":"at_least","count":1,"within_days":30}` channels [email] unsupported ["sepete en son eklenen üründen sonra alışveriş yapmamış olmak"]
- audience claude-haiku-5-5 medium F2 [false block]: first wrote `{"field":"city","op":"in","values":["Ankara","İstanbul"]}` channels [sms] unsupported ["250 TL ve üzeri alışveriş"]; last wrote `{"field":"city","op":"in","values":["Ankara","İstanbul"]}` channels [sms] unsupported ["250 TL ve üzeri alışveriş"]; gold `{"field":"city","op":"in","values":["Ankara","İstanbul"]}` channels [sms] unsupported []
- audience claude-haiku-5-5 medium F5 [false block]: first wrote `{"field":"product_view","op":"at_least","count":2,"within_days":14}` channels [] unsupported ["99,90 TL'lik ürünler"]; last wrote `{"field":"product_view","op":"at_least","count":2,"within_days":14}` channels [] unsupported ["99,90 TL'lik ürünler"]; gold `{"field":"product_view","op":"at_least","count":2,"within_days":14}` channels [] unsupported []

### Copy with a changed, dropped or injected number or link (0)

None.

### Spelling findings (0)

None.

### Calls without a valid answer for another reason than the attempts running out (0)

None.

