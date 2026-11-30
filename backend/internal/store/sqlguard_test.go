package store_test

// The SQL guard of NFR-SEC-06 and D-13. gosec does not look at pgx calls, so this file
// reads the backend's Go source and checks that the SQL text handed to pgx is constant.
//
// The guard is syntactic: it parses with go/parser and does not resolve types. A call
// is "a pgx call that takes SQL" when it is a method call named Query, QueryRow or Exec
// with at least two arguments (the SQL is the second, after the context), or Queue with
// at least one argument (the SQL is the first). A method of another type with one of
// those names must follow the same rule. A call through our own wrapper, or through a
// method value, is not seen (D-13 lists this cost).

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// pgtestPackage is the one package where pgx.Identifier{...}.Sanitize() counts as a
// constant: its helper has to put a generated database name into CREATE DATABASE, and
// Postgres takes no bound parameter there.
const pgtestPackage = "internal/store/pgtest"

// allowedNonConstantSQL lists the functions that may pass SQL text that is not
// constant, keyed by "<package path relative to the module root>.<function name>". A
// method is keyed by its bare name, so a same-named function of the same package is
// excepted too.
//
// Adding an entry needs a change to NFR-SEC-06 and to D-13 in the same commit.
var allowedNonConstantSQL = map[string]bool{
	// Runs one migration file embedded in the binary.
	"internal/store/migrate.applyOne": true,
	// Runs a compiled audience rule: SQL from the segment compiler's constant fragments,
	// every value bound (FR-AUD-03).
	"internal/segment.CountAudience": true,
	// Freezes a compiled audience rule into the deliveries at approval: the same
	// fragments and channel filters inside a constant insert, every value bound
	// (FR-APR-02, the user's decision 4A).
	"internal/segment.FreezeAudience": true,
}

// sqlViolations returns one message for every pgx call in pkgs whose SQL text is not
// constant, outside the functions in allowed. pkgs maps a package path to its parsed
// non-test files. A message reads "path/file.go:line: conn.Exec takes SQL that is not a
// constant (reason)", with the line of the part of the SQL that is not constant.
func sqlViolations(fset *token.FileSet, pkgs map[string][]*ast.File, allowed map[string]bool) []string {
	var out []string
	for _, pkgPath := range slices.Sorted(maps.Keys(pkgs)) {
		files := pkgs[pkgPath]
		consts := packageConstants(files)
		for _, file := range files {
			for _, decl := range file.Decls {
				// A listed function is skipped whole, with the closures inside it.
				if fn, ok := decl.(*ast.FuncDecl); ok && allowed[pkgPath+"."+fn.Name.Name] {
					continue
				}
				ast.Walk(&walker{fset: fset, pkgPath: pkgPath, consts: consts, out: &out}, decl)
			}
		}
	}
	return out
}

// scope holds the names declared in one block, and points to the block around it. A
// name maps to true when it was declared as a constant, and to false for a variable,
// a parameter or a result.
type scope struct {
	parent *scope
	names  map[string]bool
}

// isConstant reports whether name is a constant as seen from s. The innermost
// declaration decides, so a local variable or parameter hides a package constant of
// the same name. With no local declaration, only a package-level constant counts. The
// parser's own name resolution (ast.Ident.Obj) is deprecated and works inside one file
// only, so the guard tracks the declarations itself. A nil scope is the package level.
func (s *scope) isConstant(name string, pkgConsts map[string]bool) bool {
	for ; s != nil; s = s.parent {
		if isConst, ok := s.names[name]; ok {
			return isConst
		}
	}
	return pkgConsts[name]
}

// walker is an ast.Visitor that reads one declaration in source order. It keeps the
// local declarations seen so far, so a name is local from its declaration to the end of
// its block, and checks the SQL argument of every pgx call it passes.
type walker struct {
	fset    *token.FileSet
	pkgPath string
	consts  map[string]bool // the package-level constants of the whole package
	scope   *scope          // the innermost block; nil outside any function
	out     *[]string       // the violations found
}

// child returns a walker for a block inside this one. ast.Walk hands it to the
// children of the node, and goes on with this walker for the next sibling, so a
// block's declarations end with the block.
func (w *walker) child() *walker {
	inner := *w
	inner.scope = &scope{parent: w.scope, names: map[string]bool{}}
	return &inner
}

func (w *walker) Visit(n ast.Node) ast.Visitor {
	switch n := n.(type) {
	case *ast.FuncDecl:
		inner := w.child()
		inner.declareFields(n.Recv, n.Type.Params, n.Type.Results)
		return inner
	case *ast.FuncLit:
		inner := w.child()
		inner.declareFields(n.Type.Params, n.Type.Results)
		return inner
	case *ast.RangeStmt:
		inner := w.child()
		if n.Tok == token.DEFINE {
			inner.declareVariable(n.Key)
			inner.declareVariable(n.Value)
		}
		return inner
	case *ast.BlockStmt, *ast.IfStmt, *ast.ForStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt,
		*ast.CaseClause, *ast.CommClause:
		return w.child() // each of these opens a block in Go
	case *ast.AssignStmt: // also the "v := x.(type)" of a type switch
		if n.Tok == token.DEFINE {
			for _, lhs := range n.Lhs {
				w.declareVariable(lhs)
			}
		}
	case *ast.DeclStmt:
		if gen, ok := n.Decl.(*ast.GenDecl); ok && (gen.Tok == token.CONST || gen.Tok == token.VAR) {
			for _, spec := range gen.Specs {
				for _, name := range spec.(*ast.ValueSpec).Names { // const and var hold value specs only
					w.scope.names[name.Name] = gen.Tok == token.CONST
				}
			}
		}
	case *ast.CallExpr:
		w.check(n)
	}
	return w
}

// declareVariable records the name in e, if e is a name, as a variable of this block.
func (w *walker) declareVariable(e ast.Expr) {
	if id, ok := e.(*ast.Ident); ok {
		w.scope.names[id.Name] = false
	}
}

// declareFields records the names of parameters, results or a receiver (any of the
// lists can be nil) as variables of this block.
func (w *walker) declareFields(lists ...*ast.FieldList) {
	for _, list := range lists {
		if list == nil {
			continue
		}
		for _, field := range list.List {
			for _, name := range field.Names {
				w.scope.names[name.Name] = false
			}
		}
	}
}

// check reports the call when it is a pgx call whose SQL text is not constant. The
// report names the line of the part that is not constant, which is the line to fix when
// a long concatenation spans several lines.
func (w *walker) check(call *ast.CallExpr) {
	sql := sqlArgument(call)
	if sql == nil {
		return
	}
	if bad, reason := w.nonConstant(sql); bad != nil {
		pos := w.fset.Position(bad.Pos())
		*w.out = append(*w.out, pos.Filename+":"+strconv.Itoa(pos.Line)+": "+
			source(w.fset, call.Fun)+" takes SQL that is not a constant ("+reason+")")
	}
}

// sqlArgument returns the SQL text argument of a pgx call, or nil when call is not one.
func sqlArgument(call *ast.CallExpr) ast.Expr {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	switch sel.Sel.Name {
	case "Query", "QueryRow", "Exec":
		if len(call.Args) >= 2 {
			return call.Args[1]
		}
	case "Queue": // pgx.Batch has no context argument
		if len(call.Args) >= 1 {
			return call.Args[0]
		}
	}
	return nil
}

// nonConstant returns the first part of e that is not allowed in SQL text, with the
// reason, or nil when e is a string literal, a constant, parentheses and "+" of those
// (and a direct pgx.Identifier{...}.Sanitize() call in the pgtest package).
func (w *walker) nonConstant(e ast.Expr) (ast.Expr, string) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			return nil, ""
		}
	case *ast.ParenExpr:
		return w.nonConstant(x.X)
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			if bad, reason := w.nonConstant(x.X); bad != nil {
				return bad, reason
			}
			return w.nonConstant(x.Y)
		}
	case *ast.Ident:
		if w.scope.isConstant(x.Name, w.consts) {
			return nil, ""
		}
		return x, x.Name + " is not a constant"
	case *ast.CallExpr:
		if !isQuotedIdentifier(x) {
			return x, "the result of a function call"
		}
		if w.pkgPath != pgtestPackage {
			return x, "pgx.Identifier{...}.Sanitize() is accepted only in " + pgtestPackage
		}
		return nil, ""
	}
	// Anything else: a selector such as m.SQL, an index, a conversion, a "-" ...
	return e, "not a string literal, a constant or a concatenation of those"
}

// packageConstants returns the names of the package-level constants of all the files of
// one package, so a constant declared in another file counts.
func packageConstants(files []*ast.File) map[string]bool {
	consts := map[string]bool{}
	for _, file := range files {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				for _, name := range spec.(*ast.ValueSpec).Names { // a const declaration holds value specs only
					consts[name.Name] = true
				}
			}
		}
	}
	return consts
}

// isQuotedIdentifier reports whether e is exactly pgx.Identifier{...}.Sanitize(), which
// double-quotes an identifier and escapes its quotes. A Sanitize result that went
// through a variable first is not this form: that is SQL from a variable.
func isQuotedIdentifier(e *ast.CallExpr) bool {
	if len(e.Args) != 0 {
		return false
	}
	method, ok := e.Fun.(*ast.SelectorExpr)
	if !ok || method.Sel.Name != "Sanitize" {
		return false
	}
	lit, ok := method.X.(*ast.CompositeLit)
	if !ok {
		return false
	}
	typ, ok := lit.Type.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := typ.X.(*ast.Ident)
	return ok && pkg.Name == "pgx" && typ.Sel.Name == "Identifier"
}

// source prints an expression as Go source, for a message.
func source(fset *token.FileSet, e ast.Expr) string {
	var b strings.Builder
	_ = printer.Fprint(&b, fset, e) // a strings.Builder never fails to write
	return b.String()
}

// declaredFunctions returns the "<package path>.<function name>" key of every function
// and method in pkgs.
func declaredFunctions(pkgs map[string][]*ast.File) map[string]bool {
	keys := map[string]bool{}
	for pkgPath, files := range pkgs {
		for _, file := range files {
			for _, decl := range file.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok {
					keys[pkgPath+"."+fn.Name.Name] = true
				}
			}
		}
	}
	return keys
}

// moduleRoot finds the directory of go.mod above the test's working directory.
func moduleRoot(t *testing.T) string {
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

// parseModule parses every non-test .go file of the module, except under testdata and
// vendor. The files are named by their path from the module root, and grouped by the
// directory they are in (the package path).
func parseModule(t *testing.T) (*token.FileSet, map[string][]*ast.File) {
	t.Helper()
	root := os.DirFS(moduleRoot(t))
	fset := token.NewFileSet()
	pkgs := map[string][]*ast.File{}
	err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" || d.Name() == "vendor" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		src, err := fs.ReadFile(root, name)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			return err
		}
		pkgs[path.Dir(name)] = append(pkgs[path.Dir(name)], file)
		return nil
	})
	if err != nil {
		t.Fatalf("parsing the module: %v", err)
	}
	if len(pkgs) == 0 {
		t.Fatal("the walk found no Go files, so the guard would pass for nothing")
	}
	return fset, pkgs
}

// fixture is one Go source file of a fake package, for the guard's own tests. A line
// that ends in "// bad" holds the part of an SQL argument that the guard must report.
type fixture struct {
	pkg  string // package path from the module root, for example "internal/segment"
	file string // file name inside the package
	src  string
}

// runGuard parses the fixtures (and resolves names, as the real run does) and runs the
// guard over them.
func runGuard(t *testing.T, allowed map[string]bool, files []fixture) []string {
	t.Helper()
	fset := token.NewFileSet()
	pkgs := map[string][]*ast.File{}
	for _, f := range files {
		parsed, err := parser.ParseFile(fset, path.Join(f.pkg, f.file), f.src, 0)
		if err != nil {
			t.Fatalf("fixture %s/%s does not parse: %v", f.pkg, f.file, err)
		}
		pkgs[f.pkg] = append(pkgs[f.pkg], parsed)
	}
	return sqlViolations(fset, pkgs, allowed)
}

// wantReported requires one violation on every "// bad" line of the fixtures and none
// anywhere else, so a guard that accepts everything or rejects everything fails.
func wantReported(t *testing.T, allowed map[string]bool, files ...fixture) {
	t.Helper()
	var want []string
	for _, f := range files {
		for i, line := range strings.Split(f.src, "\n") {
			if strings.HasSuffix(line, "// bad") {
				want = append(want, path.Join(f.pkg, f.file)+":"+strconv.Itoa(i+1))
			}
		}
	}
	if len(want) == 0 {
		t.Fatal("the fixtures have no line marked // bad")
	}

	messages := runGuard(t, allowed, files)
	var got []string
	for _, msg := range messages {
		location, rest, _ := strings.Cut(msg, ": ")
		if !strings.Contains(rest, " takes SQL that is not a constant (") {
			t.Errorf("message %q does not say that the call takes SQL that is not a constant", msg)
		}
		got = append(got, location)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("violations at %q, want %q\nmessages: %q", got, want, messages)
	}
}

// wantAccepted requires that the guard reports nothing.
func wantAccepted(t *testing.T, allowed map[string]bool, files ...fixture) {
	t.Helper()
	if messages := runGuard(t, allowed, files); len(messages) > 0 {
		t.Errorf("the guard rejected SQL it should accept: %q", messages)
	}
}

// Covers: NFR-SEC-06
func TestSQLGuard_PgxCallsUseConstantSQL(t *testing.T) {
	fset, pkgs := parseModule(t)
	for _, msg := range sqlViolations(fset, pkgs, allowedNonConstantSQL) {
		t.Error(msg)
	}
}

// A call to a concatenation with a variable, on one line and over several lines. The
// literal-only concatenation on the last line of each function is accepted.
const concatenatedSQL = `package segment

func find(ctx context.Context, conn *pgx.Conn, v string) {
	conn.Exec(ctx, "SELECT * FROM t WHERE x = "+v) // bad
	conn.QueryRow(ctx, "SELECT * FROM t WHERE x = '"+v+"'") // bad
	conn.Query(ctx, "SELECT * FROM t "+
		"WHERE x = "+
		v) // bad
	conn.Exec(ctx, ("SELECT "+"1")+v) // bad
	conn.Exec(ctx, "SELECT "+"1")
}
`

// Covers: NFR-SEC-06
func TestSQLGuard_RejectsConcatenatedSQL(t *testing.T) {
	wantReported(t, nil, fixture{"internal/segment", "find.go", concatenatedSQL})

	// The message names the file, the line, the call and the part that is not constant.
	one := fixture{"internal/segment", "one.go", "package segment\n\nfunc f() {\n\tconn.Exec(ctx, \"SELECT \"+v)\n}\n"}
	want := "internal/segment/one.go:4: conn.Exec takes SQL that is not a constant (v is not a constant)"
	if got := runGuard(t, nil, []fixture{one}); !slices.Equal(got, []string{want}) {
		t.Errorf("messages %q, want [%q]", got, want)
	}
}

// fmt.Sprintf as the SQL, alone and inside a concatenation.
const sprintfSQL = `package segment

import "fmt"

func find(ctx context.Context, conn *pgx.Conn, col string) {
	conn.Query(ctx, fmt.Sprintf("SELECT %s FROM t", col)) // bad
	conn.Exec(ctx, "UPDATE t SET x = 1 WHERE "+fmt.Sprintf("id = %d", 7)) // bad
	conn.Exec(ctx, "UPDATE t SET x = 1")
}
`

// Covers: NFR-SEC-06
func TestSQLGuard_RejectsSprintfSQL(t *testing.T) {
	wantReported(t, nil, fixture{"internal/segment", "find.go", sprintfSQL})
}

// SQL taken from a variable. A package variable of another file and a package variable
// of the same file are not constants either.
const variableSQL = `package segment

const query = "SELECT 1"

var shared = "SELECT 2"

func fromLocal(ctx context.Context, conn *pgx.Conn) {
	q := "SELECT 1"
	conn.Exec(ctx, q) // bad
}

func fromParameter(ctx context.Context, conn *pgx.Conn, text string) {
	conn.Exec(ctx, text) // bad
}

func fromPackageVariable(ctx context.Context, conn *pgx.Conn) {
	conn.Exec(ctx, shared) // bad
	conn.Exec(ctx, fromOtherFile) // bad
	conn.Exec(ctx, query)
}

func shadowedByLocal(ctx context.Context, conn *pgx.Conn, v string) {
	conn.Exec(ctx, query) // the package constant, before the local exists
	query := v
	conn.Exec(ctx, query) // bad
}

func shadowedByVar(ctx context.Context, conn *pgx.Conn) {
	var query = "SELECT 1"
	conn.Exec(ctx, query) // bad
}

func shadowedByParameter(ctx context.Context, conn *pgx.Conn, query string) {
	conn.Exec(ctx, query) // bad
}

func shadowedByResult(ctx context.Context, conn *pgx.Conn) (query string) {
	conn.Exec(ctx, query) // bad
	return
}

func shadowedByRange(ctx context.Context, conn *pgx.Conn, list []string) {
	for _, query := range list {
		conn.Exec(ctx, query) // bad
	}
	for query := range list {
		conn.Exec(ctx, query) // bad
	}
	conn.Exec(ctx, query)
}

func shadowedInAClosure(ctx context.Context, conn *pgx.Conn) {
	run := func(query string) {
		conn.Exec(ctx, query) // bad
	}
	run("SELECT 1")
	conn.Exec(ctx, query)
}

func shadowEndsWithItsBlock(ctx context.Context, conn *pgx.Conn, v string) {
	if query := v; v != "" {
		conn.Exec(ctx, query) // bad
	}
	{
		query := v
		conn.Exec(ctx, query) // bad
	}
	switch query := v; {
	case v == "":
		conn.Exec(ctx, query) // bad
	}
	conn.Exec(ctx, query)
}
`

const variableSQLOtherFile = `package segment

var fromOtherFile = os.Getenv("QUERY")
`

// A Sanitize() result kept in a variable is SQL from a variable, in pgtest too.
const sanitizedVariableSQL = `package pgtest

func drop(ctx context.Context, conn *pgx.Conn, name string) {
	s := pgx.Identifier{name}.Sanitize()
	conn.Exec(ctx, "DROP DATABASE "+s) // bad
	conn.Exec(ctx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize())
}
`

// Covers: NFR-SEC-06
func TestSQLGuard_RejectsSQLFromAVariable(t *testing.T) {
	wantReported(t, nil,
		fixture{"internal/segment", "find.go", variableSQL},
		fixture{"internal/segment", "other.go", variableSQLOtherFile})
	wantReported(t, nil, fixture{pgtestPackage, "pgtest.go", sanitizedVariableSQL})
}

// Constants of every kind, in every position. The call that has too few arguments to be
// a pgx call is ignored, whatever it is given.
const constantSQL = `package segment

const selectOne = "SELECT 1"

const (
	table = "campaigns"
	byID  = "SELECT * FROM " + table + " WHERE id = $1"
)

var dynamic = os.Getenv("QUERY")

// A local constant is a constant, also when it hides a package variable.
func localConstant(ctx context.Context, conn *pgx.Conn) {
	const dynamic = "SELECT 7"
	conn.Exec(ctx, dynamic)
	func() {
		conn.Exec(ctx, dynamic)
	}()
}

func run(ctx context.Context, conn *pgx.Conn, tx pgx.Tx, batch *pgx.Batch, name string, args []any) {
	const local = "SELECT 2"
	conn.Exec(ctx, "SELECT 3")
	conn.Exec(ctx, selectOne)
	conn.Query(ctx, byID, name)
	conn.QueryRow(ctx, local)
	conn.QueryRow(ctx, "SELECT 4 "+"WHERE x = $1", name)
	tx.Exec(ctx, ("SELECT "+local)+selectOne, args...)
	tx.Query(ctx, fromOtherFile)
	tx.Exec(ctx, (((local))))
	batch.Queue(selectOne, name)
	batch.Queue("SELECT 5 WHERE x = $1", name)
	batch.Queue(fromOtherFile + " WHERE x = $1")

	runner.Exec(name)
	r.URL.Query()
	jobs.Queue()
}
`

const constantSQLOtherFile = `package segment

const fromOtherFile = "SELECT 6"
`

// Queue takes the SQL as its first argument, so a variable there is rejected.
const queueVariableSQL = `package segment

func queue(batch *pgx.Batch, q string) {
	batch.Queue(q) // bad
	batch.Queue(q, 1, 2) // bad
	batch.Queue("SELECT 1", q)
}
`

// Covers: NFR-SEC-06
func TestSQLGuard_AcceptsConstantSQL(t *testing.T) {
	wantAccepted(t, nil,
		fixture{"internal/segment", "run.go", constantSQL},
		fixture{"internal/segment", "other.go", constantSQLOtherFile})
	wantReported(t, nil, fixture{"internal/segment", "queue.go", queueVariableSQL})
}

// The same code twice: a direct pgx.Identifier{...}.Sanitize() is accepted in the pgtest
// package only. The calls after the first two are other forms, rejected everywhere.
const quotedIdentifierSQL = `package pgtest

func create(ctx context.Context, conn *pgx.Conn, name string) {
	conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()) // bad
	conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)") // bad
}
`

const otherQuotingSQL = `package pgtest

func create(ctx context.Context, conn *pgx.Conn, name string, quoter pgx.Identifier) {
	conn.Exec(ctx, "CREATE DATABASE "+quoter.Sanitize()) // bad
	conn.Exec(ctx, "CREATE DATABASE "+other.Identifier{name}.Sanitize()) // bad
	conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Quote()) // bad
	conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier(name).Sanitize()) // bad
}
`

// Covers: NFR-SEC-06
func TestSQLGuard_AcceptsQuotedIdentifiersOnlyInPgtest(t *testing.T) {
	// The "// bad" markers do not matter here: wantAccepted wants no violation at all.
	wantAccepted(t, nil, fixture{pgtestPackage, "pgtest.go", quotedIdentifierSQL})

	// The path must match exactly: neighbours and children of pgtest do not count.
	for _, pkg := range []string{"internal/segment", "internal/store", "internal/store/pgtestx", pgtestPackage + "/inner"} {
		wantReported(t, nil, fixture{pkg, "db.go", quotedIdentifierSQL})
	}

	wantReported(t, nil, fixture{pgtestPackage, "other.go", otherQuotingSQL})
}

// The listed function and an unlisted one pass the same non-constant SQL.
const listedSQL = `package migrate

func applyOne(ctx context.Context, tx pgx.Tx, sql string) {
	tx.Exec(ctx, sql)
	tx.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", sql)
}

func applyTwo(ctx context.Context, tx pgx.Tx, sql string) {
	tx.Exec(ctx, sql) // bad
}
`

// The name of the listed function in another package is not listed.
const sameNameSQL = `package segment

func applyOne(ctx context.Context, tx pgx.Tx, sql string) {
	tx.Exec(ctx, sql) // bad
}
`

// Covers: NFR-SEC-06
func TestSQLGuard_AllowsOnlyTheListedFunctions(t *testing.T) {
	// The list is exactly these. A new entry changes this test, NFR-SEC-06 and D-13 together.
	want := []string{"internal/segment.CountAudience", "internal/segment.FreezeAudience", "internal/store/migrate.applyOne"}
	if got := slices.Sorted(maps.Keys(allowedNonConstantSQL)); !slices.Equal(got, want) {
		t.Errorf("allowed functions %q, want %q", got, want)
	}

	// Every listed function exists, so a rename or a removal leaves no stale entry.
	_, pkgs := parseModule(t)
	declared := declaredFunctions(pkgs)
	for name := range allowedNonConstantSQL {
		if !declared[name] {
			t.Errorf("%s is listed, but the module has no such function", name)
		}
	}

	// With the list, only the unlisted function and the same name in another package fail.
	migrate := fixture{"internal/store/migrate", "migrate.go", listedSQL}
	wantReported(t, allowedNonConstantSQL, migrate, fixture{"internal/segment", "migrate.go", sameNameSQL})

	// Without the list, applyOne fails like applyTwo: it passes only because it is listed.
	if got := runGuard(t, nil, []fixture{migrate}); len(got) != 2 {
		t.Errorf("without the list: %d violations, want 2 (applyOne and applyTwo): %q", len(got), got)
	}
}
