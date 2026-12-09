package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
)

// A profile the candidate context refuses has to come back as an error on
// the field that earned it. The settings form puts the message beside the
// input it names, so a refusal on the wrong field points at an input that is
// fine, and a refusal with no field at all reaches the person as "something
// went wrong" for what was a typo in a time zone.

func TestEveryProfileRefusalNamesTheFieldThatEarnedIt(t *testing.T) {
	many := make([]string, 21)
	for i := range many {
		many[i] = "entry"
	}
	long := strings.Repeat("x", 81)
	for name, tc := range map[string]struct {
		profile     api.Profile
		field, code string
	}{
		"too many disciplines":    {api.Profile{Disciplines: many}, "disciplines", "TOO_MANY_ENTRIES"},
		"too many target roles":   {api.Profile{TargetRoles: many}, "target_roles", "TOO_MANY_ENTRIES"},
		"a discipline too long":   {api.Profile{Disciplines: []string{long}}, "disciplines", "ENTRY_TOO_LONG"},
		"a target role too long":  {api.Profile{TargetRoles: []string{"Go", long}}, "target_roles", "ENTRY_TOO_LONG"},
		"career context too long": {api.Profile{CareerContext: strings.Repeat("x", 4001)}, "career_context", "CAREER_CONTEXT_TOO_LONG"},
		"an unknown pressure":     {api.Profile{DefaultPressure: "extreme"}, "default_pressure", "PRESSURE_UNKNOWN"},
		"a duration out of range": {api.Profile{DefaultDurationMinutes: 5}, "default_duration_minutes", "DURATION_OUT_OF_RANGE"},
		"quiet hours past midnight": {
			api.Profile{QuietHours: api.QuietHoursView{StartMinute: 1500, EndMinute: 420, Set: true}},
			"quiet_hours", "QUIET_HOURS_INVALID",
		},
		"a misspelt time zone": {
			api.Profile{QuietHours: api.QuietHoursView{StartMinute: 1320, EndMinute: 420, Zone: "Europe/Londn", Set: true}},
			"quiet_hours.time_zone", "TIME_ZONE_UNKNOWN",
		},
	} {
		t.Run(name, func(t *testing.T) {
			// Refused before anything is stored, so no store is needed.
			adapter := candidateAdapter{service: candidate.NewService(nil)}
			_, err := adapter.SaveProfile(context.Background(), "00000000-0000-7000-8000-000000000001", tc.profile)
			var invalid *api.ErrProfileInvalid
			if !errors.As(err, &invalid) {
				t.Fatalf("err = %v, want a field refusal", err)
			}
			if invalid.Field != tc.field || invalid.Code != tc.code {
				t.Fatalf("refused %s with %s, want %s with %s", invalid.Field, invalid.Code, tc.field, tc.code)
			}
		})
	}
}

func TestAShortUploadIsRefusedByNameNotAsAServerFault(t *testing.T) {
	err := translateDocumentError(fmt.Errorf("%w: stored 10 bytes", candidate.ErrDocumentIncomplete))
	var invalid *api.ErrProfileInvalid
	if !errors.As(err, &invalid) || invalid.Code != "DOCUMENT_INCOMPLETE" || invalid.Field != "size_bytes" {
		t.Fatalf("err = %v, want the short upload refused by name", err)
	}
}
