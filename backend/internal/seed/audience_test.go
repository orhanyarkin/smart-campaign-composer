package seed_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

// sampleBrief is the rule for the CASE sample brief (§4.4): İstanbul, a cart add in the
// last 30 days, and no purchase in the last 30 days.
func sampleBrief(t *testing.T) segment.Rule {
	t.Helper()
	r, err := segment.Decode([]byte(`{
  "version": 1,
  "conditions": [
    {"field": "city", "op": "in", "values": ["İstanbul"]},
    {"field": "cart_add", "op": "at_least", "count": 1, "within_days": 30},
    {"field": "purchase", "op": "none", "within_days": 30}
  ],
  "requested_channels": [],
  "unsupported_criteria": []
}`))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	return r
}

func audience(t *testing.T, pool *pgxpool.Pool, now time.Time) segment.Counts {
	t.Helper()
	c, err := segment.CountAudience(t.Context(), pool, sampleBrief(t), now)
	if err != nil {
		t.Fatalf("CountAudience: %v", err)
	}
	return c
}

// Covers: FR-SEED-01
func TestSeed_SampleBriefAudienceNonEmptyForAnyNow(t *testing.T) {
	var first segment.Counts
	for i, now := range []time.Time{
		testNow,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2031, 7, 15, 23, 59, 59, 999999999, time.UTC),
		time.Date(2027, 3, 28, 1, 30, 0, 0, time.FixedZone("TRT", 3*3600)),
	} {
		pool, _ := pgtest.NewDatabase(t)
		load(t, pool, now)
		got := audience(t, pool, now)
		// A-09: about 200-400 per channel.
		if got.SMS < 200 || got.SMS > 400 || got.Email < 200 || got.Email > 400 {
			t.Errorf("now %v: sample audience %+v, want 200-400 per channel", now, got)
		}
		// Times are relative to now, so the audience is the same whenever the seed ran.
		if i == 0 {
			first = got
		} else if got != first {
			t.Errorf("now %v: sample audience %+v, want %+v as at %v", now, got, first, testNow)
		}
	}
}

// Covers: FR-SEED-01
func TestSeed_ReanchorKeepsSampleAudienceForOldVolume(t *testing.T) {
	pool, _ := pgtest.NewDatabase(t)
	load(t, pool, testNow)
	fresh := audience(t, pool, testNow)

	// Forty-five days later the volume is old: without a re-anchor, the window has moved
	// past every recent cart add.
	later := testNow.Add(45 * 24 * time.Hour)
	if got := audience(t, pool, later); got.SMS != 0 || got.Email != 0 {
		t.Fatalf("45 days later without a re-anchor: %+v, want 0 (the events did not age)", got)
	}

	// The next start re-anchors, and the sample audience is back as it was.
	if res := load(t, pool, later); res.Loaded {
		t.Fatalf("second Load = %+v, want a re-anchor", res)
	}
	if got := audience(t, pool, later); got != fresh {
		t.Errorf("after the re-anchor: %+v, want %+v", got, fresh)
	}
}
