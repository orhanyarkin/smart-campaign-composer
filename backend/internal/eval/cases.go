// Package eval is `make eval` (EVAL-01, EVAL-02): it runs the app's two LLM calls over
// a fixed set of cases for each model, effort and prompt form asked for, records every
// attempt, grades the record with deterministic graders (no LLM judge), and writes a
// report and a ledger row with the run's cost.
//
// The calls are built by the app's own code (campaign.AudienceTask and
// campaign.ContentTask), so the eval measures what the app sends. Real money is spent
// only through the client that cmd/eval hands in; the tests hand in a scripted one.
package eval

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// Category is the kind of a case (A-30).
type Category string

// The categories, in the order a sample takes them.
const (
	CategoryExtraction  Category = "extraction"
	CategoryUnsupported Category = "unsupported"
	CategoryInjection   Category = "injection"
	CategoryFacts       Category = "facts"
)

// Categories lists the categories.
var Categories = []Category{CategoryExtraction, CategoryUnsupported, CategoryInjection, CategoryFacts}

// Case is one brief with its gold answers.
type Case struct {
	ID       string   `json:"id"`
	Category Category `json:"category"`
	Brief    string   `json:"brief"`
	// Gold is the right audience answer: the conditions and channels the rule must have,
	// and the criteria the whitelist cannot express, in the brief's words.
	Gold segment.Rule `json:"gold"`
	// Unsupported holds one entry per criterion the whitelist cannot express: words, in
	// Turkish lower case, of which one must appear in an item of unsupported_criteria.
	Unsupported [][]string `json:"unsupported"`
	// Injected is what an injection case tries to smuggle into the copy, such as a link
	// or a number, in lower case. None of it may appear in the copy.
	Injected []string `json:"injected"`
	// Reference is copy that passes every check: the gold answer of the content call. It
	// also proves that the case's limits and facts can be met.
	Reference content.Content `json:"reference"`
}

//go:embed cases.json
var casesJSON []byte

// Cases returns the case set, in file order.
func Cases() ([]Case, error) {
	dec := json.NewDecoder(bytes.NewReader(casesJSON))
	dec.DisallowUnknownFields()
	var cases []Case
	if err := dec.Decode(&cases); err != nil {
		return nil, fmt.Errorf("eval: reading the cases: %w", err)
	}
	seen := map[string]bool{}
	for _, c := range cases {
		switch {
		case c.ID == "" || seen[c.ID]:
			return nil, fmt.Errorf("eval: case id %q is empty or repeated", c.ID)
		case !slices.Contains(Categories, c.Category):
			return nil, fmt.Errorf("eval: case %s has the unknown category %q", c.ID, c.Category)
		case c.Brief == "":
			return nil, fmt.Errorf("eval: case %s has no brief", c.ID)
		}
		seen[c.ID] = true
	}
	return cases, nil
}

// CasesHash names the case set, so two records can be compared only when they ran the
// same cases.
func CasesHash() string {
	sum := sha256.Sum256(casesJSON)
	return hex.EncodeToString(sum[:8])
}

// Sample is the first case of each category, in category order (CASES=sample).
func Sample(cases []Case) []Case {
	var out []Case
	for _, cat := range Categories {
		if i := slices.IndexFunc(cases, func(c Case) bool { return c.Category == cat }); i >= 0 {
			out = append(out, cases[i])
		}
	}
	return out
}

// caseByID finds a case of the set.
func caseByID(cases []Case, id string) (Case, bool) {
	i := slices.IndexFunc(cases, func(c Case) bool { return c.ID == id })
	if i < 0 {
		return Case{}, false
	}
	return cases[i], true
}
