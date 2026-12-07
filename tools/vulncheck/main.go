// Command vulncheck turns a govulncheck report into a build gate.
//
// govulncheck exits zero when it is asked for JSON, so on its own it reports
// rather than gates. This reads that report on standard input and decides:
//
//   - A vulnerability this code calls in a module the project depends on fails
//     the build. That is the dependency audit PLT-02 asks for.
//   - A vulnerability nobody calls is printed and does not fail. Failing on the
//     dependency graph rather than on reachable code trains people to add
//     exceptions, and a gate with a habit of exceptions stops meaning anything.
//   - A standard library vulnerability is printed loudly and does not fail. It
//     is fixed by moving the Go toolchain, which is pinned in
//     services/platform/go.mod, so gating on it would hold every unrelated
//     change hostage to a toolchain bump. The report names the version that
//     clears the findings so the bump is a decision somebody makes rather than
//     a number nobody has.
//
// The exemption is deliberate and narrow, and it is the reason PLT-02's note
// says the pipeline does not gate standard library advisories.
//
// The exemption alone let the toolchain fall eleven patches behind without a
// red build, so ADR-0026 adds what makes somebody move: -deploy refuses a
// deploy once a reachable standard library fix has been out for more than 14
// days (deploy.go), -toolchain-fix tells the weekly job which release to move
// to, and `bump` moves go.mod and the build image together (toolchain.go).
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

// stdlibModule is what govulncheck calls the standard library in a trace frame.
const stdlibModule = "stdlib"

// message is the part of govulncheck's JSON stream this gate reads. The stream
// carries config, progress, osv and finding messages; every field not needed
// here is left out so a new one upstream cannot break the decode.
type message struct {
	Config  *json.RawMessage `json:"config"`
	OSV     *advisory        `json:"osv"`
	Finding *finding         `json:"finding"`
}

// advisory is the part of an OSV entry the deploy policy reads: when it was
// published, which for a standard library advisory is when its fixed Go
// release became available (ADR-0026's implementation notes say why that is
// the date used).
type advisory struct {
	ID        string `json:"id"`
	Published string `json:"published"`
}

// finding is one vulnerability as govulncheck reports it. The first trace frame
// is the vulnerable symbol itself: it carries a function name only when the
// scan could trace a call to it, which is what separates "your code calls this"
// from "this is somewhere in your graph".
type finding struct {
	OSV          string `json:"osv"`
	FixedVersion string `json:"fixed_version"`
	Trace        []struct {
		Module   string `json:"module"`
		Package  string `json:"package"`
		Function string `json:"function"`
	} `json:"trace"`
	// Published is the advisory's publication time, joined from its osv
	// message after the stream is read. Zero when the report carried none.
	Published time.Time `json:"-"`
}

// called reports whether the scan traced a call from this code to the
// vulnerable symbol.
func (f finding) called() bool {
	return len(f.Trace) > 0 && f.Trace[0].Function != ""
}

// module is the module the vulnerability lives in.
func (f finding) module() string {
	if len(f.Trace) == 0 {
		return "unknown"
	}
	return f.Trace[0].Module
}

// result is what the gate decided, kept separate from printing so the decision
// is testable without parsing output.
type result struct {
	// Blocking is every called vulnerability in a dependency. Non-empty means
	// the build fails.
	Blocking []finding
	// Toolchain counts called standard library vulnerabilities, which are
	// reported rather than gated.
	Toolchain int
	// ToolchainFix is the highest version that clears them, which is the one
	// worth upgrading to: the lowest would leave the others standing.
	ToolchainFix string
	// ToolchainFindings are those advisories themselves, dated, for the
	// deploy policy to judge.
	ToolchainFindings []finding
	// Unreachable counts vulnerabilities in the graph that nothing calls.
	Unreachable int
}

// gate reads a govulncheck JSON report and classifies its findings.
//
// An absent report is an error rather than a pass. A scanner that could not
// reach the vulnerability database, or a binary that is not installed, produces
// no output, and a filter that reads silence as "nothing found" is the failure
// this whole gate exists to avoid. Every real report opens with a config
// message, so its absence is the tell.
func gate(r io.Reader) (result, error) {
	decoder := json.NewDecoder(r)

	var (
		sawConfig bool
		// One advisory is reported many times: once as a fact about the
		// dependency graph with no trace, then once per call that could be
		// traced to it. The gate speaks about vulnerabilities rather than
		// reports, so findings are collected per advisory and decided after the
		// stream ends.
		//
		// Deciding on the first report instead is not a smaller version of this;
		// it is the opposite answer. The untraced report always comes first, so
		// first-wins classified every reachable advisory as unreachable and the
		// gate passed what it exists to catch. It did, against this repository,
		// until the count came out at zero and did not match govulncheck's own.
		worst     = map[string]finding{}
		order     []string
		published = map[string]time.Time{}
	)

	for {
		var msg message
		if err := decoder.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return result{}, fmt.Errorf("reading the govulncheck report: %w", err)
		}
		if msg.Config != nil {
			sawConfig = true
		}
		if msg.OSV != nil {
			published[msg.OSV.ID] = msg.OSV.date()
		}
		if msg.Finding == nil {
			continue
		}

		found := *msg.Finding
		previous, seen := worst[found.OSV]
		if !seen {
			order = append(order, found.OSV)
		}
		// A traced call is stronger evidence than its absence, and nothing
		// downgrades it.
		if !seen || (found.called() && !previous.called()) {
			worst[found.OSV] = found
		}
	}

	if !sawConfig {
		return result{}, errors.New("no govulncheck report on standard input: the scan did not run")
	}

	return classify(order, worst, published), nil
}

// date parses the advisory's publication time. An unreadable one is zero,
// which the deploy policy refuses rather than reads as recent.
func (a advisory) date() time.Time {
	when, err := time.Parse(time.RFC3339, a.Published)
	if err != nil {
		return time.Time{}
	}
	return when
}

// classify decides each advisory once, from its strongest report.
func classify(order []string, worst map[string]finding, published map[string]time.Time) result {
	var out result
	for _, osv := range order {
		found := worst[osv]
		found.Published = published[osv]
		switch {
		case !found.called():
			out.Unreachable++
		case found.module() == stdlibModule:
			out.Toolchain++
			out.ToolchainFindings = append(out.ToolchainFindings, found)
			if semver.Compare(found.FixedVersion, out.ToolchainFix) > 0 {
				out.ToolchainFix = found.FixedVersion
			}
		default:
			out.Blocking = append(out.Blocking, found)
		}
	}

	sort.Slice(out.Blocking, func(i, j int) bool { return out.Blocking[i].OSV < out.Blocking[j].OSV })
	return out
}

// Report renders the decision. A blocking finding names the advisory, the
// module and the version that fixes it, because a failure that does not say
// what to upgrade gets rerun rather than fixed.
func (r result) Report() string {
	var b strings.Builder

	for _, f := range r.Blocking {
		fmt.Fprintf(&b, "\033[31mFAIL\033[0m %s is called in %s, fixed in %s\n",
			f.OSV, f.module(), f.FixedVersion)
		fmt.Fprintf(&b, "     https://pkg.go.dev/vuln/%s\n", f.OSV)
	}

	if r.Toolchain > 0 {
		fmt.Fprintf(&b, "\033[33mWARN\033[0m %d standard library advisories are reachable, cleared by Go %s\n",
			r.Toolchain, strings.TrimPrefix(r.ToolchainFix, "v"))
		fmt.Fprintf(&b, "     Not gated here: a deploy is refused 14 days after the fix (ADR-0026).\n")
		fmt.Fprintf(&b, "     Run `make audit-go-verbose` for the traces.\n")
	}
	if r.Unreachable > 0 {
		fmt.Fprintf(&b, "     %d further advisories are in the dependency graph but are not called.\n", r.Unreachable)
	}

	if len(r.Blocking) == 0 {
		fmt.Fprintf(&b, "\033[32mPASS\033[0m no called vulnerability in a dependency\n")
	}
	return b.String()
}

// Exit codes: 0 passes, 1 is the gate refusing, 2 is the command being used
// wrongly, kept apart so a misconfigured job is not mistaken for a finding.
const (
	exitPass    = 0
	exitRefused = 1
	exitUsage   = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run is the whole command, taking its streams so the tests drive exactly
// what the Makefile and the workflows do.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "bump" {
		return runBump(args[1:], stdout, stderr)
	}

	flags := flag.NewFlagSet("vulncheck", flag.ContinueOnError)
	flags.SetOutput(stderr)
	deploy := flags.Bool("deploy", false, "apply the deploy policy: refuse a stale toolchain (ADR-0026)")
	override := flags.String("override", "", "with -deploy: pass a stale toolchain, logging this reason")
	fix := flags.Bool("toolchain-fix", false, "print the Go release that clears the reachable stdlib advisories")
	if err := flags.Parse(args); err != nil {
		return exitUsage
	}
	if *override != "" && !*deploy {
		fmt.Fprintln(stderr, "vulncheck: -override applies only to -deploy")
		return exitUsage
	}

	decided, err := gate(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "vulncheck: %v\n", err)
		return exitRefused
	}

	switch {
	case *fix:
		if decided.ToolchainFix != "" {
			fmt.Fprintln(stdout, strings.TrimPrefix(decided.ToolchainFix, "v"))
		}
		return exitPass
	case *deploy:
		verdict := decided.deploy(deployPolicy{Now: time.Now(), Override: *override})
		fmt.Fprint(stdout, verdict.Report)
		if verdict.Refused {
			return exitRefused
		}
		return exitPass
	}

	fmt.Fprint(stdout, decided.Report())
	if len(decided.Blocking) > 0 {
		return exitRefused
	}
	return exitPass
}
