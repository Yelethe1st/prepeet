package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
)

// The shipped artifacts, checked against the validators contentctl actually
// wires.
//
// This gap had already opened and nothing in the repository could see it.
// interview.ParsePlan was tightened to require plan schema 2.0 and wired in as
// the plan validator, while all five shipped plan artifacts stayed at 1.0. The
// loader's own integration test runs the real directory but passes no
// validators at all, so it went on passing. The break was only reachable
// through a deploy.
//
// The validator map is built here rather than shared, because content must not
// import the contexts that read its artifacts (ADR-0005) and the composition
// root is the one place that may know all of them. That is also why this test
// lives beside main.go: it is testing this command's composition.

const (
	publishedDir = "../../../intelligence/artifacts"
	// proposedDir holds artifacts authored but not yet approved. A plan is a
	// material change type, so publishing one needs an evaluation report over
	// its exact bytes and a named approver who is not its author. Neither can
	// be produced by writing a file.
	proposedDir = "../../../intelligence/artifacts-proposed"
)

type shippedArtifact struct {
	Path          string
	Type          string          `json:"type"`
	Reference     string          `json:"reference"`
	Version       string          `json:"version"`
	SchemaVersion string          `json:"schema_version"`
	Body          json.RawMessage `json:"body"`
}

func artifactsUnder(t *testing.T, root string) []shippedArtifact {
	t.Helper()
	var found []shippedArtifact
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".json") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var artifact shippedArtifact
		if err := json.Unmarshal(raw, &artifact); err != nil {
			t.Fatalf("%s does not decode: %v", path, err)
		}
		artifact.Path = path
		found = append(found, artifact)
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
	return found
}

func TestEveryShippedArtifactSatisfiesTheValidatorContentctlWiresForIt(t *testing.T) {
	// What a fresh environment does on its first deploy. An artifact its own
	// validator refuses cannot enter the registry, and the type it belongs to
	// is then simply absent: no rubric means evaluation cannot run, no plan
	// means the controller cannot start.
	//
	// Superseded schema versions are exempt and are checked separately below.
	// They stay on disk because a session pins its plan by digest, so the file
	// is the only readable record of what a historical session ran.
	validators := artifactValidators()
	current := currentSchemaVersions()

	for _, artifact := range artifactsUnder(t, publishedDir) {
		validate, checked := validators[artifact.Type]
		if !checked {
			continue
		}
		if want, known := current[artifact.Type]; known && artifact.SchemaVersion != want {
			continue // superseded; see the test below
		}
		if err := validate(artifact.Body); err != nil {
			t.Errorf("%s would fail contentctl and take the artifacts sorted after it with it: %v",
				artifact.Path, err)
		}
	}
}

func TestASupersededArtifactHasItsReplacementAuthored(t *testing.T) {
	// The honest statement of where the plan migration stands.
	//
	// Five plans ship at schema 1.0 and the validator requires 2.0, so a fresh
	// registry cannot publish a plan today. The replacements are written and
	// validated under artifacts-proposed, and what stands between them and the
	// published tree is an approval a person has to give, not work.
	//
	// This test fails if a superseded artifact loses its replacement, which is
	// the state where the gap stops being a pending approval and becomes an
	// environment that cannot run interviews with nothing authored to fix it.
	current := currentSchemaVersions()
	proposed := map[string]bool{}
	for _, artifact := range artifactsUnder(t, proposedDir) {
		proposed[artifact.Reference] = true
	}

	superseded := 0
	for _, artifact := range artifactsUnder(t, publishedDir) {
		want, known := current[artifact.Type]
		if !known || artifact.SchemaVersion == want {
			continue
		}
		superseded++
		if !proposed[artifact.Reference] {
			t.Errorf("%s is schema %s, the current schema is %s, and nothing is authored "+
				"to replace it: a fresh environment cannot publish %s at all",
				artifact.Path, artifact.SchemaVersion, want, artifact.Reference)
		}
	}
	t.Logf("%d superseded artifacts, each with an authored replacement awaiting publication approval",
		superseded)
}

func TestEveryProposedArtifactPublishesUnderTodaysValidators(t *testing.T) {
	// An approval is a person's decision, and it should not also be the moment
	// anybody finds out the file does not parse. Whatever is waiting on a
	// signature must be publishable the second the signature arrives.
	validators := artifactValidators()
	proposals := artifactsUnder(t, proposedDir)
	if len(proposals) == 0 {
		t.Skip("nothing is awaiting approval")
	}
	for _, artifact := range proposals {
		validate, checked := validators[artifact.Type]
		if !checked {
			continue
		}
		if err := validate(artifact.Body); err != nil {
			t.Errorf("%s is waiting for approval and would not publish: %v", artifact.Path, err)
		}
	}
}

func TestAnArtifactsEnvelopeAgreesWithItsFilename(t *testing.T) {
	// The filename is what a person reads and the envelope is what publishes.
	// A file named @2.0.0 carrying version 1.0.0 would publish the old version
	// under a name that says otherwise, and the registry would be right while
	// every human reading the tree was wrong.
	for _, root := range []string{publishedDir, proposedDir} {
		for _, artifact := range artifactsUnder(t, root) {
			base := filepath.Base(artifact.Path)
			if !strings.HasSuffix(base, "@"+artifact.Version+".json") {
				t.Errorf("%s carries version %q", artifact.Path, artifact.Version)
			}
			if artifact.Type == "" || artifact.Reference == "" || artifact.SchemaVersion == "" {
				t.Errorf("%s is missing type, reference or schema_version", artifact.Path)
			}
		}
	}
}

// proposedDigests pins the exact bytes awaiting a publication approval.
//
// An approval is over bytes, not over a filename. The policy requires an
// evaluation report covering exactly the artifact being published, so a file
// edited after somebody approved it is a different artifact wearing an
// approval it never received.
//
// These are the digests to quote in that approval, and this test fails the
// moment a proposed plan changes underneath one. That failure is the point:
// the correct response is a fresh approval, never an updated constant.
var proposedDigests = map[string]string{
	"plan/shape_behavioural": "sha256:8cf7e6dec0233b7d0e272dc1dd7614265724301dd09f2def991dc95e16a7cb82",
	"plan/shape_case":        "sha256:4dd3d48172a70d9dc7a373f5976ed126e717d9fe5cd9837ee4eba824c0667720",
	"plan/shape_panel":       "sha256:5077c57e88f95437930104e8faeaf1c927ee0c971631ed3126845f297b768003",
	"plan/shape_screen":      "sha256:529020c8b34065ca1663419eb282d9082749dfcb5fb71d2a6015fd602aaf4746",
	"plan/shape_technical":   "sha256:365bce83bd744d203b5c6c355b4e72b1d86981b478b288ea0fabd9e06e7d0880",
	// The rich rubric and the routed policy (model-backed-evaluation.md,
	// Phases 1a and 2). Published together: the policy routes the evidence
	// and assessment stages to the deployment default and the rubric is
	// what those stages read anchors from. Until they land, every session
	// pins 1.1.0 and 1.0.0 and evaluates at the deterministic floor.
	"rubric/practice-default": "sha256:933c41f2e1f0d62ecbd6c8eadacfda53d81a18bad4e9063346500d06eb081a9d",
	"policy/practice-default": "sha256:de7d502a033d263c9346e45ac36a6f47c375df62087360c2e63f6c68cfc9729b",
	// The catalogue, gaining the practice drills (PRC-04). The list was a
	// constant inside the web application, which made adding a drill a
	// deployment and made the coaching's drill keys unverifiable against
	// anything somebody had written down.
	"catalog": "sha256:782c1225a3b980880351a84d39776e291c29cc62c3e760920dd22b7f044a34bd",
}

func TestTheBytesAwaitingApprovalHaveNotMoved(t *testing.T) {
	proposals := artifactsUnder(t, proposedDir)
	if len(proposals) != len(proposedDigests) {
		t.Fatalf("%d proposed artifacts and %d pinned digests",
			len(proposals), len(proposedDigests))
	}
	for _, artifact := range proposals {
		want, pinned := proposedDigests[artifact.Reference]
		if !pinned {
			t.Errorf("%s is awaiting approval and its digest is not pinned",
				artifact.Reference)
			continue
		}
		got, err := content.DigestOf(artifact.Body)
		if err != nil {
			t.Fatalf("%s: %v", artifact.Path, err)
		}
		if got != want {
			t.Errorf("%s has changed since its digest was pinned.\n"+
				"  pinned: %s\n  now:    %s\n"+
				"An approval covers bytes, so this needs a fresh approval rather "+
				"than an updated constant.", artifact.Reference, want, got)
		}
	}
}
