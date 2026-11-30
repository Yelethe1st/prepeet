package interview

import (
	"encoding/json"
	"os"
	"testing"
)

// The agent's recognitions, judged by the validator that will receive them.
//
// The platform refuses a final segment unless every word sits inside it with
// a span of its own, and the recogniser does not promise that: a word can
// come back with no alignment, a start equal to its end, or a final can carry
// no words at all. Each used to become a payload this validator refused,
// which is a sentence missing from the record and from the answer the
// interviewer responds to.
//
// The agent's mapping was tested by asserting it copied attributes, which
// proved nothing about whether the result would be accepted here. So the
// payloads cross over by file: Python writes recognized-segments.json from
// segment_from_recognition, and this test validates every payload in it.
// A mapping change that produces something this side refuses is a red test
// here, before it is a lost sentence in somebody's interview.

// recognizedTablePath is repository-relative because Python writes the file.
const recognizedTablePath = "../../../../packages/contracts/interaction/recognized-segments.json"

type recognizedCase struct {
	Name    string          `json:"name"`
	Payload json.RawMessage `json:"payload"`
}

func recognizedCases(t *testing.T) []recognizedCase {
	t.Helper()
	raw, err := os.ReadFile(recognizedTablePath)
	if err != nil {
		t.Fatalf("read the recognized segment table: %v", err)
	}
	var table struct {
		Cases []recognizedCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatalf("decode the recognized segment table: %v", err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("the recognized segment table has no cases")
	}
	return table.Cases
}

func TestEveryRecognitionTheAgentMapsIsOneThePlatformAccepts(t *testing.T) {
	for _, c := range recognizedCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			if err := validateTranscriptPayload("transcript.segment.final", c.Payload); err != nil {
				t.Fatalf("the platform refuses what the agent would post: %v\n%s", err, c.Payload)
			}
		})
	}
}

func TestAnEstimatedWordIsStillKnownToBeOneAfterItIsRead(t *testing.T) {
	// Delivery measures pauses from word timing, and an estimated word's
	// neighbours are not a pause the candidate took. The mark has to survive
	// the read model or evaluation measures the estimate as though it were
	// heard.
	estimated, aligned := 0, 0
	for _, c := range recognizedCases(t) {
		var payload transcriptPayload
		if err := json.Unmarshal(c.Payload, &payload); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		for _, word := range payload.Words {
			if word.Estimated {
				estimated++
			} else {
				aligned++
			}
		}
	}
	if estimated == 0 || aligned == 0 {
		t.Fatalf("the table should hold both estimated and aligned words; got %d estimated, %d aligned", estimated, aligned)
	}

	encoded, err := json.Marshal(TranscriptWord{Word: "w", StartMs: 1, EndMs: 2, Confidence: 0.9})
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `{"w":"w","start_ms":1,"end_ms":2,"confidence":0.9}` {
		t.Fatalf("an aligned word should encode exactly as it always did, got %s", encoded)
	}
}
