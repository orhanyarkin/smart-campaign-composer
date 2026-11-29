-- 0003 campaigns and generations: the brief, its audience rule, and every LLM attempt
-- (FR-BRF-01, FR-BRF-02, FR-AUD-05, FR-AUD-10, FR-CNT-08).

CREATE TABLE campaigns (
	id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	-- The Idempotency-Key of the create request (A-37): a repeat with the same key
	-- returns this campaign instead of making another (FR-BRF-01).
	idempotency_key    text NOT NULL UNIQUE CHECK (idempotency_key <> ''),
	brief              text NOT NULL CHECK (brief <> ''),
	status             text NOT NULL DEFAULT 'draft'
		CHECK (status IN ('draft', 'audience_ready', 'content_ready', 'approved', 'sending', 'completed')),
	-- Bumped by every brief edit. A generation that started before an edit must not save
	-- its result over the new brief.
	brief_revision     integer NOT NULL DEFAULT 1,
	-- The last validated audience rule, as the LLM returned it (D-02), or NULL. A rule
	-- with unsupported criteria is kept for display while the campaign stays draft
	-- (FR-AUD-05).
	audience_rule      jsonb,
	-- The channels the brief asked for, the approval screen's default (FR-AUD-10).
	requested_channels text[] NOT NULL DEFAULT '{}'
		CHECK (requested_channels <@ ARRAY['sms', 'email']::text[]),
	created_at         timestamptz NOT NULL,
	updated_at         timestamptz NOT NULL,
	-- Only a draft may lack a usable rule.
	CHECK (status = 'draft' OR audience_rule IS NOT NULL)
);

-- One row per LLM attempt (FR-CNT-08). The raw model output lives here and nowhere
-- else: not in a log line, not in a metric.
CREATE TABLE generations (
	id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	campaign_id     uuid NOT NULL REFERENCES campaigns (id) ON DELETE CASCADE,
	-- All attempts of one stage run share a run id.
	run_id          uuid NOT NULL,
	stage           text NOT NULL CHECK (stage IN ('audience', 'content')),
	attempt         smallint NOT NULL CHECK (attempt BETWEEN 1 AND 3),
	outcome         text NOT NULL,
	reason          text NOT NULL,
	raw_output      text NOT NULL,
	stop_reason     text NOT NULL,
	-- The validator's field errors, [{"field": ..., "message": ...}].
	errors          jsonb NOT NULL DEFAULT '[]',
	input_tokens    bigint NOT NULL DEFAULT 0,
	cache_read_tokens     bigint NOT NULL DEFAULT 0,
	cache_creation_tokens bigint NOT NULL DEFAULT 0,
	output_tokens   bigint NOT NULL DEFAULT 0,
	latency_ms      bigint NOT NULL,
	budget_ms       bigint NOT NULL,
	created_at      timestamptz NOT NULL,
	UNIQUE (run_id, attempt)
);

CREATE INDEX generations_campaign_idx ON generations (campaign_id, created_at);
