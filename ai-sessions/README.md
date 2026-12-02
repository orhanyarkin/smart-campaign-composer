# Session exports

One Claude Code session per slice step, exported with `/export` as `NN-<name>.txt`. A
letter after the number marks a session between the numbered ones. `03b`, `04b`, `05b`
and `06b` continue the slice of the session before them. The others are work of their
own: `05c-marketer-ux` and `07b-marketing-copy` are pull requests between slices,
`09b` is a read-only code tour (below), `10b-dev-tools` the API document and the
developer tools after slice 8 (D-27, D-28), `11b-copy-and-docs` the copy and docs
work after B-1, and `11c-demo-gif` the README's demo GIF (D-30). Every file is
scrubbed with `scripts/scrub-sessions --fix`, then `--check`, before it is committed
(DEL-06).

## A note from the author

The note as the author wrote it, in Turkish, with an English translation below it.

Case dokümanını modele verdim, ama değerlendirme kriterlerini anlatan e-postayı
vermedim. Modelin hangi bölümün ne kadar puan getirdiğini bilip davranışını buna göre
şekillendirmesini istemedim. Bunun yerine kriterlerden çıkan direktifleri sadeleştirip
parçalara ayırdım ve ne yapılacağını, kesinlikle uyulması gereken kuralları
prompt'larımda kendim belirttim.

İş hayatımda macOS kullanıyorum, bu case'i ise Windows üzerinde WSL ile geliştirdim.
Oturumlar sırasında yaşadığım ortam sorunlarını (dolan disk, takılan Docker, WSL)
claude.ai üzerinden bir sohbetle bilgisayarıma bağlanarak teşhis ettim. Böylece
geliştirme yapan Claude Code oturumlarının context'i bu işlere harcanmadı. Sohbet
kişisel bilgiler de içerdiği için paylaşmıyorum. Oradan çıkan kararlar buradaki
oturumlarda prompt olarak, gerekçeleriyle birlikte DECISIONS.md'de duruyor.

Teslimden önce kodun yapısını ve mimarisini son kez gözden geçirmek için Claude'a bir
kod turu yaptırdım ve sorularını cevapladım (09b-code-tour). Turda çıkan bulgular
[`docs/LOOKING-BACK.md`](../docs/LOOKING-BACK.md) dosyasında.

**In English.** I gave the model the case document, but not the email that described
the evaluation criteria. I did not want the model to know how many points each part
brings and shape its behaviour accordingly. Instead, I simplified the directives that
follow from the criteria and split them into parts, and stated myself in my prompts
what was to be done and the rules that had to be followed without exception.

At work I use macOS; I developed this case on Windows with WSL. I diagnosed the
environment problems I hit during the sessions (a full disk, a stuck Docker, WSL) in a
chat on claude.ai that connected to my computer, so the context of the Claude Code
sessions that did the development was not spent on them. I am not sharing that chat,
since it also holds personal information. The decisions that came out of it appear in
the sessions here as prompts, and in DECISIONS.md with their reasons.

Before delivery, to review the structure and the architecture of the code one last
time, I had Claude give me a code tour and answered its questions (09b-code-tour). The
findings of the tour are in [`docs/LOOKING-BACK.md`](../docs/LOOKING-BACK.md).

## Sessions and slices

The slices are in `docs/PLAN.md`. Slice 6 (failures and recovery) was merged into
slice 5 at the start of `08-send` (the user's decision, 2026-12-01): its failure cases
are the same send path, so they were built with it. There is no `09-failures` session,
and the sessions after it moved up by one, so slice 7 is `09-dashboard` and slice 8 is
`10-delivery`.

| Session | Work |
|---|---|
| `00-setup` | The environment and the repository skeleton, before any code |
| `01-spec` | `docs/SPEC.md` from the case brief |
| `02-plan` | `docs/PLAN.md` and the first decisions |
| `03-skeleton`, `03b-skeleton` | Slice 0, the walking skeleton, and the fixes of its first review |
| `04-audience`, `04b-audience` | Faster CI and the pull-request workflow, then slice 1, audience and UI foundation |
| `05-content`, `05b-content` | Slice 2, streamed and validated content |
| `05c-marketer-ux` | The screens rewritten for the marketer, after slice 2 |
| `06-eval`, `06b-eval` | Slice 3, the eval and the model choice |
| `07-approval` | Slice 4, review, edit and approve |
| `07b-marketing-copy` | Copy that reads like marketing, before slice 5 |
| `08-send` | Slice 5, the send with its failures and recovery (slice 6 merged in) |
| `09-dashboard` | Slice 7, the live dashboard |
| `09b-code-tour` | A read-only tour of the code before delivery; it changed no file |
| `10-delivery` | Slice 8, the delivery check |
| `10b-dev-tools` | The API document and the developer tools, after slice 8 |
| `11-bonus-schedule` | Bonus B-1, the scheduled send |
| `11b-copy-and-docs` | After B-1: UI copy without semicolons (FR-UI-03), the developer guide, the same clone on every OS (NFR-OPS-08), the docs checked against the code |
| `11c-demo-gif` | After 11b: the README demo GIF (D-30, NFR-OPS-09), and the macOS run in NFR-OPS-08 |

## The advisor
Besides the agents in `.claude/agents/`, the sessions ran with Claude Code's advisor: a
second model that the working agent consults, which sees the whole conversation and
answers with advice. The agent called it before it committed to an approach and before
it called a piece of work done. It was Fable 5.2 throughout, set in the user's own
Claude Code settings, not in this repository, so a clone does not get it. Each call
shows in the exports as "Advising using Fable 5.2", and its answer as "Advisor has
reviewed the conversation". The 20 sessions up to `11-bonus-schedule` hold 41 such
answers, in 19 of them. A few calls show their first line twice, or were interrupted,
so the answers are counted, not the first lines. `07-approval`'s export shows none:
most of that export was rendered from the raw transcript by a script (below).

Its advice reaches the agent alone, and the export's next lines show what the agent
did with it. Three examples:
- `03-skeleton.txt:5821`: right after an advisor review, the agent saw that its proof
  of gosec's SQL rules had used `database/sql`, while the project uses pgx. That led to
  the SQL guard test and to the slice-reviewer ([LOOKING-BACK](../docs/LOOKING-BACK.md)).
- `05-content.txt:6074`: before a push, it named failures `make verify` would hit once
  Docker was back, and the agent fixed them first.
- `05c-marketer-ux.txt:9440`: it found old wording that SPEC still held across a line
  break, a status line that changed height, and a weak test.

The independent reviews are the slice-reviewer's and the ux-reviewer's, each in a
fresh context, with their findings posted on the pull requests.

## 07-approval: rendered from the raw transcript

Claude Code compacted this session automatically while it sat idle near its end, and
`/export` keeps only what comes after a compaction, so the export held only the last
message. The part before the compaction was therefore rendered from the session's local
raw transcript by a script. A second `/export`, taken at the end of the session, follows
it from "Conversation compacted" and covers the rest.

- Only the user's messages, Claude's messages, and the tool calls with their results
  are taken. Meta records (API requests, session owner, bridge, permission mode and the
  like) and subagent internals are left out; a subagent appears as its call and its
  result, as in `/export`.
- Like `/export`, a tool result shows its first lines and the count of the rest.
- The layout follows `/export` but may not match it exactly: line wrapping, the
  labels of some tools, and how much of a result is shown can differ.
- The raw transcript itself is not in the repo.
