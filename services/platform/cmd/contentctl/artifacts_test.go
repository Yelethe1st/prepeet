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
	//
	// Both trees are searched, because a replacement moves from one to the
	// other when it is approved and the guarantee is the same either side of
	// that move: no superseded artifact is left with nothing to succeed it.
	// Searching only the proposed tree made this test fail on the publication
	// it exists to make possible.
	current := currentSchemaVersions()
	replaced := map[string]bool{}
	for _, root := range []string{publishedDir, proposedDir} {
		for _, artifact := range artifactsUnder(t, root) {
			if want, known := current[artifact.Type]; known && artifact.SchemaVersion == want {
				replaced[artifact.Reference] = true
			}
		}
	}

	superseded := 0
	for _, artifact := range artifactsUnder(t, publishedDir) {
		want, known := current[artifact.Type]
		if !known || artifact.SchemaVersion == want {
			continue
		}
		superseded++
		if !replaced[artifact.Reference] {
			t.Errorf("%s is schema %s, the current schema is %s, and nothing is authored "+
				"to replace it: a fresh environment cannot publish %s at all",
				artifact.Path, artifact.SchemaVersion, want, artifact.Reference)
		}
	}
	t.Logf("%d superseded artifacts, each with a schema-current successor authored", superseded)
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
	// The catalogue, gaining the practice drills (PRC-04). The list was a
	// constant inside the web application, which made adding a drill a
	// deployment and made the coaching's drill keys unverifiable against
	// anything somebody had written down.
	//
	// It is the last one waiting, and for a different reason from the others:
	// the evaluation harness records the rubric, the policy and every plan by
	// digest and records no catalogue at all, so report_covers answers false
	// for one. That is an honest refusal rather than a missing approval, and
	// closing it means teaching the harness what a catalogue change does to a
	// candidate's results.
	"catalog": "sha256:782c1225a3b980880351a84d39776e291c29cc62c3e760920dd22b7f044a34bd",

	// The role standards readiness is measured against (PRG-02, DEC-39),
	// one per catalogue role, every competency targeted at solid. The
	// targets are a product judgement nobody has made yet, which is why
	// these wait for a person rather than shipping as a default. They wait
	// on the policy too: role_standard is neither material nor exempt, so
	// the gate asks for an evaluation report the harness cannot produce
	// for one, the catalogue's refusal again.
	"role-standard/rl_cne":   "sha256:92d972effcde49597ff670860c17de239793ad722db4554cd77a63c8e368c2e1",
	"role-standard/rl_em":    "sha256:8bed8e9058a760f10d66991f20ad29669f08357bd7b0b51bf80157a0e81f6cb2",
	"role-standard/rl_fin":   "sha256:5bf8294d47bd80164f455119a427282214622a35e8558ad2f2f09fb84f4288dc",
	"role-standard/rl_pm":    "sha256:76dc3dd4d285376c4c6e64e08608568809ad685f32a610295668691b929f9af1",
	"role-standard/rl_rn":    "sha256:b4977eb27349298334c0d9565e746d170e31cdcc535f6f9543f3b8114de1f145",
	"role-standard/rl_sales": "sha256:9ae713442b5bd931f83e7563d014efd9fa37cd73cb001eb7559de43ddbd02777",
	"role-standard/rl_swe":   "sha256:7107c32f489a535f76b59af5ed56ed444ab9a99ec1be6dc17c26f9e5db1d2a1b",
	"role-standard/rl_teach": "sha256:1d93977ab14268f958bb7223ddbd2a3745083bb96684937145a9c1eafb3eba7d",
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
