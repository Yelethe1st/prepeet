package wiring_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// What evaluation looks for in a session: the competencies of the role it
// was configured for, read through the catalogue. The api completes sessions
// and the worker seals them on a grace expiry, and both read through this,
// so a session is evaluated against the same competencies whichever ended it.

const catalogueBody = `{
  "disciplines": [{"id": "software-engineering", "name": "Software engineering"}],
  "shapes": [{"id": "shape_behavioural", "name": "Behavioural", "description": "Competency questions.", "minutes": [15, 25]}],
  "personas": [{"id": "per_ama", "name": "Ama", "style": "Warm", "voice": "Mid-tone", "description": "Opens with context.", "best_for": "First sessions", "shapes": []}],
  "roles": [{"id": "rl_swe", "discipline": "software-engineering", "title": "Senior Backend Engineer",
    "organisation": "Product company", "competencies": ["Systems design", "Incident response"],
    "shapes": ["shape_behavioural"]}]
}`

type source struct {
	body json.RawMessage
	err  error
}

func (s source) ResolveBody(context.Context, string, string) (json.RawMessage, string, error) {
	return s.body, "sha256:catalogue", s.err
}

func (s source) BodyByDigest(context.Context, string, string) (json.RawMessage, error) {
	return s.body, s.err
}

func competenciesOf(t *testing.T, from source, config string) ([]interview.Competency, error) {
	t.Helper()
	resolve := wiring.CompetenciesFrom(catalog.NewService(from))
	return resolve(context.Background(), interview.Session{Config: json.RawMessage(config)})
}

func TestASessionIsEvaluatedAgainstItsRolesCompetencies(t *testing.T) {
	got, err := competenciesOf(t, source{body: json.RawMessage(catalogueBody)}, `{"role":"rl_swe"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "Systems design" || got[1].Name != "Incident response" {
		t.Fatalf("competencies = %+v", got)
	}
	if got[0].ID != catalog.CompetencyID("Systems design") {
		t.Fatalf("id = %q, want the catalogue's own id for the name", got[0].ID)
	}
}

func TestWithNoRoleToLookForThereIsNothingToEvaluateRatherThanAGuess(t *testing.T) {
	for name, config := range map[string]string{
		"no role":        `{}`,
		"an unknown one": `{"role":"rl_gone"}`,
		"unreadable":     `not json`,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := competenciesOf(t, source{body: json.RawMessage(catalogueBody)}, config)
			if err != nil || got == nil || len(got) != 0 {
				t.Fatalf("got %+v, %v; want none and no error", got, err)
			}
		})
	}
}

func TestACatalogueThatCannotBeReadIsAnErrorNotAnEmptyRole(t *testing.T) {
	// Empty would evaluate the session against nothing and call it done.
	unreachable := errors.New("registry unavailable")
	if _, err := competenciesOf(t, source{err: unreachable}, `{"role":"rl_swe"}`); !errors.Is(err, unreachable) {
		t.Fatalf("err = %v, want the registry's failure", err)
	}
}
