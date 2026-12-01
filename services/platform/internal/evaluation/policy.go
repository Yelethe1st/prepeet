package evaluation

// The model policy: EVL-07's half of ADR-0019.
//
// A policy names the stages the pipeline may run, says which the result
// cannot do without, and gives each a budget in the cost units the RPC
// contract already reports. It is a pinned artifact like the rubric, so
// what a session was allowed to spend is answerable forever from the
// session itself rather than from whatever is configured today.
//
// The rule the budget serves is ADR-0019's: exhaustion never degrades a
// required result silently. A required stage's budget is checked when it
// is set, not when it runs out - a required stage that could not run is a
// publication bug, refused at parse. An optional stage that cannot afford
// to run is omitted, and the omission is recorded and shown in words.

import (
	"encoding/json"
	"errors"
	"fmt"
)

// PolicyReference is the platform default every practice session pins.
const PolicyReference = "policy/practice-default"

// ErrPolicyIncoherent refuses a policy that cannot govern a pipeline.
var ErrPolicyIncoherent = errors.New("evaluation: the model policy document is incoherent")

// PolicySchemaVersion is the schema the reader implements today: stages
// with budgets, and a route per model-backed stage. A 1.0 body (stages
// only) still parses, because a session composed before routes existed is
// judged by the floors, which is what an unrouted stage means.
const PolicySchemaVersion = "2.0"

// The deterministic floors a route may fall back to, named as the policy
// names them. A fallback that is not a floor and not another route is a
// promise nothing can keep.
const (
	FloorEvidence    = "evidence-1"
	FloorAggregation = "aggregate-1"
	// The coaching floor is whatever Coach is, by reference rather than by a
	// second spelling: this said coaching-1 for as long after coaching-2
	// replaced it as nothing routed coaching, and the first policy that did
	// was refused for falling back to the floor that actually runs.
	FloorCoaching = CoachingVersion
)

// StageAssessment is the cognitive assessor's stage: optional, routed, and
// falling back to aggregate-1 when it cannot run.
const StageAssessment = "assessment"

// Policy is one parsed, coherent model policy.
type Policy struct {
	SchemaVersion string        `json:"schema_version"`
	Stages        []StagePolicy `json:"stages"`
	// Routes per stage, by stage id. A stage with no route runs
	// deterministically; a stage with one asks the named route first and
	// the fallback when it does not answer.
	Routes map[string]StageRoute `json:"routes"`
}

// StageRoute is where one stage's model work goes.
//
// Primary names a route the deployment configures by that name; the
// artifact carries no credential and no host, and refuses one that tries
// (see ParsePolicy). Fallback is a deterministic floor or another route.
type StageRoute struct {
	Primary         string  `json:"primary"`
	Fallback        string  `json:"fallback"`
	TimeoutSeconds  float64 `json:"timeout_seconds"`
	MaxOutputTokens int     `json:"max_output_tokens"`
	PromptVersion   string  `json:"prompt_version"`
}

// The floor each routed stage may name. Stated per stage rather than as
// one list, because an evidence stage falling back to the aggregator is a
// route to nowhere.
var stageFloors = map[string]string{
	StageEvidence:   FloorEvidence,
	StageAssessment: FloorAggregation,
	StageCoaching:   FloorCoaching,
}

// StagePolicy is one stage's standing.
type StagePolicy struct {
	ID string `json:"id"`
	// Required stages produce the result; optional stages add to it.
	Required bool `json:"required"`
	// BudgetUnits is what this stage may spend, in the cost units the
	// capability contract reports on every response.
	BudgetUnits int `json:"budget_units"`
}

// ParsePolicy decodes and coheres a policy document. The loader runs this
// as the artifact's validating step, so an incoherent policy never
// publishes.
func ParsePolicy(body []byte) (Policy, error) {
	var policy Policy
	if err := json.Unmarshal(body, &policy); err != nil {
		return Policy{}, fmt.Errorf("%w: %v", ErrPolicyIncoherent, err)
	}
	if len(policy.Stages) == 0 {
		return Policy{}, fmt.Errorf("%w: a policy with no stages governs nothing", ErrPolicyIncoherent)
	}
	seen := map[string]bool{}
	for _, stage := range policy.Stages {
		switch {
		case stage.ID == "":
			return Policy{}, fmt.Errorf("%w: a stage without a name", ErrPolicyIncoherent)
		case seen[stage.ID]:
			return Policy{}, fmt.Errorf("%w: stage %q appears twice", ErrPolicyIncoherent, stage.ID)
		case stage.BudgetUnits < 0:
			return Policy{}, fmt.Errorf("%w: stage %q has a negative budget", ErrPolicyIncoherent, stage.ID)
		case stage.Required && stage.BudgetUnits == 0:
			// A required stage with nothing to spend could never run, and
			// the result it is required for could never be produced.
			return Policy{}, fmt.Errorf(
				"%w: stage %q is required and budgeted nothing", ErrPolicyIncoherent, stage.ID)
		}
		seen[stage.ID] = true
	}
	switch policy.SchemaVersion {
	case "", "1.0":
		if len(policy.Routes) > 0 {
			return Policy{}, fmt.Errorf("%w: routes need schema %s", ErrPolicyIncoherent, PolicySchemaVersion)
		}
	case PolicySchemaVersion:
		if err := cohereRoutes(body, policy, seen); err != nil {
			return Policy{}, err
		}
	default:
		return Policy{}, fmt.Errorf("%w: schema %q has no reader", ErrPolicyIncoherent, policy.SchemaVersion)
	}
	return policy, nil
}

// cohereRoutes holds every route to a stage that exists, a primary and a
// fallback that mean something, bounds that can be enforced, and the
// absence of anything a deployment should be supplying instead.
func cohereRoutes(body []byte, policy Policy, stages map[string]bool) error {
	// The raw routes, so a field the type does not carry is still seen: a
	// key or a host in an artifact would be published, versioned and
	// digested, which is the one place a secret must never be.
	var raw struct {
		Routes map[string]map[string]json.RawMessage `json:"routes"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return fmt.Errorf("%w: %v", ErrPolicyIncoherent, err)
	}
	for stage, fields := range raw.Routes {
		for _, forbidden := range []string{"api_key", "key", "secret", "base_url", "url", "endpoint", "host"} {
			if _, present := fields[forbidden]; present {
				return fmt.Errorf("%w: route %q carries %q; credentials and hosts are deployment configuration", ErrPolicyIncoherent, stage, forbidden)
			}
		}
	}
	for stage, route := range policy.Routes {
		if !stages[stage] {
			return fmt.Errorf("%w: route for stage %q, which the policy does not budget", ErrPolicyIncoherent, stage)
		}
		if route.Primary == "" {
			return fmt.Errorf("%w: stage %q's route names no primary", ErrPolicyIncoherent, stage)
		}
		if route.Fallback == "" {
			return fmt.Errorf("%w: stage %q's route names no fallback", ErrPolicyIncoherent, stage)
		}
		if floor, has := stageFloors[stage]; has && route.Fallback != floor {
			if _, another := policy.Routes[route.Fallback]; !another {
				return fmt.Errorf("%w: stage %q falls back to %q, which is neither its floor %q nor another route", ErrPolicyIncoherent, stage, route.Fallback, floor)
			}
		}
		if route.TimeoutSeconds <= 0 {
			return fmt.Errorf("%w: stage %q's route has no time", ErrPolicyIncoherent, stage)
		}
		if route.MaxOutputTokens <= 0 {
			return fmt.Errorf("%w: stage %q's route bounds no output", ErrPolicyIncoherent, stage)
		}
		if route.PromptVersion == "" {
			return fmt.Errorf("%w: stage %q's route names no prompt version; what was asked is provenance", ErrPolicyIncoherent, stage)
		}
	}
	return nil
}

// Route answers where one stage's model work goes, and whether the policy
// routes it at all. Unrouted means deterministic.
func (p Policy) Route(stage string) (StageRoute, bool) {
	route, found := p.Routes[stage]
	return route, found
}

// Routed reports whether any stage of this policy asks a model.
func (p Policy) Routed() bool {
	return len(p.Routes) > 0
}

// Stage answers one stage's standing: whether it is required, what it may
// spend, and whether the policy names it at all. An unnamed stage is
// unknown rather than unlimited - a stage nobody budgeted for must not
// spend by default.
func (p Policy) Stage(id string) (required bool, budgetUnits int, known bool) {
	for _, stage := range p.Stages {
		if stage.ID == id {
			return stage.Required, stage.BudgetUnits, true
		}
	}
	return false, 0, false
}

// PolicyPin is the policy exactly as a session's bundle pinned it.
type PolicyPin struct {
	Reference string
	Version   string
	Digest    string
	Body      json.RawMessage
}
