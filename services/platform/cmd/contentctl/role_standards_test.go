package main

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// A role standard is measured against readings that evaluation produced
// under a rubric, for competencies the catalogue named. Nothing at runtime
// checks that the three agree: a standard naming a competency the
// catalogue spells differently would leave that requirement unassessed
// for every candidate forever, and look like a candidate who never
// practised it. So the agreement is checked here, over the files, before
// anybody approves one.

type roleStandardFile struct {
	path string
	body progression.Standard
}

func roleStandardFiles(t *testing.T) []roleStandardFile {
	t.Helper()
	var found []roleStandardFile
	for _, root := range []string{publishedDir, proposedDir} {
		for _, artifact := range artifactsUnder(t, root) {
			if artifact.Type != "role_standard" {
				continue
			}
			var body progression.Standard
			if err := json.Unmarshal(artifact.Body, &body); err != nil {
				t.Fatalf("%s: %v", artifact.Path, err)
			}
			if artifact.Reference != "role-standard/"+body.Role {
				t.Errorf("%s is referenced %q and judges role %q; the reference names its role",
					artifact.Path, artifact.Reference, body.Role)
			}
			found = append(found, roleStandardFile{path: artifact.Path, body: body})
		}
	}
	return found
}

// latestOf answers the newest artifact of one reference across both trees.
func latestOf(t *testing.T, reference string) shippedArtifact {
	t.Helper()
	var latest shippedArtifact
	for _, root := range []string{publishedDir, proposedDir} {
		for _, artifact := range artifactsUnder(t, root) {
			if artifact.Reference == reference && artifact.Version > latest.Version {
				latest = artifact
			}
		}
	}
	if latest.Reference == "" {
		t.Fatalf("no %s artifact in either tree", reference)
	}
	return latest
}

func TestEveryCatalogueRoleHasAStandard(t *testing.T) {
	catalogue, err := catalog.Parse(latestOf(t, catalog.Reference).Body)
	if err != nil {
		t.Fatal(err)
	}
	standards := map[string]bool{}
	for _, file := range roleStandardFiles(t) {
		standards[file.body.Role] = true
	}
	for _, role := range catalogue.Roles {
		if !standards[role.ID] {
			t.Errorf("role %s can be practised and has no standard, so its candidates never see readiness", role.ID)
		}
	}
}

func TestAStandardRequiresExactlyTheCompetenciesItsRoleIsEvaluatedOn(t *testing.T) {
	catalogue, err := catalog.Parse(latestOf(t, catalog.Reference).Body)
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]catalog.Role{}
	for _, role := range catalogue.Roles {
		roles[role.ID] = role
	}
	for _, file := range roleStandardFiles(t) {
		role, known := roles[file.body.Role]
		if !known {
			t.Errorf("%s judges role %q, which the catalogue does not offer", file.path, file.body.Role)
			continue
		}
		if file.body.Discipline != role.Discipline {
			t.Errorf("%s says discipline %q; the catalogue says %q", file.path, file.body.Discipline, role.Discipline)
		}
		// The same derivation evaluation uses to name what it observed.
		want := make([]string, 0, len(role.Competencies))
		for _, name := range role.Competencies {
			want = append(want, catalog.CompetencyID(name))
		}
		got := make([]string, 0, len(file.body.Requirements))
		for _, requirement := range file.body.Requirements {
			got = append(got, requirement.CompetencyID)
		}
		sort.Strings(want)
		sort.Strings(got)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s requires %v; role %s is evaluated on %v", file.path, got, role.ID, want)
		}
	}
}

func TestAStandardsScaleIsItsRubricsScale(t *testing.T) {
	// A target band the rubric never awards can never be met, and a band
	// the standard omits is a reading it reports as incomparable.
	for _, file := range roleStandardFiles(t) {
		rubric, err := evaluation.ParseRubric(latestOf(t, file.body.RubricReference).Body)
		if err != nil {
			t.Fatalf("%s names rubric %s: %v", file.path, file.body.RubricReference, err)
		}
		bands := make([]string, 0, len(rubric.Bands))
		for _, band := range rubric.Bands {
			bands = append(bands, band.ID)
		}
		if strings.Join(bands, ",") != strings.Join(file.body.Bands, ",") {
			t.Errorf("%s orders bands %v; rubric %s awards %v", file.path, file.body.Bands, file.body.RubricReference, bands)
		}
	}
}

func TestContentctlRefusesAnIncoherentRoleStandard(t *testing.T) {
	validate, wired := artifactValidators()["role_standard"]
	if !wired {
		t.Fatal("role standards publish unchecked")
	}
	if err := validate(json.RawMessage(`{"role": "rl_swe", "discipline": "x", "rubric_reference": "r",
		"bands": ["solid"], "requirements": [{"competency_id": "a", "target_band": "strong"}]}`)); err == nil {
		t.Fatal("a target band off the scale was accepted")
	}
}
