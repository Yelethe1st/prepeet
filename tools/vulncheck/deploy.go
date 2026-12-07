package main

import (
	"fmt"
	"strings"
	"time"
)

// deployGrace is how long a reachable standard library advisory may stand
// after its fixed Go release is out before a deploy is refused (ADR-0026,
// decision 3). Long enough that the weekly bump job has run at least once and
// its pull request has had a week to merge; short enough that falling behind
// is a red deploy rather than an audit finding months later.
const deployGrace = 14 * 24 * time.Hour

// deployPolicy is what the deploy gate is judged against.
type deployPolicy struct {
	// Now is the deploy's time, passed in so the policy is testable.
	Now time.Time
	// Override passes a stale toolchain when non-empty, and is the reason
	// logged for it. Explicit and written into the deploy output, so the
	// monthly operations check can find every use (ADR-0026's risks table).
	Override string
}

// deployVerdict is the deploy gate's decision and what it printed.
type deployVerdict struct {
	Refused bool
	Report  string
}

// deploy applies the deploy policy to a classified report.
//
// A called dependency vulnerability refuses, override or not: every pull
// request already refuses it, so reaching a deploy with one means the gate
// was bypassed, and the toolchain override is not the place to allow that.
//
// A called standard library advisory refuses once its fix is older than the
// grace. One with no publication date refuses too: a date the gate cannot
// read is not evidence the fix is recent, and reading it as recent would pass
// that advisory forever.
func (r result) deploy(policy deployPolicy) deployVerdict {
	var b strings.Builder
	b.WriteString(r.Report())

	stale := r.staleToolchain(policy.Now, &b)
	refused := len(r.Blocking) > 0

	if len(stale) > 0 {
		if policy.Override == "" {
			refused = true
			fmt.Fprintf(&b, "\033[31mFAIL\033[0m deploy refused: %s fixed in Go %s more than 14 days ago\n",
				strings.Join(stale, ", "), strings.TrimPrefix(r.ToolchainFix, "v"))
			fmt.Fprintf(&b, "     Merge the toolchain bump pull request, or run `make toolchain-bump`.\n")
		} else {
			fmt.Fprintf(&b, "\033[33mOVERRIDE\033[0m deploying past %s: %s\n",
				strings.Join(stale, ", "), policy.Override)
		}
	}

	return deployVerdict{Refused: refused, Report: b.String()}
}

// staleToolchain lists the called standard library advisories past the grace,
// noting each one it judged so the deploy output shows its reasoning.
func (r result) staleToolchain(now time.Time, b *strings.Builder) []string {
	var stale []string
	for _, f := range r.ToolchainFindings {
		switch {
		case f.Published.IsZero():
			fmt.Fprintf(b, "     %s has no publication date, so its age is unknown\n", f.OSV)
			stale = append(stale, f.OSV)
		case now.Sub(f.Published) > deployGrace:
			stale = append(stale, f.OSV)
		default:
			fmt.Fprintf(b, "     %s fixed %s, inside the 14-day grace\n",
				f.OSV, f.Published.Format(time.DateOnly))
		}
	}
	return stale
}
