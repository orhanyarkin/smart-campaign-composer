-- 0005 approval: the approval record, the frozen audience (the deliveries, which are
-- also the queue), the campaign's code, the edited mark, and the guard that keeps an
-- approved campaign as it was approved (FR-APR-01..05, FR-CNT-11, FR-CNT-15,
-- FR-CNT-16, D-05, D-06, D-07).

-- gen_random_bytes for the unsubscribe tokens (A-40). pgcrypto ships with Postgres.
CREATE EXTENSION IF NOT EXISTS pgcrypto;

ALTER TABLE campaigns
	-- The marketer edited the copy since it was generated (FR-CNT-11): the screen says
	-- so, and a new generation asks first (A-26). A new copy clears it.
	ADD COLUMN content_edited boolean NOT NULL DEFAULT false,
	-- The campaign's code (A-13), made at approval: the SMS short link /r/{code} and the
	-- campaign link's utm_campaign. NULL before approval.
	ADD COLUMN short_code text UNIQUE CHECK (short_code ~ '^[0-9A-Za-z]{8}$'),
	-- Where /r/{code} redirects: the full campaign URL with utm_medium=sms, built at
	-- approval from CAMPAIGN_BASE_URL (FR-CNT-16, NFR-SEC-05). Nothing in a request can
	-- change it.
	ADD COLUMN sms_target_url text;

ALTER TABLE campaigns
	ADD CONSTRAINT campaigns_edited_needs_content CHECK (content IS NOT NULL OR NOT content_edited),
	ADD CONSTRAINT campaigns_code_with_target CHECK ((short_code IS NULL) = (sms_target_url IS NULL)),
	-- An approved campaign has its copy and its code; the approval row has the rest.
	ADD CONSTRAINT campaigns_approved_complete CHECK (
		status NOT IN ('approved', 'sending', 'completed') OR (content IS NOT NULL AND short_code IS NOT NULL));

-- One approval per campaign (D-06). It keeps what was approved itself, not only its
-- hashes, so the sender renders exactly that (FR-APR-01). The counts of a channel that
-- was not selected are NULL.
CREATE TABLE approvals (
	id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	campaign_id   uuid NOT NULL UNIQUE REFERENCES campaigns (id) ON DELETE CASCADE,
	content       jsonb NOT NULL,
	content_hash  text NOT NULL CHECK (content_hash ~ '^[0-9a-f]{64}$'),
	rule          jsonb NOT NULL,
	rule_hash     text NOT NULL CHECK (rule_hash ~ '^[0-9a-f]{64}$'),
	channels      text[] NOT NULL
		CHECK (cardinality(channels) > 0 AND channels <@ ARRAY['sms', 'email']::text[]),
	-- What the marketer saw on the approval screen, and what the freeze found (FR-APR-05).
	preview_sms   integer CHECK (preview_sms >= 0),
	preview_email integer CHECK (preview_email >= 0),
	frozen_sms    integer CHECK (frozen_sms >= 0),
	frozen_email  integer CHECK (frozen_email >= 0),
	approved_at   timestamptz NOT NULL,
	CHECK (('sms' = ANY (channels)) = (preview_sms IS NOT NULL AND frozen_sms IS NOT NULL)),
	CHECK (('email' = ANY (channels)) = (preview_email IS NOT NULL AND frozen_email IS NOT NULL)),
	-- An empty frozen audience is refused (A-25).
	CHECK (coalesce(frozen_sms, 0) + coalesce(frozen_email, 0) > 0)
);

-- The frozen audience: one row per (campaign, user, channel), written by the approval
-- transaction only (FR-APR-02, FR-APR-04). Each row is a send unit and a queue job
-- (D-01). The reference to the approval is checked at commit, so the transaction can
-- write the deliveries first and the approval, with their counts, after them; a
-- delivery without an approval can never be committed.
CREATE TABLE deliveries (
	id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	campaign_id       uuid NOT NULL REFERENCES approvals (campaign_id) ON DELETE CASCADE
		DEFERRABLE INITIALLY DEFERRED,
	user_id           bigint NOT NULL REFERENCES users (id),
	channel           text NOT NULL CHECK (channel IN ('sms', 'email')),
	-- sha256(campaign_id|user_id|channel), hex (D-05): the same on every attempt.
	idempotency_key   text NOT NULL UNIQUE CHECK (idempotency_key ~ '^[0-9a-f]{64}$'),
	-- The email unsubscribe token (A-40): 128 random bits, base64url, 22 characters.
	unsubscribe_token text UNIQUE CHECK (unsubscribe_token ~ '^[A-Za-z0-9_-]{22}$'),
	-- SPEC §4.3. Slice 5 adds the lease, the attempts and the payload.
	status            text NOT NULL DEFAULT 'queued'
		CHECK (status IN ('queued', 'sending', 'accepted', 'failed', 'failed_validation', 'skipped_no_consent')),
	next_attempt_at   timestamptz NOT NULL,
	created_at        timestamptz NOT NULL,
	UNIQUE (campaign_id, user_id, channel),
	CHECK ((channel = 'email') = (unsubscribe_token IS NOT NULL))
);

-- What was approved cannot change (D-06, the user's rule of 2026-11-30). The API answers
-- 409 first; this is the guard behind it, so no later code can change an approved
-- campaign's brief, rule, copy or code, or take it back before approval.
CREATE FUNCTION campaigns_keep_approved() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	IF OLD.status IN ('approved', 'sending', 'completed') AND (
		NEW.status NOT IN ('approved', 'sending', 'completed')
		OR NEW.brief IS DISTINCT FROM OLD.brief
		OR NEW.brief_revision IS DISTINCT FROM OLD.brief_revision
		OR NEW.audience_rule IS DISTINCT FROM OLD.audience_rule
		OR NEW.requested_channels IS DISTINCT FROM OLD.requested_channels
		OR NEW.content IS DISTINCT FROM OLD.content
		OR NEW.content_hash IS DISTINCT FROM OLD.content_hash
		OR NEW.content_edited IS DISTINCT FROM OLD.content_edited
		OR NEW.short_code IS DISTINCT FROM OLD.short_code
		OR NEW.sms_target_url IS DISTINCT FROM OLD.sms_target_url) THEN
		RAISE EXCEPTION 'campaign % is approved; what was approved cannot change', OLD.id
			USING ERRCODE = 'integrity_constraint_violation';
	END IF;
	RETURN NEW;
END
$$;

CREATE TRIGGER campaigns_keep_approved BEFORE UPDATE ON campaigns
	FOR EACH ROW EXECUTE FUNCTION campaigns_keep_approved();

-- An approval is a record: it is written once and never changed.
CREATE FUNCTION approvals_are_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'approval % is final', OLD.id USING ERRCODE = 'integrity_constraint_violation';
END
$$;

CREATE TRIGGER approvals_are_final BEFORE UPDATE ON approvals
	FOR EACH ROW EXECUTE FUNCTION approvals_are_final();
