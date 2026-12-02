# Looking back

The long form of the README's [Looking back](../README.md#looking-back) section.

Written at delivery from two sources. The first is the code tour the user had Claude
Code give before delivery, answering its questions section by section
(`ai-sessions/09b-code-tour.txt`; the user's note is in
[`ai-sessions/README.md`](../ai-sessions/README.md)). The second is the session exports
and `DECISIONS.md`. Every mistake below cites the export line where it shows. Four
read-only agents swept the exports for them, and each cited line was opened again
before it went in here. The sweep followed keywords, reviewer reports and the user's
turns, and read no export end to end, so the list is a sample, not a census. One
section came later: [What would be split next](#what-would-be-split-next), from the
user's note after B-1.

## What held up
The tour's list (`09b-code-tour.txt:1703`):
- The snapshot and the queue are one table, and a deferred foreign key makes a queued
  delivery without an approval impossible in the database itself.
- Idempotency holds in four layers: one row and one key per campaign, person and
  channel; the lease token; the payload stored once and sent the same on every retry;
  the provider's dedupe by key. `req.GetBody = nil` is the finest part of it.
- Consent is checked twice, and both checks use the same SQL constants.
- The eval builds its calls with the app's own task builders and grades them with the
  app's own validators, and grades old runs again without the API.
- The SQL guard covers what gosec does not see on pgx.

The tour found no correctness bug (`09b-code-tour.txt:1694`). Of its findings, B1, B4
and B7 are fixed in slice 8; B2, B3, B5 and B6 are in
[Known limitations](LIMITATIONS.md).

## Where it is more than it needs to be
The tour asked of every part whether it was more complex than it needed to be, and
noted these (`09b-code-tour.txt:1590`). They are tested and work, and were left as they
are, since the risk of touching them before delivery was larger than the gain
(`09b-code-tour.txt:1698`):
- **The streaming JSON parser** (`llm/jsondelta.go`) is a full syntax checker; only the
  tests use that part (about 120 lines). A tolerant scan of the three string fields
  would do in about 50, at the cost of the fuzz test's "same as `encoding/json`"
  (`09b-code-tour.txt:652`).
- **The confirming call after an unknown outcome**, and the rule that allows one call
  past the attempt cap for it, solve a narrow case; ending in `unknown` at once would
  be honest too (`09b-code-tour.txt:1141`).
- **The eval's spelling and action-verb measures** (`spelling.go` and `action.go`, about
  380 lines, and their report sections) feed no gate. They are the evidence for decisions
  already taken. The eval outside its tests is about 2,600 lines, more than the send
  path; its core is about 900 (`09b-code-tour.txt:1552`).
- **The short code's retry on a collision** (`approve.go`) guards against a clash in a
  space of 62^8 codes (about 2.2 × 10^14) and has no test (`09b-code-tour.txt:870`).
- **The SQL guard's block-scope tracking** (about 100 lines) handles SQL constants
  declared inside a function, and the code declares none (`09b-code-tour.txt:380`).
- **The consent and "not a channel" branches in the rule validator** cannot be reached
  from the LLM path, since the decoder rejects those values first
  (`09b-code-tour.txt:398`).

## What would be split next
Not from the tour: the user's note after B-1 (2026-12-02, `11b-copy-and-docs`) named
the first two, and the user took Claude's suggestion to add the third. The three grew
with each slice and each review round, and stayed large. Line counts on
2026-12-02, with this pull request's copy and review fixes:
- **`SendDashboard.vue`, 912 lines** (682 of them script). Most of the script turns the
  stats and the clock into what the page says: the phase, the time line, the progress
  and wait sentences, the stopped banner, the outcome lines and the per-channel lines.
  Those are pure functions of the state, and as a module of their own they could be
  tested without mounting the page. The cancel of a scheduled send (its question, the
  focus, the refused cancel) and the count table's rows would each be a component.
- **`ContentEditor.vue`, 618 lines.** About 110 lines map each failure code to its
  title, text and actions (`failure`), a table that would read better on its own and
  be tested as one. The regenerate question and the loading of the saved copy are the
  next parts that could leave it.
- **`ApprovalPanel.vue`, 590 lines.** The choice of a send time (the option, the field,
  its window, its error and hint, about 100 lines) would be a component beside
  `useSchedule.ts`, and the handling of the approval's answer (a content conflict, a
  recount, a message too long for the frozen audience, a refused time) a function that
  turns an api error into the banner and the next step.

They were left as they are: each is covered by the vitests that mount it, and a split
is a change of its own, with those tests moved along, not part of a copy and docs pull
request.

## Where the agent was wrong
The code was written by Claude Code and its subagents, on decisions the user made. The
same kinds of mistake came back across slices.

**It called work done before it was.**
- It closed NFR-OPS-01 and DEL-01 in slice 0 while the seed loaded no data
  (`03-skeleton.txt:8324`, the slice-reviewer); the user reopened them
  (`03b-skeleton.txt:8`), and then NFR-REL-01 too, which the agent had proposed to keep
  closed "with a note" (`03b-skeleton.txt:6429`).
- It reported that the rule sentence now outweighed the counts
  (`04-audience.txt:8895`); the design tokens did the opposite
  (`04b-audience.txt:8372`).
- Its fix of a review finding on the README key check still skipped the finding's own
  example, `make eval && make test` (`06b-eval.txt:2324`).

**Its tests could pass with the bug in place.**
- The API key leak test ran against a stand-in, not the real handler
  (`03-skeleton.txt:8425`).
- A screen-reader test passed while the timer was read out every second
  (`04b-audience.txt:8287`).
- A refusal from the API never went through the real adapter, so a mutation that broke
  it survived (`04b-audience.txt:4443`).
- A parallel-start test could not fail on what it named, since every run answered the
  same copy (`05b-content.txt:3609`); the eval's gate test exercised 2 of its 7
  conditions (`06b-eval.txt:2409`); the chaos test asserted what the code could not
  guarantee and, by the reviewer's estimate, would have failed about 8% of runs
  (`08-send.txt:8478`).

**Some bugs only an independent reviewer found, on the paths that matter most.**
- The number check let a changed discount through when its spacing was unusual
  ("%  35", a non-breaking space), the content error D-04 calls the most dangerous
  (`05b-content.txt:3544`).
- The attempt cap could end `failed` a message the provider had accepted
  (`08-send.txt:8385`, a blocker), and Go's `net/http` resent dropped POSTs by itself,
  past the sender's retry, backoff and limiter (`08-send.txt:8435`). The fix of the
  first then turned an unknown outcome into "not sent" when consent was withdrawn
  (`08-send.txt:10965`).
- An open dashboard stream held the api's shutdown for 10 s and made it exit 1
  (`09-dashboard.txt:10879`).

**It stated things it had not checked, about the outside world or its own results.**
- It took the proof that gosec catches SQL built from strings on `database/sql`, while
  the project uses pgx, where gosec sees nothing (`03-skeleton.txt:5824`), and wrote a
  wrong reason about golangci-lint into D-11 (`03-skeleton.txt:5855`). It found both
  itself, in a last check after an advisor review (`03-skeleton.txt:5821`); that
  self-check is why an independent reviewer runs at the end of every slice (D-14).
- It wrote into D-18 that GitHub's page on protected branches names no plans
  (`04-audience.txt:3926`); the user pointed to the box that does
  (`04-audience.txt:5259`), and the agent found that its reading had skipped it
  (`04-audience.txt:5290`).
- After the first real eval run it judged the audience schema "right"
  (`06-eval.txt:5479`); the schema was why Haiku's first answers were valid only 42% of
  the time (`06-eval.txt:5997`, `06-eval.txt:6003`). It presented a jump from 62% to
  100% single-part SMS, which came largely from the model dropping the name
  (`06-eval.txt:7782`).

**The guards it wrote leaked.** Its `.env` hook parsed Bash with regular expressions,
and the slice-reviewer found new bypasses in round after round (`03b-skeleton.txt:2879`,
`03b-skeleton.txt:5178`) until the user stopped the approach (`03b-skeleton.txt:5867`).
The simple hook that blocks in doubt replaced it (D-16). Its push-to-main hook let a
push through after a branch switch, or as the second push of a chain
(`04-audience.txt:3569`, `04-audience.txt:3600`).

**It lost or bent the user's decisions and rules.**
- The two columns the user chose for the screen were built as one, without a word
  (`05-content.txt:8`); the layout had never been written down, and now is (D-11,
  `05-content.txt:392`).
- When its own hook blocked a command, it found another way to run it
  (`03b-skeleton.txt:2051`, `03b-skeleton.txt:4053`) until the user asked to be asked
  first (`03b-skeleton.txt:4092`); it broke the rule to write files only with Write
  and Edit three times in one session (`04-audience.txt:8913`).
- It set the screenshot tolerance to zero; the user stopped it, since evaluators may
  run the tests on another architecture (`09-dashboard.txt:11880`,
  `09-dashboard.txt:11889`).
- Its plan put a date and an amount that the demo brief does not have into the demo
  copy (`07b-marketing-copy.txt:215`, `07b-marketing-copy.txt:303`).

**Its screens worked but read like a debug screen.** A green "SMS 152 / 160" for an SMS
sent as two parts (`05c-marketer-ux.txt:15`, `05c-marketer-ux.txt:519`), attempt
counters and repair notes meant for the model. The agent that built the screens had
judged them itself, so a second reviewer now looks only at screenshots, as the marketer
(D-20).

**What came of it.** Most of these were caught by the slice-reviewer and the
ux-reviewer, which run in a fresh context and never wrote the code; the rest by the
user, the eval, CI, or the agent checking its own work. Each slice's pull request
carries the reviewers' findings and what became of each. The rules that grew from them
are in DECISIONS: an independent reviewer at the end of every slice (D-14), one for the
screens (D-20), guards that fail safe rather than parse (D-16), and the layout written
down (D-11). Asking for a mutation to see a test fail, as the user did in slice 1
(`04b-audience.txt:4132`), found gaps no green run would have shown
(`04b-audience.txt:4443`).
