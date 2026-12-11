package interview_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The pins a session's bundle records, read once here rather than by a copy
// of the wire shape in every adapter that needed one of them.

func TestABundleIsReadAsTheArtifactsItPinnedInOrder(t *testing.T) {
	pins, err := interview.DecodePins([]byte(`{"session_id":"s","pinned_inputs":[
		{"artifact_type":"catalogue","reference":"catalogue/default","version":"3","digest":"sha256:c"},
		{"artifact_type":"plan","reference":"plan/shape","version":"1.2.0","digest":"sha256:p"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := interview.Pins{
		{ArtifactType: "catalogue", Reference: "catalogue/default", Version: "3", Digest: "sha256:c"},
		{ArtifactType: "plan", Reference: "plan/shape", Version: "1.2.0", Digest: "sha256:p"},
	}
	if len(pins) != len(want) || pins[0] != want[0] || pins[1] != want[1] {
		t.Fatalf("pins = %+v", pins)
	}
}

func TestTheFirstPinOfATypeIsFoundAndAnAbsentTypeIsSaidSo(t *testing.T) {
	pins := interview.Pins{
		{ArtifactType: "rubric", Digest: "sha256:r1"},
		{ArtifactType: "rubric", Digest: "sha256:r2"},
	}
	if pin, ok := pins.Find("rubric"); !ok || pin.Digest != "sha256:r1" {
		t.Fatalf("Find(rubric) = %+v, %v", pin, ok)
	}
	if _, ok := pins.Find("plan"); ok {
		t.Fatal("found a plan the bundle never pinned")
	}
}

func TestABundleThatIsNotJSONIsAnError(t *testing.T) {
	if _, err := interview.DecodePins([]byte(`not json`)); err == nil {
		t.Fatal("decoded a bundle that is not JSON")
	}
	// A bundle composed before pins existed pins nothing, and that is an
	// answer rather than a failure: each caller decides what an absent pin
	// means for it.
	pins, err := interview.DecodePins([]byte(`{}`))
	if err != nil || len(pins) != 0 {
		t.Fatalf("pins = %+v, err = %v", pins, err)
	}
}
