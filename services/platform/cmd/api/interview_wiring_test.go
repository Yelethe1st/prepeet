package main

import (
	"reflect"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
)

/*
The composition root, checked whole.

Every pointer on interviewAdapter is something a served endpoint
dereferences without a nil guard, because the guard belongs here: main
either wires a port or the API should not start. A field left out of the
literal costs nothing at startup and then panics on whichever request
first needs it, which is the worst place to find out. The review endpoint
lost its document store exactly that way, and answered a five hundred with
a request id that appeared in no log.

Reflection rather than a field-by-field list on purpose: a new field added
to the struct and forgotten in the constructor is the same defect, and a
hand-written list would not see it.
*/

func TestTheInterviewPortIsWiredWhole(t *testing.T) {
	// A nil pool is enough: every store here holds the handle rather than
	// using it, so what is under test is the wiring and not the database.
	adapter := newInterviewAdapter(config.Config{}, nil, &objectstore.S3Store{}, nil, nil)

	value := reflect.ValueOf(adapter)
	fields := value.Type()
	for i := 0; i < fields.NumField(); i++ {
		field := fields.Field(i)
		switch field.Type.Kind() {
		case reflect.Ptr, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice:
			if value.Field(i).IsNil() {
				t.Errorf("interviewAdapter.%s is nil: main built the port without it, "+
					"so every endpoint that reads it panics on the first request", field.Name)
			}
		}
	}
}
