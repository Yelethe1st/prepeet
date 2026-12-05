package privacy

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// The erasure function answers in PostgreSQL error codes, and an operator
// acts on what each one means: a busy session is "wait and rerun", a missing
// plan is "plan first", anything else is a fault to investigate. 55006 is
// also PostgreSQL's own code for unrelated conflicts, so only the function's
// named refusal may read as a busy session.
func TestTheErasuresRefusalsAreNamedForTheOperator(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"a session still running", &pgconn.PgError{Code: "55006", Message: "SESSION_BUSY: still running"}, ErrPracticeRunning},
		{"the locks not available in time", &pgconn.PgError{Code: "55P03"}, ErrPracticeRunning},
		{"no plan", &pgconn.PgError{Code: "55000"}, ErrNoPlan},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := eraseRefusal(c.err); !errors.Is(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}

	for name, fault := range map[string]error{
		"another conflict on the same code": &pgconn.PgError{Code: "55006", Message: "object in use"},
		"not a database error":              errors.New("connection reset"),
	} {
		t.Run(name, func(t *testing.T) {
			got := eraseRefusal(fault)
			if errors.Is(got, ErrPracticeRunning) || errors.Is(got, ErrNoPlan) || !errors.Is(got, fault) {
				t.Fatalf("a fault read as %v", got)
			}
		})
	}
}

func TestAPlanWithoutARunningCountHasNothingRunning(t *testing.T) {
	if running := (Plan{Erase: []Area{{Area: "practice sessions", Amount: 4}}}).Running(); running != 0 {
		t.Fatalf("running = %d", running)
	}
}
