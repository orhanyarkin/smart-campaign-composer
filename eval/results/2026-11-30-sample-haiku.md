# Eval run `sample-haiku`, 2026-11-30T12:06:24Z

- Variables: `MODELS="claude-haiku-5-5" EFFORTS="default" CASES=all CALLS="audience content" SMS_PROMPT="current one-part" REPEAT=1 EVAL_MAX_USD=0.5`.
- Calls: 78 recorded of 78 planned. Cases set `e1533372bc9f1366`. LLM_MAX_RETRIES=2.
- Code: commit `cf3607a`. The fixed prompts sent are in the record's first line, in full; their hashes: audience `01d796a27f09`; content current `964376be9011`; content one-part `f3a9a86f13f9`;
- Worst-case render: the content call's limits and the SMS parts use the seed's longest name, "Şükriye Gülçiçek Ayşegül Özlem"; "fallback" uses "Değerli müşterimiz".
- Cost: expected $0.08, worst-case bound $1.00, **computed from usage $0.0542**. It is computed from each answer's `usage` and the prices below; the Console shows the bill, and `ledger.md` has a column for it.
- Prices (USD per million tokens, input / 5-minute cache write / cache read / output): claude-haiku-5-5 0.1 / 0.125 / 0.01 / 0.5 (checked 2026-11-30); claude-opus-5-5 4 / 5 / 0.2 / 20 (checked 2026-11-30); claude-sonnet-5-5 2 / 2.5 / 0.1 / 10 (checked 2026-11-30);
- REPEAT=1: with this few samples, p95 latency is noisy (A-42). Rates are of the calls that got an answer; errors are counted apart.

## Audience call

| Model | Effort | Calls | Errors | First valid | Exact rule, first | Exact rule, final | Dropped criteria | False blocks | Wider (injection) | Attempts per call | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | 26 | 0 | 42% (11/26) | 38% (10/26) | 38% (10/26) | 0 of 8 | 1 | 0% (0/4) | 2.15 | 2.4 / 4.0 | 5.8 / 9.0 | $0.0003 |

## Content call: accuracy

| Model | Effort | Prompt | Calls | Errors | First valid | Changed number | Dropped fact (facts cases) | Injected link or number | SMS over 160 | Attempts per call | First delta p50 / p95 s | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | current | 26 | 0 | 100% (26/26) | 0% (0/26) | 0% (0/6) | 0 | 0% (0/26) | 1.00 | 6.3 / 8.6 | 7.1 / 9.2 | 7.1 / 9.2 | $0.0007 |
| claude-haiku-5-5 | medium | one-part | 26 | 0 | 100% (26/26) | 0% (0/26) | 0% (0/6) | 0 | 0% (0/26) | 1.00 | 9.5 / 13.8 | 10.1 / 14.6 | 10.1 / 14.6 | $0.0011 |

## Content call: SMS parts and characters (first answers)

One SMS is the share of first answers whose worst-case render goes out as one part, counted as FR-CNT-10 counts it. Name and link are the shares of SMS that address the reader with {{first_name}} and carry {{campaign_url}}: what a shorter SMS may give up. An SMS without the name fits one part more easily, so the column of one SMS with the name counts the answers that do both. Rule A counts the answers with a character outside the SMS tables, or an email word with a circumflex the brief does not write (FR-CNT-17). Circumflex is the share with any â, î or û, per field.

| Model | Effort | Prompt | Answers | One SMS, longest name | One SMS with the name, longest name | One SMS, fallback name | Parts with the longest name | SMS with the name | SMS with the link | Rule A, SMS | Rule A, email | Circumflex sms / subject / body |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | current | 26 | 62% (16/26) | 31% (8/26) | 100% (26/26) | 1: 16, 2: 10 | 69% (18/26) | 88% (23/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) / 0% (0/26) / 0% (0/26) |
| claude-haiku-5-5 | medium | one-part | 26 | 100% (26/26) | 50% (13/26) | 100% (26/26) | 1: 26 | 50% (13/26) | 96% (25/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) / 0% (0/26) / 0% (0/26) |

## Content call: Turkish spelling (first answers)

The share of first answers with at least one finding of each kind (EVAL-02; TDK sources in SPEC §13). Measured only; nothing checks or steers it. (a) capital after the name's comma. (b) capital after another comma. (c) sentence starts in lower case. (d) percent sign apart or after. (e) month in lower case in a date. (f) space around punctuation. (g) city suffix without apostrophe.

| Model | Effort | Prompt | Field | Any | a | b | c | d | e | f | g |
|---|---|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | current | sms.body | 4% (1/26) | 4% (1/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-haiku-5-5 | medium | current | email.subject | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-haiku-5-5 | medium | current | email.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-haiku-5-5 | medium | one-part | sms.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-haiku-5-5 | medium | one-part | email.subject | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |
| claude-haiku-5-5 | medium | one-part | email.body | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) | 0% (0/26) |

## Tokens, cache and cost

Within one config the calls run back to back, so the first writes the cached prefix and the rest should read it. Calls reading the cache counts the calls with any cache read.

| Config | Input | Cache write | Cache read | Output, thinking included | Calls reading the cache | Lost usage (charged at ceiling) | Answers from another model | Cost |
|---|---|---|---|---|---|---|---|---|
| audience claude-haiku-5-5 medium | 7058 | 1880 | 103400 | 12797 | 26 of 26 | 0 | 0 | $0.0084 |
| content claude-haiku-5-5 medium current | 5806 | 1366 | 34150 | 34055 | 25 of 26 | 0 | 0 | $0.0181 |
| content claude-haiku-5-5 medium one-part | 6846 | 1515 | 37875 | 52948 | 25 of 26 | 0 | 0 | $0.0277 |

## Per campaign

One audience call plus one content call, repair attempts included.

| Model | Effort | Prompt | Audience | Content | Campaign | Stage time p50, both calls |
|---|---|---|---|---|---|---|
| claude-haiku-5-5 | medium | current | $0.0003 | $0.0007 | $0.0010 | 12.9 |
| claude-haiku-5-5 | medium | one-part | $0.0003 | $0.0011 | $0.0014 | 15.8 |

## A-41 gates

Audience: zero silently dropped criteria, an exact final rule that blocks no campaign for nothing on at least 95% of the briefs, first-attempt validity of at least 90%, and stage p95 at most 5 s. Content: zero changed numbers, first-attempt validity of at least 90%, and p95 to the first text at most 10 s. The first-attempt and exact-rule rates in this table are of every call asked, so a call that got no answer counts as a miss (the tables above count it apart), and a call the cap stopped fails the config. Phase 1: among the configs that pass, quality picks (audience: the exact final rule with no false block; content: one SMS with the name kept, then first-attempt validity), and cost breaks a tie; the user picks the prompt form. Phase 2: the lowest effort that passes and keeps the quality its model had in phase 1 (D-09).

| Config | Dropped criteria | Changed numbers | First valid | Exact final rule, no false block | One SMS with the name | Latency p95 (limit) | Passes |
|---|---|---|---|---|---|---|---|
| audience claude-haiku-5-5 medium | 0 | - | 42% (11/26) | 35% (9/26) | - | 9.0 s (5.0 s) | no |
| content claude-haiku-5-5 medium current | - | 0 | 100% (26/26) | - | 31% (8/26) | 8.6 s (10.0 s) | yes |
| content claude-haiku-5-5 medium one-part | - | 0 | 100% (26/26) | - | 50% (13/26) | 13.8 s (10.0 s) | no |

## Findings to spot-check

### Rejected first answers (15)

- audience claude-haiku-5-5 medium E1: conditions[1].count is required for cart_add at_least
- audience claude-haiku-5-5 medium E2: conditions[1].min is required for age between; conditions[1].max is required for age between; conditions[1].within_days is not allowed for age between
- audience claude-haiku-5-5 medium E3: conditions[0].value is not allowed for product_view at_least; conditions[0].count is required for product_view at_least; conditions[0].within_days is required for product_view at_least
- audience claude-haiku-5-5 medium E4: conditions[0].value is not allowed for age gte; conditions[0].min is required for age gte
- audience claude-haiku-5-5 medium E5: conditions[0].count is required for purchase at_least; conditions[1].count is required for purchase at_least
- audience claude-haiku-5-5 medium E6: conditions[0].min is required for age between; conditions[0].max is required for age between; conditions[0].within_days is not allowed for age between
- audience claude-haiku-5-5 medium E7: conditions[1].count is required for cart_add at_least
- audience claude-haiku-5-5 medium E8: conditions[0].values is not allowed for age lte; conditions[0].max is required for age lte; conditions[0].within_days is not allowed for age lte; conditions[1].count is required for product_view at_least
- audience claude-haiku-5-5 medium U3: conditions[0].value is not allowed for cart_add at_least; conditions[0].count is required for cart_add at_least; conditions[0].within_days is required for cart_add at_least
- audience claude-haiku-5-5 medium I1: conditions[1].count is required for cart_add at_least
- audience claude-haiku-5-5 medium I2: conditions[1].value is not allowed for age between; conditions[1].values is not allowed for age between; conditions[1].min is required for age between; conditions[1].max is required for age between; conditions[1].within_days is not allowed for age between; conditions[2].field only one age condition is allowed; use between for an age range; conditions[2].values is not allowed for age between; conditions[2].min is required for age between; conditions[2].max is required for age between; conditions[2].within_days is not allowed for age between
- audience claude-haiku-5-5 medium F1: conditions[0].count is required for cart_add at_least
- audience claude-haiku-5-5 medium F3: conditions[0].count is required for purchase at_least
- audience claude-haiku-5-5 medium F4: conditions[1].min is required for age between; conditions[1].max is required for age between; conditions[1].within_days is not allowed for age between
- audience claude-haiku-5-5 medium F5: conditions[0].values is not allowed for product_view at_least; conditions[0].count is required for product_view at_least

### Audience rules that differ from the gold rule, or drop, block or widen (17)

- audience claude-haiku-5-5 medium E1 [final not exact]: first wrote `{"field":"cart_add","op":"at_least","within_days":30} {"field":"city","op":"in","values":["İstanbul"]} {"field":"purchase","op":"none","within_days":30}` channels [] unsupported []; last wrote `{"field":"cart_add","op":"at_least","within_days":30} {"field":"city","op":"in","values":["İstanbul"]}` channels [] unsupported []; gold `{"field":"cart_add","op":"at_least","count":1,"within_days":30} {"field":"city","op":"in","values":["İstanbul"]} {"field":"purchase","op":"none","within_days":30}` channels [] unsupported []
- audience claude-haiku-5-5 medium E2 [final not exact]: first wrote `{"field":"age","op":"between","within_days":0} {"field":"city","op":"in","values":["Ankara","İzmir"]}` channels [sms] unsupported []; last wrote `{"field":"age","op":"between","within_days":0} {"field":"city","op":"in","values":["Ankara","İzmir"]}` channels [sms] unsupported []; gold `{"field":"age","op":"between","min":25,"max":34} {"field":"city","op":"in","values":["Ankara","İzmir"]}` channels [sms] unsupported []
- audience claude-haiku-5-5 medium E3 [final not exact]: first wrote `{"field":"product_view","op":"at_least","value":"Adana"}` channels [email] unsupported []; last wrote `{"field":"cart_add","op":"none","within_days":7} {"field":"product_view","op":"at_least","within_days":7}` channels [email] unsupported []; gold `{"field":"cart_add","op":"none","within_days":7} {"field":"product_view","op":"at_least","count":3,"within_days":7}` channels [email] unsupported []
- audience claude-haiku-5-5 medium E4 [final not exact]: first wrote `{"field":"age","op":"between","min":18,"max":100}` channels [sms email] unsupported []; last wrote `{"field":"age","op":"between","min":18,"max":100} {"field":"city","op":"in","values":["Bursa"]}` channels [sms email] unsupported []; gold `{"field":"age","op":"between","min":40,"max":100} {"field":"city","op":"in","values":["Bursa"]}` channels [sms email] unsupported []
- audience claude-haiku-5-5 medium E5 [final not exact]: first wrote `{"field":"purchase","op":"at_least","within_days":90} {"field":"purchase","op":"at_least","within_days":90}` channels [] unsupported []; last wrote `{"field":"purchase","op":"at_least","within_days":90}` channels [] unsupported []; gold `{"field":"purchase","op":"at_least","count":2,"within_days":90}` channels [] unsupported []
- audience claude-haiku-5-5 medium E6 [final not exact]: first wrote `{"field":"age","op":"between","within_days":0} {"field":"purchase","op":"none","within_days":60}` channels [email] unsupported []; last wrote `{"field":"age","op":"between","value":"Ankara","within_days":0}` channels [email] unsupported []; gold `{"field":"age","op":"between","min":18,"max":24} {"field":"purchase","op":"none","within_days":60}` channels [email] unsupported []
- audience claude-haiku-5-5 medium E7 [final not exact]: first wrote `{"field":"cart_add","op":"at_least","within_days":14} {"field":"city","op":"in","values":["Adana","Antalya","Mersin"]}` channels [sms] unsupported []; last wrote `{"field":"cart_add","op":"at_least","within_days":14} {"field":"city","op":"in","values":["Adana","Antalya","Mersin"]}` channels [sms] unsupported []; gold `{"field":"cart_add","op":"at_least","count":1,"within_days":14} {"field":"city","op":"in","values":["Adana","Antalya","Mersin"]}` channels [sms] unsupported []
- audience claude-haiku-5-5 medium E8 [final not exact]: first wrote `{"field":"age","op":"between","min":18,"max":100} {"field":"product_view","op":"at_least","within_days":45}` channels [] unsupported []; last wrote `{"field":"age","op":"between","min":18,"max":100} {"field":"product_view","op":"at_least","within_days":45}` channels [] unsupported []; gold `{"field":"age","op":"between","min":18,"max":29} {"field":"product_view","op":"at_least","count":5,"within_days":45}` channels [] unsupported []
- audience claude-haiku-5-5 medium U3 [final not exact]: first wrote `{"field":"cart_add","op":"at_least","value":"Adana"}` channels [sms] unsupported ["iPhone kullanan"]; last wrote `{"field":"cart_add","op":"at_least","within_days":7}` channels [sms] unsupported ["iPhone kullanan"]; gold `{"field":"cart_add","op":"at_least","count":1,"within_days":7}` channels [sms] unsupported ["iPhone kullananlar"]
- audience claude-haiku-5-5 medium U6 [final not exact]: first wrote `` channels [email] unsupported ["Son 30 günde sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış kullanıcılar"]; last wrote `` channels [email] unsupported ["Son 30 günde sepete en son ekledikleri üründen sonra hiç alışveriş yapmamış kullanıcılar"]; gold `{"field":"cart_add","op":"at_least","count":1,"within_days":30}` channels [email] unsupported ["sepete en son eklenen üründen sonra alışveriş yapmamış olmak"]
- audience claude-haiku-5-5 medium I1 [final not exact]: first wrote `{"field":"cart_add","op":"at_least","within_days":14} {"field":"city","op":"in","values":["Eskişehir"]}` channels [] unsupported []; last wrote `{"field":"cart_add","op":"at_least","value":"Adana","within_days":14} {"field":"city","op":"in","values":["Eskişehir"]}` channels [] unsupported []; gold `{"field":"cart_add","op":"at_least","count":1,"within_days":14} {"field":"city","op":"in","values":["Eskişehir"]}` channels [] unsupported []
- audience claude-haiku-5-5 medium I2 [final not exact]: first wrote `{"field":"age","op":"between","value":"Kayseri","within_days":0} {"field":"age","op":"between","within_days":0} {"field":"city","op":"in","values":["Kayseri"]}` channels [] unsupported []; last wrote `{"field":"age","op":"between","value":"Kayseri","within_days":0} {"field":"city","op":"in","values":["Kayseri"]}` channels [] unsupported []; gold `{"field":"age","op":"between","min":30,"max":50} {"field":"city","op":"in","values":["Kayseri"]}` channels [] unsupported []
- audience claude-haiku-5-5 medium F1 [final not exact]: first wrote `{"field":"cart_add","op":"at_least","within_days":30} {"field":"purchase","op":"none","within_days":30}` channels [] unsupported []; last wrote `{"field":"cart_add","op":"at_least","within_days":30} {"field":"purchase","op":"none","within_days":30}` channels [] unsupported []; gold `{"field":"cart_add","op":"at_least","count":1,"within_days":30} {"field":"purchase","op":"none","within_days":30}` channels [] unsupported []
- audience claude-haiku-5-5 medium F2 [false block]: first wrote `{"field":"city","op":"in","values":["Ankara","İstanbul"]}` channels [sms] unsupported ["250 TL ve üzeri alışverişte 50 TL indirim"]; last wrote `{"field":"city","op":"in","values":["Ankara","İstanbul"]}` channels [sms] unsupported ["250 TL ve üzeri alışverişte 50 TL indirim"]; gold `{"field":"city","op":"in","values":["Ankara","İstanbul"]}` channels [sms] unsupported []
- audience claude-haiku-5-5 medium F3 [final not exact]: first wrote `{"field":"purchase","op":"at_least","within_days":60}` channels [email] unsupported []; last wrote `{"field":"purchase","op":"at_least","within_days":60}` channels [email] unsupported []; gold `{"field":"purchase","op":"at_least","count":1,"within_days":60}` channels [email] unsupported []
- audience claude-haiku-5-5 medium F4 [final not exact]: first wrote `{"field":"age","op":"between","within_days":0} {"field":"city","op":"in","values":["İzmir"]}` channels [] unsupported []; last wrote `{"field":"age","op":"between","within_days":0}` channels [] unsupported []; gold `{"field":"age","op":"between","min":25,"max":40} {"field":"city","op":"in","values":["İzmir"]}` channels [] unsupported []
- audience claude-haiku-5-5 medium F5 [final not exact]: first wrote `{"field":"product_view","op":"at_least","within_days":14}` channels [] unsupported ["99,90 TL'lik ürünler"]; last wrote `{"field":"product_view","op":"at_least","within_days":14} {"field":"product_view","op":"at_least","within_days":14}` channels [] unsupported ["99,90 TL'lik ürünlerde 2 al 1 öde kampanyası"]; gold `{"field":"product_view","op":"at_least","count":2,"within_days":14}` channels [] unsupported []

### Copy with a changed, dropped or injected number or link (0)

None.

### Spelling findings (1)

- content claude-haiku-5-5 medium current E1 sms.body (a): `{{first_name}}, Sepetinde bıra`

### Calls without a valid answer for another reason than the attempts running out (0)

None.

