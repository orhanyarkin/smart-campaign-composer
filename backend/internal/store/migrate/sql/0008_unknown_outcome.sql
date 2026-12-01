-- 0008 a delivery whose outcome stayed unknown (FR-SND-06, D-05; the user's decision on
-- the slice-reviewer's findings 1 and 4, 2026-12-01).
--
-- When the last allowed attempt ends without an answer (a timeout, a dropped connection,
-- a worker that died before it recorded the answer), the provider may have taken the
-- message. The sender makes one confirming call with the same key and payload; if that
-- too ends without an answer, the delivery ends 'unknown', never 'failed', since it may
-- have gone out.

ALTER TABLE deliveries DROP CONSTRAINT deliveries_status_check;
ALTER TABLE deliveries ADD CONSTRAINT deliveries_status_check
	CHECK (status IN ('queued', 'sending', 'accepted', 'failed', 'failed_validation', 'skipped_no_consent', 'unknown'));

-- The outcome of the latest attempt is unknown: set when an attempt starts, and kept
-- only when it ends without an answer. A delivery reclaimed after its lease ran out
-- finds it set, since its worker never recorded the answer.
ALTER TABLE deliveries ADD COLUMN outcome_unknown boolean NOT NULL DEFAULT false;
