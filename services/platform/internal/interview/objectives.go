package interview

import (
	"fmt"
	"sort"
)

// What the controller promises, as numbers something can check.
//
// A target in a document is a hope. These are here so a rollout can compare a
// boundary against them mechanically and so a regression is a failing check
// rather than a conversation about whether the interview feels slower.
//
// Three of them are zero rather than a percentile, and those are the ones that
// matter most. A duplicate spoken directive means somebody was asked the same
// question twice; a stale one means they were asked about a world that had
// moved; a skipped disclosure means they were assessed without being told what
// they were told. None of those has an acceptable rate.
//
// The percentile targets are stated as initial and unvalidated, because they
// were chosen against a specification rather than measured against a running
// stack. They are here to be argued with from evidence, which is a different
// thing from being guessed at again.

// ObjectiveKind separates the two shapes of promise.
type ObjectiveKind string

const (
	// ObjectiveLatency is a percentile in milliseconds.
	ObjectiveLatency ObjectiveKind = "latency"
	// ObjectiveNever is a count that must be zero. Not a rate: there is no
	// acceptable frequency for asking somebody the same question twice.
	ObjectiveNever ObjectiveKind = "never"
)

// Objective is one promise the controller makes.
type Objective struct {
	ID   string        `json:"id"`
	Kind ObjectiveKind `json:"kind"`
	// What the operation is, in words a person reading an alert can act on.
	Operation string `json:"operation"`
	// Percentile and TargetMS apply to a latency objective. Percentile is 50
	// or 95; a p50 target says what the interview usually feels like and a
	// p95 says what its bad moments feel like, and both matter because a
	// good median hides the turn the candidate noticed.
	Percentile int   `json:"percentile,omitempty"`
	TargetMS   int64 `json:"target_ms,omitempty"`
	// Validated is false for every target until it has been measured against
	// a running stack. Stated on the objective rather than in a comment so a
	// dashboard cannot present an unvalidated number as a commitment.
	Validated bool `json:"validated"`
}

// objectives are the controller's initial targets.
//
// Persona-intended pauses are measured separately from system latency and are
// not in this list: an interviewer that waits deliberately before a hard
// question is doing its job, and counting that as slowness would push the
// system towards an interviewer that never pauses.
var objectives = []Objective{
	{
		ID: "durable_event_ack", Kind: ObjectiveLatency, Percentile: 95, TargetMS: 250,
		Operation: "acknowledging a durable control event",
	},
	{
		ID: "turn_close_processing", Kind: ObjectiveLatency, Percentile: 95, TargetMS: 250,
		Operation: "closing a candidate turn once the configured silence has passed, excluding the silence itself",
	},
	{
		ID: "turn_close_to_action_median", Kind: ObjectiveLatency, Percentile: 50, TargetMS: 900,
		Operation: "deciding the next action after a turn closes",
	},
	{
		ID: "turn_close_to_action_tail", Kind: ObjectiveLatency, Percentile: 95, TargetMS: 1_500,
		Operation: "deciding the next action after a turn closes, including a fallback",
	},
	{
		ID: "action_to_audible", Kind: ObjectiveLatency, Percentile: 95, TargetMS: 500,
		Operation: "the first audible word after an action is accepted",
	},
	{
		ID: "resume_authorization", Kind: ObjectiveLatency, Percentile: 95, TargetMS: 2_000,
		Operation: "authorizing a resume",
	},
	{
		ID: "runtime_reconstruction", Kind: ObjectiveLatency, Percentile: 95, TargetMS: 3_000,
		Operation: "rebuilding runtime state after an agent restart",
	},
	{
		ID: "duplicate_spoken_directives", Kind: ObjectiveNever,
		Operation: "speaking one accepted directive twice",
	},
	{
		ID: "stale_or_unapproved_directives", Kind: ObjectiveNever,
		Operation: "speaking a directive that was stale or was never approved",
	},
	{
		ID: "skipped_required_disclosure", Kind: ObjectiveNever,
		Operation: "skipping a disclosure the interview owed",
	},
}

// Objectives lists every objective in a stable order.
func Objectives() []Objective {
	out := make([]Objective, len(objectives))
	copy(out, objectives)
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

// ObjectiveBreach is one measurement that missed its target.
type ObjectiveBreach struct {
	Objective Objective `json:"objective"`
	Observed  int64     `json:"observed"`
	// Why is for the person reading the alert, in the terms they will act
	// in rather than in the terms the metric was stored in.
	Why string `json:"why"`
}

// CheckObjectives compares observations against the targets.
//
// Observations are keyed by objective id: a latency in milliseconds, or a
// count for the three that must be zero. An objective nobody measured is
// silently absent rather than reported as met, because a promise nothing
// checks is not a promise that was kept.
func CheckObjectives(observed map[string]int64) []ObjectiveBreach {
	var breaches []ObjectiveBreach
	for _, objective := range Objectives() {
		measurement, measured := observed[objective.ID]
		if !measured {
			continue
		}
		switch objective.Kind {
		case ObjectiveNever:
			if measurement > 0 {
				breaches = append(breaches, ObjectiveBreach{
					Objective: objective, Observed: measurement,
					Why: fmt.Sprintf("%s happened %d times, and the target is never",
						objective.Operation, measurement),
				})
			}
		case ObjectiveLatency:
			if measurement > objective.TargetMS {
				breaches = append(breaches, ObjectiveBreach{
					Objective: objective, Observed: measurement,
					Why: fmt.Sprintf("p%d for %s is %dms against a %dms target",
						objective.Percentile, objective.Operation,
						measurement, objective.TargetMS),
				})
			}
		}
	}
	return breaches
}
