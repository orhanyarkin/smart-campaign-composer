package httpapi_test

// The copy check of FR-UI-03 on the backend: the Turkish messages the api sends, which
// the screen shows when it has no words of its own for a code, have no semicolon inside
// a sentence (the user's rule of 2026-12-02, ui-taste "Don't"). It reads every non-test
// .go file of the module, so a new package is checked without a change here.
//
// A string counts as copy when it has a Turkish letter inside a word ("değişti", not the
// lone "â, î" an English message may name). A "; " on its own is a separator that joins
// copy, so it counts too. Left out, each for its reason: the packages and files in
// noCopy. A new file is checked unless it is listed there.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// noCopy are the packages and files whose strings never reach the marketer or a
// recipient. In internal/content only the files that write the repair notes are left
// out: its footer and render text reach the recipient, so they are checked (the
// slice-reviewer's m6, 11b).
var noCopy = map[string]string{
	"internal/content/characters.go": repairNotes,
	"internal/content/facts.go":      repairNotes,
	"internal/content/limits.go":     repairNotes,
	"internal/content/links.go":      repairNotes,
	"internal/content/schema.go":     repairNotes,
	"internal/content/template.go":   repairNotes,
	"internal/llm/prompts":           "the prompts are written for the model",
	"internal/eval":                  "the eval's report is English, for the developer",
}

const repairNotes = "the repair notes go to the model and never reach the screen (D-21)"

var (
	turkishLetter = regexp.MustCompile(`\pL[çğıöşüÇĞİÖŞÜâîû]|[çğıöşüÇĞİÖŞÜâîû]\pL`)
	semicolonText = regexp.MustCompile(`;\s`)
	separator     = regexp.MustCompile(`^\s*;\s+$`)
)

// breaksCopyRule says whether a string is Turkish copy with a semicolon before more
// text, or a separator made of one.
func breaksCopyRule(s string) bool {
	return separator.MatchString(s) || (turkishLetter.MatchString(s) && semicolonText.MatchString(s))
}

// copyFindings lists the string literals of a file that break the rule, as
// "file:line: text".
func copyFindings(fset *token.FileSet, file *ast.File) []string {
	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(lit.Value)
		if err == nil && breaksCopyRule(s) {
			out = append(out, fset.Position(lit.Pos()).String()+": "+s)
		}
		return true
	})
	return out
}

// moduleDir is the directory of go.mod above the test.
func moduleDir(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getting the working directory: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod in any directory above the test")
		}
		dir = parent
	}
}

// Covers: FR-UI-03
func TestCopy_APIMessagesHaveNoSemicolonInsideASentence(t *testing.T) {
	// The check itself: it finds Turkish copy with a semicolon and a separator, and
	// leaves English, comments and a semicolon with nothing after it alone.
	const sample = `package sample

// A comment may say kişi; onay.
func write() {
	_ = "Mesajlar kurallara uymuyor; hiçbir şey kaydedilmedi."
	_ = strings.Join(parts, "; ")
	_ = "the lock is taken; standing by"
	_ = "it goes out as Unicode; write â, î and û as a, i and u"
	_ = "Kitle hazır. Onaylayın."
	_ = "Örnek;"
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", sample, 0)
	if err != nil {
		t.Fatalf("parsing the sample: %v", err)
	}
	got := copyFindings(fset, file)
	want := []string{
		"sample.go:5:6: Mesajlar kurallara uymuyor; hiçbir şey kaydedilmedi.",
		"sample.go:6:26: ; ",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("on the sample the check found\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	root := moduleDir(t)
	fsys := os.DirFS(root)
	fset = token.NewFileSet()
	var findings []string
	seen := map[string]bool{}
	err = fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if _, skip := noCopy[name]; skip || d.Name() == "testdata" || d.Name() == "vendor" {
				return fs.SkipDir
			}
			return nil
		}
		if _, skip := noCopy[name]; skip || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		src, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			return err
		}
		seen[path.Dir(name)] = true
		findings = append(findings, copyFindings(fset, file)...)
		return nil
	})
	if err != nil {
		t.Fatalf("reading the module: %v", err)
	}
	// The check must really see the packages that write the messages.
	for _, dir := range []string{"internal/campaign", "internal/httpapi", "internal/segment", "internal/content"} {
		if !seen[dir] {
			t.Errorf("the check did not read %s", dir)
		}
	}
	// A file or package left out that no longer exists is a stale entry.
	for name := range noCopy {
		if _, err := fs.Stat(fsys, name); err != nil {
			t.Errorf("noCopy lists %s, which is not in the module: %v", name, err)
		}
	}
	for _, f := range findings {
		t.Errorf("a semicolon inside a sentence of copy: %s", f)
	}
}
