// Command eval is `make eval` (EVAL-01): it compares models and effort levels on the
// app's two LLM calls, within a cap, and writes a record, a report and a ledger row
// under eval/results. It calls the real Claude API, so it spends money: it runs only
// with a key and YES=1, and never in CI. `eval report -run <record>` grades a recorded
// run again without a call.
package main

import (
	"os"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/eval"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/anthropic"
)

func main() {
	os.Exit(eval.Main(os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr, newClient, clock.System{}))
}

// newClient is the app's Anthropic adapter, with the app's retries.
func newClient(cfg config.Eval) (llm.Streamer, error) {
	return anthropic.New(anthropic.Options{APIKey: cfg.AnthropicAPIKey, MaxRetries: cfg.MaxRetries, Clock: clock.System{}})
}
