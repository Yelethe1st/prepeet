// Command golimits is the Go size ratchet (ADR-0027).
//
// It measures four things in hand-written Go: code lines per function,
// nesting depth per function, parameters per function, and physical lines per
// file. New code must stay within the limits in the baseline file. Code that
// was already over a limit when the ratchet was adopted is recorded there as a
// named exception at its size then, with a reason, and may shrink but never
// grow.
//
// The ratchet turns both ways. Growth past an exception fails, and so does an
// exception looser than the code it describes, because an allowance nobody
// tightens is room for the code to grow back. `-tighten` lowers and removes
// exceptions to match the code; it never adds or raises one. Adding or raising
// is a hand edit with a reason, which is the point: review sees it.
//
// Usage, from the repository root:
//
//	go run ./tools/golimits -root services/platform -baseline tools/golimits/baseline.json
//	go run ./tools/golimits ... -tighten
//	go run ./tools/golimits ... -adopt   (once, to create the baseline)
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The metric names, as they appear in the baseline.
const (
	metricLines     = "lines"
	metricNesting   = "nesting"
	metricParams    = "params"
	metricFileLines = "file_lines"
)

// Measure is one metric of one function or file.
//
// Functions are keyed by package directory, receiver and name, not by file, so
// moving a function between files in a split (T-08, T-09) keeps its exception.
// Files are keyed by path.
type Measure struct {
	Key    string
	Metric string
	Value  int
}

// Limits apply to code with no exception.
type Limits struct {
	Lines     int `json:"lines"`
	Nesting   int `json:"nesting"`
	Params    int `json:"params"`
	FileLines int `json:"file_lines"`
}

func (l Limits) of(metric string) int {
	switch metric {
	case metricLines:
		return l.Lines
	case metricNesting:
		return l.Nesting
	case metricParams:
		return l.Params
	default:
		return l.FileLines
	}
}

// Exception allows one existing piece of code to exceed one limit, up to Value.
type Exception struct {
	Key    string `json:"key"`
	Metric string `json:"metric"`
	Value  int    `json:"value"`
	Reason string `json:"reason"`
}

// Baseline is the checked-in file.
type Baseline struct {
	Limits     Limits      `json:"limits"`
	Exceptions []Exception `json:"exceptions"`
}

// Report is what a check found.
type Report struct {
	Violations []string // code over its limit or its exception
	Stale      []string // exceptions looser than the code, or for code that is gone
	Invalid    []string // exceptions the baseline should not contain
}

// OK reports whether the check passes.
func (r Report) OK() bool {
	return len(r.Violations) == 0 && len(r.Stale) == 0 && len(r.Invalid) == 0
}

func exceptionKey(key, metric string) string { return key + " " + metric }

// check compares measured code against the baseline.
func check(measured []Measure, baseline Baseline) Report {
	var report Report
	exceptions := map[string]Exception{}
	for _, e := range baseline.Exceptions {
		if strings.TrimSpace(e.Reason) == "" {
			report.Invalid = append(report.Invalid, fmt.Sprintf("%s %s: an exception needs a reason", e.Key, e.Metric))
		}
		exceptions[exceptionKey(e.Key, e.Metric)] = e
	}

	seen := map[string]bool{}
	for _, m := range measured {
		id := exceptionKey(m.Key, m.Metric)
		seen[id] = true
		limit := baseline.Limits.of(m.Metric)
		exception, excepted := exceptions[id]

		switch {
		case m.Value <= limit && excepted:
			report.Stale = append(report.Stale, fmt.Sprintf(
				"%s %s is %d, within the limit of %d: its exception can go", m.Key, m.Metric, m.Value, limit))
		case m.Value <= limit:
		case excepted && m.Value < exception.Value:
			report.Stale = append(report.Stale, fmt.Sprintf(
				"%s %s shrank to %d from its exception of %d: tighten it", m.Key, m.Metric, m.Value, exception.Value))
		case excepted && m.Value == exception.Value:
		case excepted:
			report.Violations = append(report.Violations, fmt.Sprintf(
				"%s %s is %d, past its exception of %d", m.Key, m.Metric, m.Value, exception.Value))
		default:
			report.Violations = append(report.Violations, fmt.Sprintf(
				"%s %s is %d, over the limit of %d", m.Key, m.Metric, m.Value, limit))
		}
	}
	for id, e := range exceptions {
		if !seen[id] {
			report.Stale = append(report.Stale, fmt.Sprintf(
				"%s %s no longer exists: its exception can go", e.Key, e.Metric))
		}
	}
	sort.Strings(report.Violations)
	sort.Strings(report.Stale)
	sort.Strings(report.Invalid)
	return report
}

// tighten lowers exceptions to the code's current size and removes those no
// longer needed. It never adds an exception or raises one.
func tighten(measured []Measure, baseline Baseline) Baseline {
	current := map[string]int{}
	for _, m := range measured {
		current[exceptionKey(m.Key, m.Metric)] = m.Value
	}
	out := Baseline{Limits: baseline.Limits}
	for _, e := range baseline.Exceptions {
		value, present := current[exceptionKey(e.Key, e.Metric)]
		if !present || value <= baseline.Limits.of(e.Metric) {
			continue
		}
		if value < e.Value {
			e.Value = value
		}
		out.Exceptions = append(out.Exceptions, e)
	}
	sortExceptions(out.Exceptions)
	return out
}

// adopt records every current violation as an exception. Run once, when the
// ratchet is introduced.
func adopt(measured []Measure, limits Limits, reason string) Baseline {
	out := Baseline{Limits: limits}
	for _, m := range measured {
		if m.Value > limits.of(m.Metric) {
			out.Exceptions = append(out.Exceptions, Exception{Key: m.Key, Metric: m.Metric, Value: m.Value, Reason: reason})
		}
	}
	sortExceptions(out.Exceptions)
	return out
}

func sortExceptions(exceptions []Exception) {
	sort.Slice(exceptions, func(i, j int) bool {
		if exceptions[i].Key != exceptions[j].Key {
			return exceptions[i].Key < exceptions[j].Key
		}
		return exceptions[i].Metric < exceptions[j].Metric
	})
}

// walk measures every hand-written, non-test Go file under root.
func walk(root string) ([]Measure, error) {
	var found []Measure
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != root && (name == "vendor" || name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		measured, err := measureFile(filepath.ToSlash(rel), src)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		found = append(found, measured...)
		return nil
	})
	return merge(found), err
}

// merge keeps the largest value when two functions share a key, which only
// happens for the several `init` functions a package may declare.
func merge(found []Measure) []Measure {
	largest := map[string]Measure{}
	for _, m := range found {
		id := exceptionKey(m.Key, m.Metric)
		if prior, ok := largest[id]; !ok || m.Value > prior.Value {
			largest[id] = m
		}
	}
	out := make([]Measure, 0, len(largest))
	for _, m := range largest {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		return exceptionKey(out[i].Key, out[i].Metric) < exceptionKey(out[j].Key, out[j].Metric)
	})
	return out
}

// measureFile measures one file's functions and the file itself. A generated
// file answers nothing: it is not written by hand and cannot be shrunk by one.
func measureFile(rel string, src []byte) ([]Measure, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	if ast.IsGenerated(file) {
		return nil, nil
	}

	codeLines := linesWithCode(src)
	pkg := filepath.ToSlash(filepath.Dir(rel))
	found := []Measure{{Key: rel, Metric: metricFileLines, Value: physicalLines(src)}}

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		key := pkg + "." + receiverOf(fn) + fn.Name.Name
		first := fset.Position(fn.Pos()).Line
		last := fset.Position(fn.End()).Line
		lines := 0
		for line := first; line <= last; line++ {
			if codeLines[line] {
				lines++
			}
		}
		found = append(found,
			Measure{Key: key, Metric: metricLines, Value: lines},
			Measure{Key: key, Metric: metricNesting, Value: nesting(fn.Body)},
			Measure{Key: key, Metric: metricParams, Value: parameters(fn.Type.Params)},
		)
	}
	return found, nil
}

// physicalLines counts lines the way an editor does.
func physicalLines(src []byte) int {
	if len(src) == 0 {
		return 0
	}
	lines := strings.Count(string(src), "\n")
	if src[len(src)-1] != '\n' {
		lines++
	}
	return lines
}

// linesWithCode answers the lines holding at least one token that is not a
// comment. Blank lines and comment-only lines are not code: this codebase
// documents why at length, and counting that would punish the documentation
// the docs gate requires.
func linesWithCode(src []byte) map[int]bool {
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, src, nil, 0) // mode 0 skips comments
	lines := map[int]bool{}
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return lines
		}
		if tok == token.SEMICOLON && lit == "\n" {
			continue // inserted by the scanner at a line end, not written
		}
		lines[fset.Position(pos).Line] = true
	}
}

// receiverOf renders a method's receiver as Go writes it in documentation:
// "(*T)." for a pointer, "T." for a value, nothing for a function.
func receiverOf(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	expr := fn.Recv.List[0].Type
	pointer := false
	if star, ok := expr.(*ast.StarExpr); ok {
		pointer = true
		expr = star.X
	}
	switch generic := expr.(type) {
	case *ast.IndexExpr:
		expr = generic.X
	case *ast.IndexListExpr:
		expr = generic.X
	}
	name := "?"
	if ident, ok := expr.(*ast.Ident); ok {
		name = ident.Name
	}
	if pointer {
		return "(*" + name + ")."
	}
	return name + "."
}

// parameters counts declared parameters by name; an unnamed one counts once.
func parameters(fields *ast.FieldList) int {
	if fields == nil {
		return 0
	}
	count := 0
	for _, field := range fields.List {
		if len(field.Names) == 0 {
			count++
		} else {
			count += len(field.Names)
		}
	}
	return count
}

// nesting is the deepest chain of control blocks in a body. An if, for,
// range, switch, type switch, select or function literal each opens a level;
// an else-if continues its chain at the same level, because it reads as one
// decision, not a nested one.
func nesting(body ast.Node) int {
	deepest := 0
	var visit func(n ast.Node, depth int)
	var visitIf func(s *ast.IfStmt, depth int)

	visit = func(n ast.Node, depth int) {
		ast.Inspect(n, func(child ast.Node) bool {
			if child == n || child == nil {
				return true
			}
			switch s := child.(type) {
			case *ast.IfStmt:
				visitIf(s, depth+1)
				return false
			case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.FuncLit:
				if depth+1 > deepest {
					deepest = depth + 1
				}
				visit(child, depth+1)
				return false
			}
			return true
		})
	}
	visitIf = func(s *ast.IfStmt, depth int) {
		if depth > deepest {
			deepest = depth
		}
		if s.Init != nil {
			visit(s.Init, depth)
		}
		visit(s.Cond, depth)
		visit(s.Body, depth)
		switch next := s.Else.(type) {
		case *ast.IfStmt:
			visitIf(next, depth)
		case nil:
		default:
			visit(next, depth)
		}
	}

	visit(body, 0)
	return deepest
}

func readBaseline(path string) (Baseline, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Baseline{}, err
	}
	var baseline Baseline
	if err := json.Unmarshal(raw, &baseline); err != nil {
		return Baseline{}, fmt.Errorf("%s: %w", path, err)
	}
	return baseline, nil
}

func writeBaseline(path string, baseline Baseline) error {
	if baseline.Exceptions == nil {
		baseline.Exceptions = []Exception{}
	}
	raw, err := json.MarshalIndent(baseline, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

// The limits new code is held to. Chosen against the audit: 60 code lines is
// well past the audit's 40-line "small" mark once comments are excluded,
// nesting 3 matches the web's ESLint max-depth from T-06, and six parameters
// is where T-11's named-row fix begins to pay.
var adoptionLimits = Limits{Lines: 60, Nesting: 3, Params: 6, FileLines: 1000}

const adoptionReason = "existing when the ratchet was adopted (ADR-0027)"

func main() {
	root := flag.String("root", "services/platform", "the Go tree to measure")
	baselinePath := flag.String("baseline", "tools/golimits/baseline.json", "the checked-in baseline")
	doTighten := flag.Bool("tighten", false, "lower and remove exceptions to match the code, then exit")
	doAdopt := flag.Bool("adopt", false, "create the baseline from the code as it is; refuses if one exists")
	flag.Parse()

	measured, err := walk(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "golimits:", err)
		os.Exit(2)
	}

	if *doAdopt {
		if _, err := os.Stat(*baselinePath); err == nil {
			fmt.Fprintln(os.Stderr, "golimits: a baseline already exists; adoption happens once. Use -tighten.")
			os.Exit(2)
		} else if !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintln(os.Stderr, "golimits:", err)
			os.Exit(2)
		}
		adopted := adopt(measured, adoptionLimits, adoptionReason)
		if err := writeBaseline(*baselinePath, adopted); err != nil {
			fmt.Fprintln(os.Stderr, "golimits:", err)
			os.Exit(2)
		}
		fmt.Printf("golimits: adopted %d exceptions into %s\n", len(adopted.Exceptions), *baselinePath)
		return
	}

	baseline, err := readBaseline(*baselinePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "golimits:", err)
		os.Exit(2)
	}

	if *doTighten {
		tightened := tighten(measured, baseline)
		if err := writeBaseline(*baselinePath, tightened); err != nil {
			fmt.Fprintln(os.Stderr, "golimits:", err)
			os.Exit(2)
		}
		fmt.Printf("golimits: %d exceptions remain (was %d)\n", len(tightened.Exceptions), len(baseline.Exceptions))
		return
	}

	report := check(measured, baseline)
	for _, line := range report.Invalid {
		fmt.Println("invalid:", line)
	}
	for _, line := range report.Violations {
		fmt.Println("too big:", line)
	}
	for _, line := range report.Stale {
		fmt.Println("stale:  ", line)
	}
	if !report.OK() {
		if len(report.Stale) > 0 && len(report.Violations) == 0 && len(report.Invalid) == 0 {
			fmt.Println("\nThe code improved. Run `make limits-tighten` and commit the baseline with it.")
		} else {
			fmt.Println("\nShrink the code, or add a reasoned exception by hand (ADR-0027).")
		}
		os.Exit(1)
	}
	fmt.Printf("golimits: %d functions and files within limits, %d recorded exceptions\n",
		countKeys(measured), len(baseline.Exceptions))
}

func countKeys(measured []Measure) int {
	keys := map[string]bool{}
	for _, m := range measured {
		keys[m.Key] = true
	}
	return len(keys)
}
