package interview

import (
	"fmt"
	"sort"
)

// How much of the structured controller is switched on, and for whom.
//
// Five named stages rather than a boolean, because the interesting states are
// all in the middle. The controller can compute proposals without being allowed
// to speak them, and it can be allowed to speak in practice without being
// allowed anywhere near a hiring decision. A flag with two positions has no way
// to say either.
//
// The property that matters most here is negative and is what most of this file
// exists to enforce: in shadow, nothing the controller produces may reach a
// candidate's ears. Not by convention, not by a caller remembering to check,
// but because the one function that authorizes speech refuses.
//
// The second property is that screening is never reachable by widening
// something else. A generic environment flag that happened to enable every
// tenant, plan and mode is exactly how a controller nobody approved for hiring
// decisions ends up making them.

// RolloutStageVersion names the rules a decision was made under, so two
// sessions run under different rollout behaviour are distinguishable
// afterwards.
const RolloutStageVersion = "controller-rollout-1"

// RolloutStage is how far the controller is switched on.
type RolloutStage string

const (
	// RolloutCurrentOnly is the loop as it runs today. The controller computes
	// nothing and is asked for nothing. Production's default, and the state
	// any misconfiguration must fall back to.
	RolloutCurrentOnly RolloutStage = "current-only"
	// RolloutShadow computes proposals and measurements from copied events and
	// has no path to a directive or to speech. What it is for is finding out
	// what the controller would have done, against real interviews, before
	// anybody's interview depends on the answer.
	RolloutShadow RolloutStage = "structured-shadow"
	// RolloutPractice lets the controller run practice interviews, where a bad
	// question costs somebody a rehearsal.
	RolloutPractice RolloutStage = "structured-practice"
	// RolloutScreeningPilot lets it run named screening campaigns, where a bad
	// question costs somebody a job. Gated far harder than anything above it.
	RolloutScreeningPilot RolloutStage = "structured-screening-pilot"
	// RolloutGeneral is every mode, everywhere.
	RolloutGeneral RolloutStage = "structured-general"
)

// rolloutOrder is how far each stage reaches. Ordered rather than compared by
// name so a new stage has to be placed deliberately.
var rolloutOrder = map[RolloutStage]int{
	RolloutCurrentOnly:    0,
	RolloutShadow:         1,
	RolloutPractice:       2,
	RolloutScreeningPilot: 3,
	RolloutGeneral:        4,
}

// RolloutStages lists the vocabulary in order.
func RolloutStages() []RolloutStage {
	stages := make([]RolloutStage, 0, len(rolloutOrder))
	for stage := range rolloutOrder {
		stages = append(stages, stage)
	}
	sort.Slice(stages, func(a, b int) bool {
		return rolloutOrder[stages[a]] < rolloutOrder[stages[b]]
	})
	return stages
}

// ScreeningGates are the conditions a screening pilot needs, each of which is
// somebody's decision rather than a configuration value.
//
// Named individually so a refusal can say which one is missing. A single
// boolean would make "screening is not enabled" the answer to five different
// questions, and the person reading it would have to guess which.
type ScreeningGates struct {
	// PlanApproved is the publication gate: a schema-current plan approved by
	// a named person who is not its author.
	PlanApproved bool
	// RouteApprovedForScreening is a capability profile listing screening
	// among its approved modes. Practice approval never implies it.
	RouteApprovedForScreening bool
	// JurisdictionDetermined is ADR-0020's stored per-jurisdiction
	// determination for the campaign's jurisdiction.
	JurisdictionDetermined bool
	// FairnessMeasurementApproved is the decision behind criterion 20's
	// fairness measure. DEC-19 makes it provisionally: opportunity fairness,
	// the system's conduct compared across candidates, with no demographic
	// data held. That decision is what a non-production deployment sets this
	// gate on; production revisits it. The gate still exists so that setting
	// it is a recorded act rather than a default.
	FairnessMeasurementApproved bool
	// EquivalenceReporting is criterion 17's report being reachable by the
	// people making the decisions.
	EquivalenceReporting bool
}

// Missing lists the screening gates that are not satisfied, in a stable order.
func (g ScreeningGates) Missing() []string {
	var missing []string
	if !g.PlanApproved {
		missing = append(missing, "an approved schema-current plan")
	}
	if !g.RouteApprovedForScreening {
		missing = append(missing, "a route whose capability profile approves screening")
	}
	if !g.JurisdictionDetermined {
		missing = append(missing, "a recorded jurisdiction determination")
	}
	if !g.FairnessMeasurementApproved {
		missing = append(missing, "an approved fairness measurement design")
	}
	if !g.EquivalenceReporting {
		missing = append(missing, "campaign equivalence reporting")
	}
	return missing
}

// RolloutPolicy is the deployment's whole answer about the controller.
//
// Scoped rather than global. A stage that applied to everything would mean
// switching on a practice pilot for one tenant switched it on for all of them,
// and the first person to notice would be a candidate.
type RolloutPolicy struct {
	Version string       `json:"version"`
	Stage   RolloutStage `json:"stage"`
	// Tenants and Campaigns narrow who a stage applies to. Empty means every
	// tenant or every campaign at this stage, which is only a safe reading
	// because the stage itself is the outer bound.
	Tenants   []string `json:"tenants,omitempty"`
	Campaigns []string `json:"campaigns,omitempty"`
	// Screening carries the gates. Only consulted at the screening stages, and
	// checked rather than trusted.
	Screening ScreeningGates `json:"screening"`
}

// ControllerRole is what the controller may do for one session.
type ControllerRole string

const (
	// ControllerOff means the session runs the existing loop and the
	// controller is not asked anything.
	ControllerOff ControllerRole = "off"
	// ControllerObserving means it computes proposals and measurements and may
	// not speak. Every path to a directive is closed.
	ControllerObserving ControllerRole = "observing"
	// ControllerDriving means accepted directives become speech.
	ControllerDriving ControllerRole = "driving"
)

// RolloutDecision is what a session may do, and why.
type RolloutDecision struct {
	Role    ControllerRole `json:"role"`
	Stage   RolloutStage   `json:"stage"`
	Version string         `json:"version"`
	// Reason is for the operator asking why a session behaved as it did. It
	// never reaches a candidate.
	Reason string `json:"reason"`
}

// MaySpeak is the single question every speech path must ask.
//
// One function rather than a field callers read, because the shadow guarantee
// is only as good as the least careful caller. Anything that can turn a
// proposal into sound goes through here.
func (d RolloutDecision) MaySpeak() bool { return d.Role == ControllerDriving }

// SessionFacts are what a rollout decision is made about.
type SessionFacts struct {
	Mode       string
	TenantID   string
	CampaignID string
}

// DecideRollout answers what the controller may do for one session.
//
// Deliberately total: every combination answers, and the answer for anything
// unrecognised is off. A rollout decision that could error would have a caller
// deciding what to do with the error, and the tempting choice at that moment is
// to carry on.
func DecideRollout(policy RolloutPolicy, session SessionFacts) RolloutDecision {
	decision := RolloutDecision{
		Role: ControllerOff, Stage: policy.Stage, Version: RolloutStageVersion,
	}

	reach, known := rolloutOrder[policy.Stage]
	if !known {
		// An unrecognised stage is a misconfiguration, and the safe reading of
		// a misconfiguration is the loop that already works.
		decision.Stage = RolloutCurrentOnly
		decision.Reason = fmt.Sprintf(
			"%q is not a rollout stage, so the controller stays off", policy.Stage)
		return decision
	}
	if reach == rolloutOrder[RolloutCurrentOnly] {
		decision.Reason = "the deployment runs the current loop only"
		return decision
	}

	// Scope is checked before stage, so widening a stage cannot reach a tenant
	// nobody added.
	if len(policy.Tenants) > 0 && !contains(policy.Tenants, session.TenantID) {
		decision.Reason = "this tenant is not in the rollout"
		return decision
	}
	if len(policy.Campaigns) > 0 && session.CampaignID != "" &&
		!contains(policy.Campaigns, session.CampaignID) {
		decision.Reason = "this campaign is not in the rollout"
		return decision
	}

	if reach == rolloutOrder[RolloutShadow] {
		decision.Role = ControllerObserving
		decision.Reason = "shadow: the controller computes and may not speak"
		return decision
	}

	switch session.Mode {
	case "practice":
		decision.Role = ControllerDriving
		decision.Reason = "practice is at or below this stage"
		return decision
	case "screening":
		if reach < rolloutOrder[RolloutScreeningPilot] {
			// Observing rather than off: a screening session under a practice
			// rollout is exactly the interview worth shadowing, and shadowing
			// it costs the candidate nothing because nothing it produces can
			// be spoken.
			decision.Role = ControllerObserving
			decision.Reason = "screening is above this stage, so the controller observes only"
			return decision
		}
		if missing := policy.Screening.Missing(); len(missing) > 0 {
			decision.Role = ControllerObserving
			decision.Reason = fmt.Sprintf(
				"screening is gated and %d condition(s) are unmet: %v", len(missing), missing)
			return decision
		}
		decision.Role = ControllerDriving
		decision.Reason = "screening is at this stage and every gate is satisfied"
		return decision
	default:
		decision.Reason = fmt.Sprintf("%q is not a mode the rollout knows", session.Mode)
		return decision
	}
}

// DefaultRolloutPolicy is what a deployment that has configured nothing runs.
//
// current-only, with every screening gate false. A default that enabled
// anything would mean a deployment acquires the controller by upgrading, and
// the first person to find out would be a candidate.
func DefaultRolloutPolicy() RolloutPolicy {
	return RolloutPolicy{Version: RolloutStageVersion, Stage: RolloutCurrentOnly}
}
