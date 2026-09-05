package main

import (
	"context"
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// Every event the platform produces has a decision recorded about it.
//
// The router dead letters an unregistered type rather than marking it
// delivered, which is the right direction to fail in: the alternative loses
// events silently the day somebody adds a producer and forgets the consumer.
//
// What that catches is exactly what happened here. A session reaching ready
// published an event nobody had routed, it retried ten times, died, and raised
// a backlog alarm for something that was not broken and had only never been
// said. An event with no consumer is a legitimate state; it has to be stated.
//
// So this test walks the types the platform actually publishes and asserts a
// decision exists for each. It is the cheap version of finding out from an
// operator's alarm nine hours later.

// producedEventTypes are the types something in the platform publishes today.
//
// Written down rather than discovered by reflection, because the point is to
// make adding a producer without a route a visible edit to this list rather
// than an omission that shows up in an alert.
var producedEventTypes = []string{
	"candidate.document_uploaded.v1",
	"evaluation.completed.v1",
	"evaluation.failed.v1",
	"interview.session_completed.v1",
	"interview.session_created.v1",
	"interview.session_interrupted.v1",
	"interview.session_ready.v1",
	"interview.session_started.v1",
	"review.decision_recorded.v1",
}

func TestEveryProducedEventHasARouteOrAStatedReason(t *testing.T) {
	// Every handler wired, which is the deployment that serves every queue.
	// A type unrouted here is unrouted everywhere.
	handler := outbox.HandlerFunc(func(context.Context, outbox.Pending) error { return nil })
	router := routes(handler, handler, handler, handler, handler, handler, handler)

	for _, eventType := range producedEventTypes {
		t.Run(eventType, func(t *testing.T) {
			err := router.Deliver(context.Background(), outbox.Pending{
				ID: "01a06d36-dd23-7000-a8fa-a8fbfdfdf2d0", Type: eventType, SchemaVersion: "1.0",
			})
			if errors.Is(err, outbox.ErrNoRoute) {
				t.Fatalf("%s is produced and nothing says what happens to it, so it will "+
					"dead letter and raise a backlog alarm for an omission rather than a fault",
					eventType)
			}
			if err != nil {
				t.Fatalf("delivering %s: %v", eventType, err)
			}
		})
	}
}

func TestAnEventNobodyProducesStillFails(t *testing.T) {
	// The property that makes the test above worth anything. If the router
	// answered anything for an unknown type, registering nothing would pass.
	handler := outbox.HandlerFunc(func(context.Context, outbox.Pending) error { return nil })
	router := routes(handler, handler, handler, handler, handler, handler, handler)

	err := router.Deliver(context.Background(), outbox.Pending{
		ID: "01a06d36-dd23-7000-a8fa-a8fbfdfdf2d0", Type: "nothing.produces.this.v1",
		SchemaVersion: "1.0",
	})
	if !errors.Is(err, outbox.ErrNoRoute) {
		t.Fatalf("err = %v, want the router to refuse a type nobody decided about", err)
	}
}
