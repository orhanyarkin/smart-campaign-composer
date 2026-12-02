// Package sendtest builds approved campaigns for the tests of the send path (queue,
// sender, worker). The deliveries come from the real approval, so these tests never
// write a delivery the approval did not (FR-APR-04).
package sendtest

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
)

// Settings are the content defaults of the configuration (A-13, A-39).
var Settings = content.Settings{
	Footer:          content.Footer{SMS: config.DefaultSMSFooter, Email: config.DefaultEmailFooter, Sender: config.DefaultSenderName},
	PublicBaseURL:   "http://localhost:8080",
	CampaignBaseURL: "https://shop.example.com",
}

// Copy is short copy that passes every check with any seed name.
var Copy = content.Content{
	SMS:   content.SMS{Body: "{{first_name}}, sepetin seni bekliyor. Hemen al: {{campaign_url}}"},
	Email: content.Email{Subject: "{{first_name}}, sepetin seni bekliyor", Body: "{{first_name}}, sepetindekiler seni bekliyor. Hemen al: {{campaign_url}}"},
}

// cityRule takes every user in İstanbul.
const cityRule = `{"version":1,"conditions":[{"field":"city","op":"in","values":["İstanbul"]}],"requested_channels":[],"unsupported_criteria":[]}`

const (
	insertCitySQL  = "INSERT INTO cities (name) VALUES ('İstanbul') ON CONFLICT DO NOTHING"
	insertUsersSQL = "INSERT INTO users (id, first_name, phone, email, city, birth_date, sms_consent, email_consent) " +
		"SELECT g, $3, '+90555' || lpad(g::text, 7, '0'), 'user' || g || '@example.com', 'İstanbul', '1990-01-01', true, true " +
		"FROM generate_series($1::bigint, $2::bigint) AS g"
	insertCampaignSQL = "INSERT INTO campaigns (idempotency_key, brief, status, audience_rule, content, content_hash, created_at, updated_at) " +
		"VALUES (gen_random_uuid()::text, 'Test brief', 'content_ready', $1, $2, $3, $4, $4) RETURNING id::text"
)

// Users adds users first..last in İstanbul with both consents, a phone and an email,
// all named name.
func Users(t testing.TB, pool *pgxpool.Pool, first, last int64, name string) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, insertCitySQL); err != nil {
		t.Fatalf("sendtest: city: %v", err)
	}
	if _, err := pool.Exec(ctx, insertUsersSQL, first, last, name); err != nil {
		t.Fatalf("sendtest: users: %v", err)
	}
}

// Approve makes a campaign with copy c whose rule takes every user in İstanbul, and
// approves it for channels through the real approval at clk's time. It returns the
// campaign id and the frozen counts.
func Approve(t testing.TB, pool *pgxpool.Pool, clk clock.Clock, c content.Content, channels ...string) (string, campaign.ChannelCounts) {
	t.Helper()
	return approve(t, pool, clk, c, nil, channels)
}

// ApproveAt is Approve for a send scheduled at sendAt (B-1): the approval's own time
// is clk's, and sendAt must be inside the window from it.
func ApproveAt(t testing.TB, pool *pgxpool.Pool, clk clock.Clock, c content.Content, sendAt time.Time, channels ...string) (string, campaign.ChannelCounts) {
	t.Helper()
	return approve(t, pool, clk, c, &sendAt, channels)
}

func approve(t testing.TB, pool *pgxpool.Pool, clk clock.Clock, c content.Content, sendAt *time.Time, channels []string) (string, campaign.ChannelCounts) {
	t.Helper()
	ctx := context.Background()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var id string
	if err := pool.QueryRow(ctx, insertCampaignSQL, cityRule, raw, content.Hash(c), clk.Now()).Scan(&id); err != nil {
		t.Fatalf("sendtest: campaign: %v", err)
	}
	// The marketer saw at least as many as the freeze finds (FR-APR-05).
	seen := 1 << 30
	req := campaign.ApproveRequest{ContentHash: content.Hash(c), Channels: channels}
	if sendAt != nil {
		// The approval reads the wall time in its zone, UTC here.
		at := sendAt.UTC().Format(campaign.SendAtLayout)
		req.SendAt = &at
	}
	for _, ch := range channels {
		switch ch {
		case "sms":
			req.PreviewCounts.SMS = &seen
		case "email":
			req.PreviewCounts.Email = &seen
		default:
			t.Fatalf("sendtest: unknown channel %q", ch)
		}
	}
	approvals := &campaign.Approvals{DB: pool, Clock: clk, Settings: Settings, Zone: time.UTC}
	a, _, err := approvals.Approve(ctx, id, req)
	if err != nil {
		t.Fatalf("sendtest: approve: %v", err)
	}
	return id, a.Frozen
}
