# Eval ledger

One row per run of `make eval`. "Computed" is from each answer's usage and the
price file; the Console shows the bill, and its column is filled in by hand.

| Date | Run | Variables | Calls | Expected | Worst-case bound | Computed | Partial | Console |
|---|---|---|---|---|---|---|---|---|
| 2026-11-30 | [sample-haiku](2026-11-30-sample-haiku.md) | `MODELS="claude-haiku-5-5" EFFORTS="default" CASES=all CALLS="audience content" SMS_PROMPT="current one-part" EVAL_MAX_USD=0.5` | 78 of 78 | $0.08 | $1.00 | $0.0542 | no | - |
| 2026-11-30 | [sample-haiku-audience](2026-11-30-sample-haiku-audience.md) | `MODELS="claude-haiku-5-5" EFFORTS="default" CASES=all CALLS="audience" SMS_PROMPT="current" EVAL_MAX_USD=0.2` | 26 of 26 | $0.01 | $0.34 | $0.0048 | no | - |
