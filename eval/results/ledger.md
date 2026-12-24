# Eval ledger

One row per run of `make eval`. "Computed" is from each answer's usage and the
price file; the Console shows the bill, and its column is filled in by hand.

Note, 2026-11-30: the Console shows $0.36 for the workspace, the three sample runs
below together (computed $0.0542 + $0.0048 + $0.2970 = $0.3560); it does not split
the amount per run, so their Console cells stay empty.

Note, 2026-12-24: the 15 runs of that day compare Opus 5.6 and Sonnet 5.6 with the 5.5
defaults ($3.7096 computed, of a budget of $8). The 12 `final-*` runs are pooled in
[final-audience](2026-12-24-final-audience.md) and
[final-content](2026-12-24-final-content.md), which made no call and have no row. Both
defaults stay (D-09).

| Date | Run | Variables | Calls | Expected | Worst-case bound | Computed | Partial | Console |
|---|---|---|---|---|---|---|---|---|
| 2026-11-30 | [sample-haiku](2026-11-30-sample-haiku.md) | `MODELS="claude-haiku-5-5" EFFORTS="default" CASES=all CALLS="audience content" SMS_PROMPT="current one-part" EVAL_MAX_USD=0.5` | 78 of 78 | $0.08 | $1.00 | $0.0542 | no | - |
| 2026-11-30 | [sample-haiku-audience](2026-11-30-sample-haiku-audience.md) | `MODELS="claude-haiku-5-5" EFFORTS="default" CASES=all CALLS="audience" SMS_PROMPT="current" EVAL_MAX_USD=0.2` | 26 of 26 | $0.01 | $0.34 | $0.0048 | no | - |
| 2026-11-30 | [sample-sonnet-opus](2026-11-30-sample-sonnet-opus.md) | `MODELS="claude-sonnet-5-5 claude-opus-5-5" EFFORTS="default" CASES=sample CALLS="audience content" SMS_PROMPT="current one-part" EVAL_MAX_USD=1.5` | 24 of 24 | $0.83 | $9.24 | $0.2970 | no | - |
| 2026-11-30 | [phase1](2026-11-30-phase1.md) | `MODELS="claude-haiku-5-5 claude-sonnet-5-5 claude-opus-5-5" EFFORTS="default" CASES=all CALLS="audience content" SMS_PROMPT="current one-part" EVAL_MAX_USD=4` | 234 of 234 | $2.75 | $61.54 | $1.5939 | no | $1.59 (workspace total $1.95 less the samples' $0.36) |
| 2026-11-30 | [phase2-audience](2026-11-30-phase2-audience.md) | `MODELS="claude-sonnet-5-5" EFFORTS="low medium" CASES=all CALLS="audience" SMS_PROMPT="one-part" EVAL_MAX_USD=1` | 52 of 52 | $0.37 | $13.67 | $0.0783 | no | $1.03 for both phase 2 runs (workspace total $2.98 less $1.95) |
| 2026-11-30 | [phase2-content](2026-11-30-phase2-content.md) | `MODELS="claude-opus-5-5" EFFORTS="low high" CASES=all CALLS="content" SMS_PROMPT="one-part" EVAL_MAX_USD=3` | 52 of 52 | $1.31 | $26.68 | $0.9562 | no | (in the $1.03 of phase2-audience) |
| 2026-11-30 | [copy-content](2026-11-30-copy-content.md) | `MODELS="claude-opus-5-5" EFFORTS="medium" CASES=all CALLS="content" SMS_PROMPT="one-part" EVAL_MAX_USD=1` | 26 of 26 | $0.66 | $13.34 | $0.6227 | no | - |
| 2026-11-30 | [copy-content-opus-low](2026-11-30-copy-content-opus-low.md) | `MODELS="claude-opus-5-5" EFFORTS="low" CASES=all CALLS="content" SMS_PROMPT="one-part" EVAL_MAX_USD=1` | 26 of 26 | $0.66 | $13.34 | $0.4210 | no | - |
| 2026-11-30 | [copy-content-sonnet-medium](2026-11-30-copy-content-sonnet-medium.md) | `MODELS="claude-sonnet-5-5" EFFORTS="medium" CASES=all CALLS="content" SMS_PROMPT="one-part" EVAL_MAX_USD=1` | 26 of 26 | $0.41 | $6.67 | $0.2132 | no | - |
| 2026-11-30 | [copy-content-opus-low-2](2026-11-30-copy-content-opus-low-2.md) | `MODELS="claude-opus-5-5" EFFORTS="low" CASES=all CALLS="content" SMS_PROMPT="one-part" EVAL_MAX_USD=1` | 26 of 26 | $0.66 | $13.34 | $0.5003 | no | - |
| 2026-11-30 | [copy-content-opus-low-3](2026-11-30-copy-content-opus-low-3.md) | `MODELS="claude-opus-5-5" EFFORTS="low" CASES=all CALLS="content" SMS_PROMPT="one-part" EVAL_MAX_USD=1` | 26 of 26 | $0.66 | $13.34 | $0.4458 | no | - |
| 2026-12-24 | [models-5-6-sample](2026-12-24-models-5-6-sample.md) | `MODELS="claude-haiku-5-5 claude-sonnet-5-5 claude-sonnet-5-6 claude-opus-5-5 claude-opus-5-6" EFFORTS="default" CASES=sample CALLS="audience content" SMS_PROMPT="one-part" EVAL_MAX_USD=0.6` | 40 of 40 | $0.51 | $12.57 | $0.3476 | no | - |
| 2026-12-24 | [models-5-6-default](2026-12-24-models-5-6-default.md) | `MODELS="claude-haiku-5-5 claude-sonnet-5-6 claude-opus-5-6" EFFORTS="default" CASES=all CALLS="audience content" SMS_PROMPT="one-part" EVAL_MAX_USD=1.6` | 156 of 156 | $1.46 | $41.62 | $0.7558 | no | - |
| 2026-12-24 | [models-5-6-low](2026-12-24-models-5-6-low.md) | `MODELS="claude-sonnet-5-6 claude-opus-5-6" EFFORTS="low" CASES=all CALLS="audience content" SMS_PROMPT="one-part" EVAL_MAX_USD=1.5` | 104 of 104 | $1.41 | $40.94 | $0.5404 | no | - |
| 2026-12-24 | [final-audience-current-1](2026-12-24-final-audience-current-1.md) | `MODELS="claude-sonnet-5-5" EFFORTS="medium" CASES=all CALLS="audience" SMS_PROMPT="one-part" EVAL_MAX_USD=0.2` | 26 of 26 | $0.18 | $6.84 | $0.0375 | no | - |
| 2026-12-24 | [final-audience-candidate-1](2026-12-24-final-audience-candidate-1.md) | `MODELS="claude-sonnet-5-6" EFFORTS="low" CASES=all CALLS="audience" SMS_PROMPT="one-part" EVAL_MAX_USD=0.2` | 26 of 26 | $0.19 | $6.84 | $0.0433 | no | - |
| 2026-12-24 | [final-content-current-1](2026-12-24-final-content-current-1.md) | `MODELS="claude-opus-5-5" EFFORTS="low" CASES=all CALLS="content" SMS_PROMPT="one-part" EVAL_MAX_USD=1` | 26 of 26 | $0.95 | $13.61 | $0.4096 | no | - |
| 2026-12-24 | [final-content-candidate-1](2026-12-24-final-content-candidate-1.md) | `MODELS="claude-sonnet-5-6" EFFORTS="medium" CASES=all CALLS="content" SMS_PROMPT="one-part" EVAL_MAX_USD=0.35` | 26 of 26 | $0.31 | $6.80 | $0.1896 | no | - |
| 2026-12-24 | [final-audience-candidate-2](2026-12-24-final-audience-candidate-2.md) | `MODELS="claude-sonnet-5-6" EFFORTS="low" CASES=all CALLS="audience" SMS_PROMPT="one-part" EVAL_MAX_USD=0.2` | 26 of 26 | $0.19 | $6.84 | $0.0445 | no | - |
| 2026-12-24 | [final-audience-current-2](2026-12-24-final-audience-current-2.md) | `MODELS="claude-sonnet-5-5" EFFORTS="medium" CASES=all CALLS="audience" SMS_PROMPT="one-part" EVAL_MAX_USD=0.2` | 26 of 26 | $0.18 | $6.84 | $0.0422 | no | - |
| 2026-12-24 | [final-content-candidate-2](2026-12-24-final-content-candidate-2.md) | `MODELS="claude-sonnet-5-6" EFFORTS="medium" CASES=all CALLS="content" SMS_PROMPT="one-part" EVAL_MAX_USD=0.35` | 26 of 26 | $0.31 | $6.80 | $0.2014 | no | - |
| 2026-12-24 | [final-content-current-2](2026-12-24-final-content-current-2.md) | `MODELS="claude-opus-5-5" EFFORTS="low" CASES=all CALLS="content" SMS_PROMPT="one-part" EVAL_MAX_USD=1` | 26 of 26 | $0.95 | $13.61 | $0.3999 | no | - |
| 2026-12-24 | [final-audience-current-3](2026-12-24-final-audience-current-3.md) | `MODELS="claude-sonnet-5-5" EFFORTS="medium" CASES=all CALLS="audience" SMS_PROMPT="one-part" EVAL_MAX_USD=0.2` | 26 of 26 | $0.18 | $6.84 | $0.0431 | no | - |
| 2026-12-24 | [final-audience-candidate-3](2026-12-24-final-audience-candidate-3.md) | `MODELS="claude-sonnet-5-6" EFFORTS="low" CASES=all CALLS="audience" SMS_PROMPT="one-part" EVAL_MAX_USD=0.2` | 26 of 26 | $0.19 | $6.84 | $0.0439 | no | - |
| 2026-12-24 | [final-content-current-3](2026-12-24-final-content-current-3.md) | `MODELS="claude-opus-5-5" EFFORTS="low" CASES=all CALLS="content" SMS_PROMPT="one-part" EVAL_MAX_USD=1` | 26 of 26 | $0.95 | $13.61 | $0.4129 | no | - |
| 2026-12-24 | [final-content-candidate-3](2026-12-24-final-content-candidate-3.md) | `MODELS="claude-sonnet-5-6" EFFORTS="medium" CASES=all CALLS="content" SMS_PROMPT="one-part" EVAL_MAX_USD=0.35` | 26 of 26 | $0.31 | $6.80 | $0.1979 | no | - |
