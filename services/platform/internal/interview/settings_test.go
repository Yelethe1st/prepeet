package interview_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// What a session was created with, read once here rather than by an
// anonymous struct in every adapter that wanted one field of it.

func TestASessionsSettingsAreReadFromTheConfigItWasCreatedWith(t *testing.T) {
	// The names the api has always written; renaming one would leave every
	// stored session unreadable.
	settings, err := interview.DecodeSettings([]byte(`{"discipline":"engineering","role":"backend",
		"shape":"standard","minutes":30,"persona":"warm","job_description":"Run Postgres at scale",
		"requirements":[{"requirement_id":"r"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := interview.SessionSettings{Discipline: "engineering", Role: "backend", Shape: "standard",
		Minutes: 30, Persona: "warm", JobDescription: "Run Postgres at scale"}
	if settings != want {
		t.Fatalf("settings = %+v, want %+v", settings, want)
	}
}

func TestAConfigThatIsNotJSONIsAnErrorAndAnEmptyOneIsNoSettings(t *testing.T) {
	if _, err := interview.DecodeSettings([]byte(`not json`)); err == nil {
		t.Fatal("decoded a config that is not JSON")
	}
	settings, err := interview.DecodeSettings([]byte(`{}`))
	if err != nil || settings != (interview.SessionSettings{}) {
		t.Fatalf("settings = %+v, err = %v", settings, err)
	}
}
