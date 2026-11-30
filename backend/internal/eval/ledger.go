package eval

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"maps"
	"os"
	"slices"
	"strings"
)

// ledgerHead starts eval/results/ledger.md. Each run appends one row with its cost
// computed from usage; the Console column is for the amount the Console shows, which
// the user reads and adds (EVAL-01, the user's request: every run's real cost is
// written down).
const ledgerHead = `# Eval ledger

One row per run of ` + "`make eval`" + `. "Computed" is from each answer's usage and the
price file; the Console shows the bill, and its column is filled in by hand.

| Date | Run | Variables | Calls | Expected | Worst-case bound | Computed | Partial | Console |
|---|---|---|---|---|---|---|---|---|
`

// AppendLedger adds the run's row to the ledger, creating it when it does not exist.
func AppendLedger(path string, rec Record, report string) error {
	h := rec.Header
	o := h.Options
	vars := fmt.Sprintf("`MODELS=%q EFFORTS=%q CASES=%s CALLS=%q SMS_PROMPT=%q EVAL_MAX_USD=%g`",
		strings.Join(o.Models, " "), strings.Join(o.Efforts, " "), o.Cases, joinStages(o.Calls), joinForms2(o.Forms), o.MaxUSD)
	row := fmt.Sprintf("| %s | [%s](%s) | %s | %d of %d | $%.2f | $%.2f | $%.4f | %s | - |\n",
		dateOf(h.Started), h.Label, report, vars, len(rec.Calls), h.Estimate.Calls, h.Estimate.Expected, h.Estimate.Worst,
		rec.Spent(), yesNo(rec.Partial()))

	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640) //nolint:gosec // G304: the ledger in the results directory
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		row = ledgerHead + row
	}
	_, err = f.WriteString(row)
	return errors.Join(err, f.Sync())
}

func dateOf(rfc3339 string) string {
	if len(rfc3339) >= 10 {
		return rfc3339[:10]
	}
	return rfc3339
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

func mapKeys[K cmp.Ordered, V any](m map[K]V) iter.Seq[K] { return maps.Keys(m) }

func jsonValid(s string) bool { return json.Valid([]byte(s)) }
