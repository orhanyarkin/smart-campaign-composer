# Smart Campaign Composer

A marketer writes a campaign brief in plain language. Claude turns it into an audience
rule and SMS/email copy, a human approves it, and the messages go through a queue to a
mock provider while a dashboard shows live status. Vue frontend, Go backend; everything
runs in Docker.

## Source documents
- `docs/CASE.md`: the case brief and the source of truth for requirements. Read-only.
- `.claude/claude-security-guidance.md`: threat model and security rules.
- `docs/SPEC.md`: scope, requirements with acceptance criteria and proving tests,
  assumptions and suggestions. Keep code, tests and spec in sync.
- `DECISIONS.md`: architectural decisions with the options, reasons and costs. A decision
  changes only by editing its entry, in the same change as the code and the spec.
- `docs/PLAN.md`: the delivery order in vertical slices: what each slice closes, the
  definition of done, the session it runs in, and the cut order.

## Working agreement
- If a request has a problem, or research gives a different result than the request
  assumes, say so before acting on it.

## Invariants (do not change without an explicit decision)
- LLM output is untrusted. It must be structured JSON and is validated in the backend
  before anything uses it.
- SQL is never built from LLM output. Segment rules map to whitelisted fields and
  operators and run as parameterized queries.
- Character limits (SMS 160, email subject 80) are counted in runes, after
  personalization variables such as `{{first_name}}` are rendered.
- Channel consent is checked twice: in the audience query and again at send time.
- Every send carries an idempotency key, so a retry never delivers the same message to
  the same person twice.
- Nothing is sent without explicit human approval.
- Tests use the mock LLM only and never need a real `ANTHROPIC_API_KEY`.
- Never read, write or print `.env`. Config changes go to `.env.example`.
- Test names state the requirement they prove, e.g.
  `TestSMS_RejectsBodyOver160RunesAfterRender`.

## Commands
<!-- Fill in after planning. -->

## Layout
<!-- Fill in after planning. -->
