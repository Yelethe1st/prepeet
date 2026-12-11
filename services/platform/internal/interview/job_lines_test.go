package interview_test

import (
	"reflect"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// An advert as the sentences grounding is given. Moved from the api's
// adapter with BuildGrounding, the function whose bound it relies on.

func TestAnAdvertIsReadAsItsSentencesWithoutBulletsOrHeadings(t *testing.T) {
	got := interview.JobLines("The role\n\n- Experience running Postgres at scale\n" +
		"  * Comfortable owning an on-call rotation  \n• Go\n\tYou will design payment systems\n")
	want := []string{
		"Experience running Postgres at scale",
		"Comfortable owning an on-call rotation",
		"You will design payment systems",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lines = %q, want %q", got, want)
	}
	if interview.JobLines("   \n") != nil {
		t.Fatal("an empty advert produced lines")
	}
}
