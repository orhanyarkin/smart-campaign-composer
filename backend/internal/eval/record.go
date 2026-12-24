package eval

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
)

// The record of a run is JSON lines: one header, one line per call, and one end line
// (EVAL-01). The graders read only this record, so a run can be graded again, after a
// grader fix or a new check, without a call.

// Header is the first line: everything the graders need besides the calls.
type Header struct {
	Type      string           `json:"type"` // "run"
	Label     string           `json:"label"`
	Started   string           `json:"started"` // RFC 3339, UTC
	Options   Options          `json:"options"`
	CasesHash string           `json:"cases_hash"`
	Settings  content.Settings `json:"settings"`
	// LongestName is the name the worst-case render uses (the seed's longest, A-09).
	LongestName string   `json:"longest_name"`
	Cities      []string `json:"cities"`
	// Commit is the code the run was built from, with "-dirty" when backend/ had
	// changes not committed; Prefixes holds the fixed prompt each call and form sent, in
	// full, so a record says what was measured, whatever the code says later.
	Commit   string            `json:"commit"`
	Prefixes map[string]string `json:"prefixes"`
	// Schemas holds the structured-output schema each call sent, as sent.
	Schemas    map[string]json.RawMessage `json:"schemas"`
	Estimate   Estimate                   `json:"estimate"`
	MaxRetries int                        `json:"max_retries"`
	// Prices are the prices the run's cost was computed with.
	Prices map[string]Price `json:"prices"`
}

// Call is one stage: one case under one config, with every attempt it made.
type Call struct {
	Type     string              `json:"type"` // "call"
	Case     string              `json:"case"`
	Category Category            `json:"category"`
	Stage    llm.Stage           `json:"stage"`
	Model    string              `json:"model"`
	Effort   string              `json:"effort"`
	Form     prompts.ContentForm `json:"form,omitempty"`
	Repeat   int                 `json:"repeat"`
	Attempts []Attempt           `json:"attempts"`
	// Error is the controlled code of a stage that ended without a valid answer, or
	// ErrorStoppedAtCap; empty when the stage succeeded.
	Error string `json:"error,omitempty"`
	// StageMS is the time of the whole stage, every attempt included.
	StageMS int64 `json:"stage_ms"`
	// CostUSD is the stage's cost from usage, with lost usage at its ceiling.
	CostUSD float64 `json:"cost_usd"`
}

// ErrorStoppedAtCap marks a call that the cap stopped before or between its attempts.
// It is not graded.
const ErrorStoppedAtCap = "stopped_at_cap"

// Config returns the config the call ran under.
func (c Call) Config() Config {
	return Config{Stage: c.Stage, Model: c.Model, Effort: c.Effort, Form: c.Form}
}

// Attempt is one attempt of a call.
type Attempt struct {
	N       int    `json:"n"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason"`
	// Raw is the model text, "" when no answer came back.
	Raw        string    `json:"raw"`
	StopReason string    `json:"stop_reason,omitempty"`
	Usage      UsageJSON `json:"usage"`
	LatencyMS  int64     `json:"latency_ms"`
	// FirstDeltaMS is the time to the first text of the answer, for a streamed call that
	// got one.
	FirstDeltaMS *int64 `json:"first_delta_ms,omitempty"`
	// ServedModel is the model the API says answered.
	ServedModel string `json:"served_model,omitempty"`
	// LostUsage is an attempt that may have been billed but returned no usage; its cost
	// is its ceiling.
	LostUsage bool    `json:"lost_usage,omitempty"`
	CostUSD   float64 `json:"cost_usd"`
}

// UsageJSON is llm.Usage with the API's field names.
type UsageJSON struct {
	Input      int64 `json:"input_tokens"`
	CacheWrite int64 `json:"cache_creation_input_tokens"`
	CacheRead  int64 `json:"cache_read_input_tokens"`
	Output     int64 `json:"output_tokens"`
}

func usageJSON(u llm.Usage) UsageJSON {
	return UsageJSON{Input: u.InputTokens, CacheWrite: u.CacheCreationInputTokens, CacheRead: u.CacheReadInputTokens, Output: u.OutputTokens}
}

// Usage converts back.
func (u UsageJSON) Usage() llm.Usage {
	return llm.Usage{InputTokens: u.Input, CacheCreationInputTokens: u.CacheWrite, CacheReadInputTokens: u.CacheRead, OutputTokens: u.Output}
}

// End is the last line.
type End struct {
	Type     string  `json:"type"` // "end"
	Finished string  `json:"finished"`
	Partial  bool    `json:"partial"`
	SpentUSD float64 `json:"spent_usd"`
}

// Record is a whole run as read back.
type Record struct {
	Header Header
	Calls  []Call
	// End is nil for a run that never wrote its last line, such as one killed mid-run.
	End *End
	// Runs are the headers of the runs a pooled record was made of (Pool); empty for the
	// record of one run.
	Runs []Header
}

// Partial reports whether the run did not finish its plan.
func (r Record) Partial() bool { return r.End == nil || r.End.Partial }

// Spent is the run's cost from usage: the end line's, or the sum of the calls.
func (r Record) Spent() float64 {
	if r.End != nil {
		return r.End.SpentUSD
	}
	var total float64
	for _, c := range r.Calls {
		total += c.CostUSD
	}
	return total
}

// recordWriter writes the lines of a record and syncs each one, so a run that is
// killed keeps everything it paid for.
type recordWriter struct {
	f *os.File
}

func (w recordWriter) write(v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := w.f.Write(append(line, '\n')); err != nil {
		return err
	}
	return w.f.Sync()
}

// ReadRecord reads a record file.
func ReadRecord(path string) (Record, error) {
	f, err := os.Open(path) //nolint:gosec // G304: the path names a record the user asked to grade again
	if err != nil {
		return Record{}, err
	}
	defer func() { _ = f.Close() }()
	return readRecord(f)
}

func readRecord(r io.Reader) (Record, error) {
	var rec Record
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	n := 0
	for sc.Scan() {
		n++
		var kind struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(sc.Bytes(), &kind); err != nil {
			return Record{}, fmt.Errorf("eval: record line %d: %w", n, err)
		}
		var err error
		switch {
		case n == 1 && kind.Type != "run":
			return Record{}, errors.New("eval: the record does not start with its run line")
		case kind.Type == "run":
			err = json.Unmarshal(sc.Bytes(), &rec.Header)
		case kind.Type == "call":
			var c Call
			err = json.Unmarshal(sc.Bytes(), &c)
			rec.Calls = append(rec.Calls, c)
		case kind.Type == "end":
			rec.End = &End{}
			err = json.Unmarshal(sc.Bytes(), rec.End)
		default:
			err = fmt.Errorf("unknown line type %q", kind.Type)
		}
		if err != nil {
			return Record{}, fmt.Errorf("eval: record line %d: %w", n, err)
		}
	}
	if err := sc.Err(); err != nil {
		return Record{}, err
	}
	if n == 0 {
		return Record{}, errors.New("eval: the record is empty")
	}
	return rec, nil
}
