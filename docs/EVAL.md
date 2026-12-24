# The eval

The long form of the README's [Eval](../README.md#eval) section. The commands of the
runs stay in the README, where `scripts/readme-commands` sees that they need a key.

`make eval` runs the app's two LLM calls, the audience rule and the copy, over 26 fixed
briefs on each model and effort asked for, and grades every answer with deterministic
checks, no LLM judge (EVAL-01, EVAL-02): first-attempt validity, the exact rule,
criteria the whitelist cannot express that were dropped silently, injections, changed
or dropped numbers, the SMS limit, how often the SMS fits one part, whether a verb
asks for an action right before the SMS link, the circumflex, a closed list of Turkish
spelling checks, and the share of emails with none of these problems (clean emails).
The calls are built by the app's own code, and the content call streams as it does in
the app. The defaults the app uses are picked from its results (EVAL-03, D-09): Sonnet 5.5 at `medium` for the audience call, and Opus 5.5 at
`low` with the one-part prompt for the content call (`medium` until the copy principles
of FR-CNT-18 made it slower than the 10 s gate).

**Known limitation: Turkish grammar is caught at approval, not by a check.** No rule
checks the grammar or fluency of the copy, and the eval measures only the rules: a case
suffix the verb does not take ("sepetine %30 indirim seni bekliyor") passes every check
and every eval measure. The prompt asks for correct grammar in general words, and the
marketer reads every message before approving it; that is where such an error is
caught (D-09, the user's decision 2026-12-01). An LLM judge of the copy's Turkish for
the eval is in "Not done" (B-4).

It is not in CI and not in `make verify`: it calls the real API, so it spends money,
needs a key, and gives different answers on every run. CI and every test use the mock
LLM with no key (NFR-TST-01).

**Before a run.** Put the key in `.env`, which git ignores, as
`ANTHROPIC_API_KEY=<key>`; `LLM_PROVIDER` can stay unset. The eval container gets the
key and the content settings, no database setting, and may write only under `eval/`.

**Cost.** Without `YES=1`, `make eval` prints the plan, the expected cost (one attempt
per call, at the token sizes in `eval/prices.json`) and the worst-case bound (every
call using all 3 attempts at `max_tokens`), and stops. It does not start when the
expected cost is above `EVAL_MAX_USD`, and it stops as soon as its spend reaches it,
within one attempt; everything it paid for is kept, marked partial. Calls run one at a
time, not through the Message Batches API (D-22).

**The runs.** The sample (the first block in the README) runs Haiku on every brief and
Sonnet and Opus on one brief per category, each with both forms of the content prompt.
Its results set the latency thresholds and phase 1's cap (A-41, A-42). Then phase 1
compares the three models at their own default effort, with both prompt forms, and the
user picks the form from it. Phase 2 tries the efforts below each call's winner's
default, for that call only: the winner already passes at its default, so a higher
effort cannot be picked (A-41). The second block in the README holds the runs of
2026-11-30 (the content run tried `high` as well, and it failed the latency gate).

**The 5.6 models (2026-12-24): the 5.5 defaults stay.** Opus 5.6 and Sonnet 5.6 were
measured under a rule written before their first run (D-09, "When a newer model replaces
a default"): a sample, a run at the default efforts with Haiku 5.5, a run at `low`, and a
final of each call's candidate against the current default. The final is 78 calls per
setting, in runs that alternate the two. The numbers are from its pooled reports
([audience](../eval/results/2026-12-24-final-audience.md),
[content](../eval/results/2026-12-24-final-content.md)):

| Call | Setting | First valid | Quality | Stage p50 / p95 | Cost per call |
|---|---|---|---|---|---|
| Audience | Sonnet 5.5 `medium` (default) | 78/78 | exact rule 76/78 | 1.02 / 1.51 s | $0.0016 |
| Audience | Sonnet 5.6 `low` | 78/78 | exact rule 78/78 | 1.05 / 2.10 s | $0.0017 |
| Content | Opus 5.5 `low` (default) | 78/78 | one SMS with the name 78/78, clean email 77/78 | 6.8 / 9.5 s | $0.0157 |
| Content | Sonnet 5.6 `medium` | 78/78 | one SMS with the name 72/78, clean email 77/78 | 4.7 / 7.7 s | $0.0075 |

- **Why not on the audience call:** the p95 is 39% longer and the rule allows 15%. The
  two exact rules more are under the four that would count as better.
- **Why not on the content call:** six SMS, all on briefs with a date or a price to state,
  need two parts with the longest name. The rule allows three calls behind.
- **What is better on 5.6:** every audience rule was exact, and the copy came about a
  third faster at half the cost, with the same validity and the same clean emails.
- **Not measured:** the Turkish. A blind reading was planned only for a candidate that
  passed on the numbers, so the texts were not compared.
- **Open question:** whether a prompt that leaves more room on such briefs closes the SMS
  gap, which was 1 to 3 characters. The prompts were frozen in this comparison (D-09).

| Variable | Default | What it sets |
|---|---|---|
| `MODELS` | the three 5.5 models | The models; they run from the cheapest to the most expensive |
| `EFFORTS` | `default` | The efforts; `default` is each model's own (`high` on Sonnet 5.5, `medium` on the others) |
| `CASES` | `all` | `all` (26 briefs) or `sample` (one per category) |
| `CALLS` | both | `audience`, `content`, or both |
| `SMS_PROMPT` | the app's form | `current`, `one-part`, or both: the content call runs once per form |
| `REPEAT` | `1` | Runs per brief |
| `EVAL_MAX_USD` | `5` | The cap of this run |
| `LABEL` | `sample` or `run` | Names the run's files |
| `YES` | unset | `YES=1` runs it; without it, only the estimate is printed |

**Results.** Each run writes three things under `eval/results/`, all committed:
- `<date>-<label>.jsonl`, every attempt's raw answer, usage and latency;
- `<date>-<label>.md`, the report;
- a row in `ledger.md` with the run's estimate and its cost computed from usage. The
  Console shows the bill, and the ledger has a column for that amount.

The graders read only the record, so `make eval-report RUN=eval/results/<file>.jsonl`
grades a run again for free after a grader changes. It grades against today's case set
and says so at the top of the report when that set changed since the run. The
committed reports are the ones written on the day of each run: graded again today,
they also show the measures added since (such as the action verb before the link), so
`make eval-report` rewrites them with those, and `git checkout` brings the originals
back.

`make eval-report RUN="<file> <file> <file>" LABEL=<name>` writes one report over the
calls of several runs, for runs that alternate two settings: its rates and percentiles
are of all the calls together, not an average of the runs.

**What it cost** (D-09, `eval/results/ledger.md`): 26 runs, $8.90 computed from usage.
The Console bill matched the first six, the model choice, at $2.98. The five later runs
of the content call, for the copy rules ($2.20), and the 15 of the 5.6 comparison
($3.71) are computed only.
