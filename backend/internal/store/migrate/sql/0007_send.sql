-- 0007 send: what the worker keeps on each delivery while it sends it, and the pause of
-- each channel (FR-SND-01..09, D-01, D-05, D-24).

ALTER TABLE deliveries
	-- The lease (D-01, A-19). Every claim sets a new token and an expiry; a write that
	-- names another token is refused, so a worker whose lease ran out cannot record a
	-- result over the next holder's (FR-SND-01).
	ADD COLUMN lease_token uuid,
	ADD COLUMN lease_until timestamptz,
	-- Claims that were not handed back unsent: every provider call, and every lease that
	-- ran out (A-19). rate_limited counts the 429s among them, which have a cap of their
	-- own (FR-SND-06).
	ADD COLUMN attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
	ADD COLUMN rate_limited integer NOT NULL DEFAULT 0 CHECK (rate_limited >= 0 AND rate_limited <= attempts),
	-- The request body as it goes out, stored at the first attempt and sent unchanged by
	-- every retry (FR-SND-03, A-17). It holds the recipient's address and name, so it is
	-- never logged.
	ADD COLUMN payload jsonb,
	-- How many parts the SMS goes out as, counted on the text in payload (FR-SND-05).
	ADD COLUMN sms_parts smallint CHECK (sms_parts >= 1),
	-- Why the last attempt did not end accepted, for the operator. It never holds the
	-- recipient's data.
	ADD COLUMN last_error text,
	-- What the provider calls the message, and when it accepted it.
	ADD COLUMN provider_message_id text,
	ADD COLUMN accepted_at timestamptz,
	ADD COLUMN updated_at timestamptz;

ALTER TABLE deliveries
	ADD CONSTRAINT deliveries_lease_while_sending
		CHECK ((status = 'sending') = (lease_token IS NOT NULL AND lease_until IS NOT NULL)),
	ADD CONSTRAINT deliveries_accepted_complete
		CHECK ((status = 'accepted') = (accepted_at IS NOT NULL) AND (status <> 'accepted' OR payload IS NOT NULL)),
	ADD CONSTRAINT deliveries_sms_parts_with_payload
		CHECK (CASE WHEN channel = 'sms' THEN (payload IS NULL) = (sms_parts IS NULL) ELSE sms_parts IS NULL END);

-- The claim takes the due rows of one channel in order (FR-SND-01), and takes back the
-- rows whose lease ran out.
CREATE INDEX deliveries_due_idx ON deliveries (channel, next_attempt_at, id) WHERE status = 'queued';
CREATE INDEX deliveries_leased_idx ON deliveries (channel, lease_until) WHERE status = 'sending';
-- The completion check and the counts per campaign (FR-SND-09).
CREATE INDEX deliveries_campaign_status_idx ON deliveries (campaign_id, status);

-- The pause of each channel after a 429 (FR-SND-07): the worker writes it, and the
-- dashboard reads it (FR-OBS-01, slice 7).
CREATE TABLE channel_state (
	channel      text PRIMARY KEY CHECK (channel IN ('sms', 'email')),
	paused_until timestamptz,
	updated_at   timestamptz NOT NULL
);
