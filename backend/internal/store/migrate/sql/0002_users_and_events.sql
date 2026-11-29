-- 0002 users and events: the audience the segment rules run on (FR-AUD, FR-SEED-01).
-- The seed job fills these tables (internal/seed); nothing else writes them in slice 1.

-- Canonical city names (A-10). The prompt lists them and a rule must use them exactly;
-- there is no case folding at query time.
CREATE TABLE cities (
	name text PRIMARY KEY CHECK (name <> '' AND name = btrim(name))
);

-- One row per marketing contact. No contact detail is stored twice, and "no phone" or
-- "no email" is NULL, never an empty string, so the contact-present filter is one test.
CREATE TABLE users (
	id            bigint PRIMARY KEY,
	-- May be empty or whitespace only (A-09): the renderer falls back to a default name.
	first_name    text NOT NULL,
	phone         text CHECK (phone IS NULL OR phone <> ''),
	email         text CHECK (email IS NULL OR email <> ''),
	city          text NOT NULL REFERENCES cities (name),
	birth_date    date NOT NULL,
	-- Channel consent. Code adds it to every audience query (FR-AUD-04) and checks it again
	-- at send time.
	sms_consent   boolean NOT NULL,
	email_consent boolean NOT NULL
);

CREATE INDEX users_city_idx ON users (city);

-- Behaviour events. The whitelist names the kinds a rule may use (FR-AUD-02).
CREATE TABLE user_events (
	id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	user_id     bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	kind        text NOT NULL CHECK (kind IN ('cart_add', 'purchase', 'product_view')),
	occurred_at timestamptz NOT NULL
);

-- The event conditions ask "does this user have N events of this kind in the window".
CREATE INDEX user_events_user_kind_time_idx ON user_events (user_id, kind, occurred_at);

-- One row once the seed has loaded. anchor is the "now" the event times are relative to:
-- every start shifts the events by (now - anchor) and moves the anchor (FR-SEED-01).
CREATE TABLE seed_state (
	singleton  boolean PRIMARY KEY DEFAULT true CHECK (singleton),
	rng_seed   bigint NOT NULL,
	user_count integer NOT NULL CHECK (user_count >= 0),
	anchor     timestamptz NOT NULL
);
