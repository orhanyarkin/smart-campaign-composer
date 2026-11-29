-- 0004 content: the validated copy of a campaign and the generation allowed to save it
-- (FR-CNT-01, FR-CNT-09, FR-CNT-12).

ALTER TABLE campaigns
	-- The last validated copy, {sms:{body}, email:{subject, body}}, or NULL.
	ADD COLUMN content jsonb,
	-- sha256 of the copy's canonical JSON, hex; approval and edits name it (FR-APR-01,
	-- FR-CNT-11).
	ADD COLUMN content_hash text,
	-- The run id of the newest content generation. Only that run may save its result, so
	-- a superseded or outdated run is discarded (FR-CNT-12). A new audience or brief
	-- clears it.
	ADD COLUMN content_generation_id uuid;

ALTER TABLE campaigns
	ADD CONSTRAINT campaigns_content_with_hash CHECK ((content IS NULL) = (content_hash IS NULL)),
	-- Content exists exactly from content_ready on: a new generation, a new audience and a
	-- brief edit all clear it, and approval keeps it.
	ADD CONSTRAINT campaigns_content_by_status CHECK ((status IN ('draft', 'audience_ready')) = (content IS NULL));
