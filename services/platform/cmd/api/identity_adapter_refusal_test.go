package main

import (
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
)

/*
Two denials that both answer 403, and only one of which has a way forward.

A capability nobody holds is a dead end. A capability held with stale proof is a
password prompt away. Collapsing them means an interface can only show the dead
end, and somebody has to work out on their own that signing out and in again is
the recovery. The two used to be the same value and no test noticed, which is
why the mapping is now a function rather than four lines inside a method.
*/

func TestAStaleProofTranslatesToStepUpAndNotToForbidden(t *testing.T) {
	adapter := identityAdapter{}

	stale := adapter.refusal(&identity.ForbiddenError{
		Reason: "denied: plan.publish needs authentication within the last 15m",
		StepUp: true,
	})
	if !errors.Is(stale, api.ErrStepUpRequired) {
		t.Errorf("a stale proof became %v, want the step-up refusal", stale)
	}

	unheld := adapter.refusal(&identity.ForbiddenError{
		Reason: "denied: plan.publish is not held by this subject",
	})
	if !errors.Is(unheld, api.ErrForbidden) {
		t.Errorf("an unheld capability became %v, want the plain refusal", unheld)
	}
	if errors.Is(unheld, api.ErrStepUpRequired) {
		t.Error("somebody who will be refused again was offered a reauthentication")
	}
}
