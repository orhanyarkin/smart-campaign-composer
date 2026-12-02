-- 0010 schedule: a send at a later time, and its cancel before it starts (B-1, D-29).

-- When the approved send starts. NULL is a send on approval. It is written with the
-- record, which is final (D-06), and the freeze copies it to every delivery's
-- next_attempt_at. The window is the API's (at least 5 minutes, at most 7 days after
-- the approval); this is the guard behind it.
ALTER TABLE approvals
	ADD COLUMN send_at timestamptz,
	ADD CONSTRAINT approvals_send_at_window CHECK (
		send_at IS NULL
		OR (send_at >= approved_at + interval '5 minutes' AND send_at <= approved_at + interval '7 days'));

-- A scheduled send cancelled before the worker took its first message (B-1). It is
-- final: the campaign keeps its approval, and none of its deliveries is ever sent.
ALTER TABLE campaigns DROP CONSTRAINT campaigns_status_check;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_status_check
	CHECK (status IN ('draft', 'audience_ready', 'content_ready', 'approved', 'sending', 'completed', 'cancelled'));

ALTER TABLE campaigns DROP CONSTRAINT campaigns_approved_complete;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_approved_complete CHECK (
	status NOT IN ('approved', 'sending', 'completed', 'cancelled') OR (content IS NOT NULL AND short_code IS NOT NULL));

ALTER TABLE deliveries DROP CONSTRAINT deliveries_status_check;
ALTER TABLE deliveries ADD CONSTRAINT deliveries_status_check
	CHECK (status IN ('queued', 'sending', 'accepted', 'failed', 'failed_validation', 'skipped_no_consent', 'unknown',
		'cancelled'));

-- What was approved cannot change (0005), now with the cancel: an approved campaign may
-- become cancelled only before its send started, and a cancelled one stays as it is.
CREATE OR REPLACE FUNCTION campaigns_keep_approved() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	IF OLD.status IN ('approved', 'sending', 'completed', 'cancelled') AND (
		NEW.status NOT IN ('approved', 'sending', 'completed', 'cancelled')
		OR (OLD.status = 'cancelled' AND NEW.status <> 'cancelled')
		OR (NEW.status = 'cancelled' AND OLD.status NOT IN ('approved', 'cancelled'))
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
