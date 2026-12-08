package evaluation_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
)

// The sealed input is what every later reading of a session is judged
// against: the review, the results page and the requirements route all
// decode it. A document that does not decode must be an error, never an
// empty input that would make the session look as if nothing was said.

func TestASealedInputDecodesIntoTheTurnsItSealed(t *testing.T) {
	input, err := evaluation.DecodeSealedInput([]byte(`{
		"session_id": "ses-1",
		"competencies": [{"id": "systems-design", "name": "Systems design"}],
		"turns": [{"sequence": 1, "speaker": "candidate"}]
	}`))
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}
	if input.SessionID != "ses-1" || len(input.Competencies) != 1 || input.Competencies[0].ID != "systems-design" ||
		len(input.Turns) != 1 || input.Turns[0].Speaker != "candidate" {
		t.Fatalf("input = %+v", input)
	}
}

func TestASealedInputThatDoesNotDecodeIsAnErrorNotAnEmptySession(t *testing.T) {
	for name, body := range map[string]string{
		"not JSON":        `sealed`,
		"the wrong shape": `{"turns": "one"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if input, err := evaluation.DecodeSealedInput([]byte(body)); err == nil {
				t.Fatalf("decoded %q into %+v", body, input)
			}
		})
	}
}
