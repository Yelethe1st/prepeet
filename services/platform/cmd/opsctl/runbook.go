package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The operational readiness check for the structured controller.
//
// What this is for: answering "could a real practice interview run through the
// controller right now, and if not, what exactly is missing" without running
// one and without writing anything.
//
// What it deliberately is not: a way to make the answer yes. It inserts no
// rows, publishes no artifact and approves nothing. Every prerequisite it
// checks is somebody's decision, and a tool that could satisfy them would be a
// tool for manufacturing the appearance of those decisions having been made.
//
// The distinction matters because the temptation is real and the failure is
// invisible afterwards. A seeded session with a hand-written plan row looks
// exactly like a session that ran, and six months later nobody can tell which
// happened.

// readiness is one prerequisite and whether it is met.
type readiness struct {
	Name string
	Met  bool
	// Detail says what is true, in the terms somebody would fix it in.
	Detail string
	// Owner is who can satisfy it. Every unmet prerequisite here is a person's
	// decision rather than an engineering task, which is the whole point of
	// naming them.
	Owner string
}

// checkReadiness answers whether the structured controller could run.
func checkReadiness(ctx context.Context, pool *pgxpool.Pool) ([]readiness, error) {
	checks := []readiness{}

	plan, planDetail, err := planReadiness(ctx, pool)
	if err != nil {
		return nil, err
	}
	checks = append(checks, readiness{
		Name: "A published plan at the current schema", Met: plan, Detail: planDetail,
		Owner: "a named approver who is not the plan's author (QUA-04)",
	})

	provider := strings.TrimSpace(os.Getenv("PREPEET_LLM_PROVIDER"))
	model := strings.TrimSpace(os.Getenv("PREPEET_LLM_MODEL"))
	checks = append(checks, readiness{
		Name:   "An explicitly selected model route",
		Met:    provider != "" && model != "",
		Detail: routeDetail(provider, model),
		Owner:  "whoever owns the provider terms (DEC-10) and ADR-0019's admissibility",
	})

	profile := strings.TrimSpace(os.Getenv("PREPEET_ROUTE_PROFILE"))
	checks = append(checks, readiness{
		Name:   "A capability profile for that route",
		Met:    profile != "",
		Detail: profileDetail(profile),
		Owner:  "platform, once the route is selected",
	})

	qualification := strings.TrimSpace(os.Getenv("PREPEET_LLM_QUALIFICATION"))
	checks = append(checks, readiness{
		Name:   "A verified qualification record for that route",
		Met:    qualificationVerified(qualification, model),
		Detail: qualificationDetail(qualification, model),
		Owner:  "whoever runs the qualification suite against the selected route, which costs provider calls",
	})

	stage := interview.RolloutStage(strings.TrimSpace(os.Getenv("PREPEET_CONTROLLER_ROLLOUT")))
	driving := interview.DecideRollout(
		interview.RolloutPolicy{Stage: stage},
		interview.SessionFacts{Mode: "practice"},
	)
	checks = append(checks, readiness{
		Name:   "The rollout admits practice",
		Met:    driving.MaySpeak(),
		Detail: fmt.Sprintf("stage %q: %s", driving.Stage, driving.Reason),
		Owner:  "platform, and deliberately last: nothing above this should be enabled first",
	})

	return checks, nil
}

// planReadiness answers whether any published plan runs under the current
// schema.
//
// Read from the registry rather than from the files, because the registry is
// what a session resolves. A file on disk that nobody published is exactly the
// state this check exists to distinguish from a plan that is actually
// available.
func planReadiness(ctx context.Context, pool *pgxpool.Pool) (bool, string, error) {
	registry := content.NewStore(pool)
	all, err := registry.ListByType(ctx, "plan", "")
	if err != nil {
		return false, "", fmt.Errorf("reading published plans: %w", err)
	}
	// Published only. A draft is not a plan a session can resolve, and
	// counting one would report a readiness nobody has.
	var rows []content.Artifact
	for _, row := range all {
		if row.Status == content.StatusPublished {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return false, "no plan is published at all", nil
	}

	runnable := 0
	var schemas []string
	for _, row := range rows {
		if _, err := interview.ParsePlan(row.Body); err == nil {
			runnable++
			continue
		}
		schemas = append(schemas, fmt.Sprintf("%s@%s (schema %s)",
			row.Reference, row.Version, row.SchemaVersion))
	}
	if runnable > 0 {
		return true, fmt.Sprintf("%d of %d published plans run under schema %s",
			runnable, len(rows), interview.PlanSchemaVersion), nil
	}
	return false, fmt.Sprintf(
		"%d published plans and none at schema %s: %s. The migrated plans are "+
			"authored under services/intelligence/artifacts-proposed and need an "+
			"approval, not work",
		len(rows), interview.PlanSchemaVersion, strings.Join(schemas, ", ")), nil
}

func routeDetail(provider, model string) string {
	switch {
	case provider == "" && model == "":
		// Said explicitly because a key is present in some environments and it
		// is the thing somebody would reach for. A credential is not a
		// decision: choosing a route commits cost and data processing under
		// terms somebody has to have signed.
		return "PREPEET_LLM_PROVIDER and PREPEET_LLM_MODEL are unset. An available " +
			"API key is not a provider selection: choosing a route commits cost and " +
			"data processing under terms that have to be signed first"
	case provider == "":
		return "PREPEET_LLM_MODEL is set and PREPEET_LLM_PROVIDER is not"
	case model == "":
		return fmt.Sprintf("provider %q is selected and PREPEET_LLM_MODEL is unset", provider)
	default:
		return fmt.Sprintf("provider %q, model %q", provider, model)
	}
}

func profileDetail(path string) string {
	if path == "" {
		return "PREPEET_ROUTE_PROFILE names no capability profile, so nothing " +
			"states what the route can do and every dispatch would be unchecked"
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("the profile at %s could not be read: %v", path, err)
	}
	var profile interview.ModelCapabilityProfile
	if err := json.Unmarshal(raw, &profile); err != nil {
		return fmt.Sprintf("the profile at %s does not decode: %v", path, err)
	}
	if err := interview.VerifyProfile(profile); err != nil {
		return fmt.Sprintf("the profile at %s is not usable: %v", path, err)
	}
	return fmt.Sprintf("route %q, provider %q, revision %q, approved for %v",
		profile.RouteID, profile.Provider, profile.ModelRevision, profile.ApprovedModes)
}

// qualificationVerified answers whether a record at the path verifies for the
// selected model.
func qualificationVerified(path, model string) bool {
	record, err := readQualification(path)
	if err != nil {
		return false
	}
	return (model == "" || record.RouteID == model || recordRevision(path) == model) &&
		interview.VerifyQualification(record) == nil
}

// recordRevision reads the model revision the record was written for.
//
// The Go record type carries the checks; the revision is read separately
// because it is the suite's own field and the verifier does not need it. A
// record for a different revision is a record for a different route.
func recordRevision(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var revision struct {
		ModelRevision string `json:"model_revision"`
	}
	_ = json.Unmarshal(raw, &revision)
	return revision.ModelRevision
}

func readQualification(path string) (interview.QualificationRecord, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return interview.QualificationRecord{}, err
	}
	var record interview.QualificationRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return interview.QualificationRecord{}, err
	}
	return record, nil
}

// qualificationDetail says what a qualification record establishes, or what
// goes unestablished without one.
func qualificationDetail(path, model string) string {
	if path == "" {
		return "PREPEET_LLM_QUALIFICATION names no record, so nothing demonstrates that " +
			"the route grounds, abstains, resists injection or holds its revision; " +
			"run prepeet_ai.evals.qualify against the route to produce one"
	}
	record, err := readQualification(path)
	if err != nil {
		return fmt.Sprintf("the record at %s could not be read: %v", path, err)
	}
	if err := interview.VerifyQualification(record); err != nil {
		return fmt.Sprintf("the record at %s does not qualify the route: %v", path, err)
	}
	if revision := recordRevision(path); model != "" && revision != model && record.RouteID != model {
		return fmt.Sprintf("the record at %s is for revision %q and the selected model is %q",
			path, revision, model)
	}
	return fmt.Sprintf("route %q demonstrated every check for %s", record.RouteID, record.Mode)
}

// showReadiness prints the readiness check and refuses when anything is unmet.
//
// A non-zero exit on any unmet prerequisite, because this is meant to be run
// before somebody claims the controller is operational and the useful answer
// is a refusal that names what is missing.
func showReadiness(ctx context.Context, pool *pgxpool.Pool) error {
	checks, err := checkReadiness(ctx, pool)
	if err != nil {
		return err
	}

	unmet := 0
	for _, check := range checks {
		mark := "MET "
		if !check.Met {
			mark = "NOT "
			unmet++
		}
		fmt.Printf("%s %s\n", mark, check.Name)
		fmt.Printf("      %s\n", check.Detail)
		if !check.Met {
			fmt.Printf("      needs: %s\n", check.Owner)
		}
	}

	fmt.Println()
	if unmet == 0 {
		fmt.Println("Every prerequisite is met. A structured practice interview can be run.")
		fmt.Println("Running one is still a person starting a session: this command")
		fmt.Println("writes nothing and proves nothing on its own.")
		return nil
	}
	return fmt.Errorf(
		"%d of %d prerequisites are unmet, so no structured interview can run yet. "+
			"Each is a decision rather than a task, and none of them can be satisfied "+
			"by this tool",
		unmet, len(checks))
}

// writeFile is a thin wrapper the tests use to build fixture profiles.
func writeFile(path, body string) error {
	return os.WriteFile(path, []byte(body), 0o600)
}
