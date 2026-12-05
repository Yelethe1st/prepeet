package main

import (
	"reflect"
	"testing"
)

// T-12: main defers the stop stack before anything is pushed onto it, so a
// deferred run has to see what is pushed afterwards. With a value receiver it
// did not: nothing was stopped at exit, and pool.Close waited forever on the
// wakeup listener's connection.

func TestADeferredStopStackStopsWhatIsPushedAfterTheDefer(t *testing.T) {
	var order []string
	func() {
		var stops stopStack
		defer stops.run()
		stops.add(func() { order = append(order, "first started") })
		stops.add(func() { order = append(order, "second started") })
	}()

	want := []string{"second started", "first started"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("stopped %v, want %v: last started, first stopped, as defers run", order, want)
	}
}
