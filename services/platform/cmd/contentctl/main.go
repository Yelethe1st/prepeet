// Command contentctl publishes git-authored artifacts into the registry.
//
// ADR-0011's publishing tool: it reads services/intelligence/artifacts -
// content that was reviewed where it was authored, in git - and walks each
// file through the registry's own lifecycle to published. It is not a
// runtime dependency; the api and worker never read a file, only the
// registry rows this tool produced. Run it on deploy and whenever content
// changes: it is idempotent, refuses an edited file wearing an already
// published version number, and prints what it did.
//
// The acting principals arrive by environment - PREPEET_CONTENT_AUTHOR and
// PREPEET_CONTENT_PUBLISHER, two existing accounts - because the audit
// trail's foreign keys insist an actor exists, and they should.
//
// Implements part of CAT-03.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
)

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "contentctl: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	databaseURL := os.Getenv("PREPEET_DATABASE_URL")
	if databaseURL == "" {
		return fmt.Errorf("PREPEET_DATABASE_URL is required")
	}
	author := os.Getenv("PREPEET_CONTENT_AUTHOR")
	publisher := os.Getenv("PREPEET_CONTENT_PUBLISHER")
	if author == "" || publisher == "" || author == publisher {
		return fmt.Errorf("PREPEET_CONTENT_AUTHOR and PREPEET_CONTENT_PUBLISHER must name two distinct accounts")
	}
	dir := "services/intelligence/artifacts"
	if len(os.Args) > 2 && os.Args[1] == "-dir" {
		dir = os.Args[2]
	}

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connecting: %w", err)
	}
	defer pool.Close()

	loader := content.NewLoader(content.NewStore(pool), artifactValidators(), author, publisher)
	outcomes, err := loader.LoadDirectory(ctx, os.DirFS(dir))
	for _, outcome := range outcomes {
		fmt.Printf("%-10s %s@%s\n", outcome.Action, outcome.Reference, outcome.Version)
	}
	return err
}

// artifactValidators maps each artifact type to the reading context's own
// parse.
//
// Here rather than in content, because content must not import the contexts
// that read its artifacts (ADR-0005) and this composition root is the one
// place that may know all of them. A type with no validator publishes
// unchecked.
//
// Extracted from run so a test can exercise the real map against the real
// artifact tree. It had to be: the loader's own integration test passes no
// validators, so a plan validator tightened past every shipped plan went
// unnoticed until it would have broken a deploy.
func artifactValidators() map[string]content.Validator {
	return map[string]content.Validator{
		"catalogue": func(body json.RawMessage) error {
			_, err := catalog.Parse(body)
			return err
		},
		// ICT-05. The plan used to publish unchecked, which was tolerable
		// while it was a list of stage names and is not now that it carries
		// the budgets the controller enforces: an unrunnable plan would be
		// discovered at the moment a candidate joined a room.
		"plan": func(body json.RawMessage) error {
			_, err := interview.ParsePlan(body)
			return err
		},
		"consent_text": func(body json.RawMessage) error {
			_, err := interview.ParseConsent(body)
			return err
		},
		"rubric": func(body json.RawMessage) error {
			_, err := evaluation.ParseRubric(body)
			return err
		},
		"model_policy": func(body json.RawMessage) error {
			_, err := evaluation.ParsePolicy(body)
			return err
		},
		// PRG-02. A standard the calculation would refuse is one every
		// readiness computation would then fail on, for every candidate
		// who practised that role.
		"role_standard": func(body json.RawMessage) error {
			return progression.CheckStandard(body)
		},
		// SCR-02. Checked again when a campaign opens against it, but a
		// disclosure missing an area should not reach published at all:
		// every campaign offered it would then fail to open, naming a
		// document its author believed was finished.
		recruiting.DisclosureArtifactType: func(body json.RawMessage) error {
			_, err := recruiting.ParseDisclosure(body)
			return err
		},
	}
}

// currentSchemaVersions is the schema each artifact type's reader implements
// today.
//
// An artifact at an older schema is history rather than a defect: sessions pin
// artifacts by digest, so a session composed before a migration resolves the
// version it was composed against, and the file is the only readable record of
// what it ran. What matters is that something is authored to replace it, which
// a test asserts.
func currentSchemaVersions() map[string]string {
	return map[string]string{
		"plan": interview.PlanSchemaVersion,
	}
}
