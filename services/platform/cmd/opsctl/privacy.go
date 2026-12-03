package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yelethe1st/prepeet/services/platform/internal/operations"
	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// SEC-07's operator half: the privacy team reads the queue of people's data
// requests and records progress on each, in words the person will read.
//
// Here for DEC-35's reason. Until SEC-05 and SEC-06 automate assembling an
// export and running a deletion, a named person does that work and records
// the outcome; the request, its deadline and what the person sees are the
// same either way. Every read of the queue is audited before it opens, and
// every step names its recorder in the row itself.

// privacyCommand dispatches `opsctl privacy queue` and `opsctl privacy record`.
func privacyCommand(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	operator := strings.TrimSpace(os.Getenv("PREPEET_OPERATOR"))
	if operator == "" {
		return fmt.Errorf("PREPEET_OPERATOR is required: people's data requests are read and " +
			"answered by a named person")
	}
	store := privacy.NewStore(pool)
	if len(args) == 0 {
		return fmt.Errorf("privacy needs queue, record, purge, plan or erase\n%s", usage)
	}
	switch args[0] {
	case "queue":
		acting := operations.Operator{UserID: operator, RequestID: id.New().String()}
		if err := operations.NewConsole(pool, nil).Observe(ctx, acting, "privacy.data_requests",
			"open data requests"); err != nil {
			return err
		}
		queue, err := store.Queue(ctx, operator)
		if err != nil {
			return err
		}
		fmt.Print(queueLines(queue, time.Now()))
		return nil
	case "plan":
		return planDeletion(ctx, store, operator, args[1:])
	case "erase":
		return eraseDeletion(ctx, store, operator, args[1:])
	case "purge":
		// Copies past their expiry are emptied. Run on a schedule; running it
		// twice changes nothing, because a purged copy is not purged again.
		purged, err := store.PurgeExpired(ctx, operator)
		if err != nil {
			return err
		}
		fmt.Print(purgeLines(purged))
		return nil
	case "record":
		requestID, progress, err := parseRecord(args[1:])
		if err != nil {
			return err
		}
		if err := store.Record(ctx, operator, requestID, progress); err != nil {
			return err
		}
		fmt.Printf("%s: recorded %s; the person sees it now\n", requestID, progress.State)
		return nil
	}
	return fmt.Errorf("privacy needs queue, record, purge, plan or erase, not %q\n%s", args[0], usage)
}

// parseRecord reads `<request-id> <state> [--evidence TEXT] <note...>`.
//
// The note is positional and last, as every reason in this tool is, because
// it is the sentence the person reads and a flag is easy to leave off.
func parseRecord(args []string) (string, privacy.Progress, error) {
	var progress privacy.Progress
	if len(args) == 0 {
		return "", progress, fmt.Errorf("record needs a request id, a state and a note\n%s", usage)
	}
	requestID := args[0]
	if _, err := id.Parse(requestID); err != nil {
		return "", progress, fmt.Errorf("the request is a request id, not %q", requestID)
	}
	if len(args) < 2 {
		return "", progress, fmt.Errorf("record needs a state: in_progress, completed, partly_completed or refused")
	}
	progress.State = privacy.State(args[1])
	rest := args[2:]
	if len(rest) > 0 && rest[0] == "--evidence" {
		if len(rest) < 2 {
			return "", progress, fmt.Errorf("--evidence wants what the person can keep, such as the export's reference")
		}
		progress.Evidence = rest[1]
		rest = rest[2:]
	}
	progress.Note = strings.TrimSpace(strings.Join(rest, " "))
	if progress.Note == "" {
		return "", progress, fmt.Errorf("record needs a note: the sentence the person will read")
	}
	return requestID, progress, nil
}

// queueLines renders the queue, earliest deadline first as the store
// answers it, with how long each has left so an overdue one is unmissable.
func queueLines(queue []privacy.Queued, now time.Time) string {
	if len(queue) == 0 {
		return "No open data requests.\n"
	}
	var out strings.Builder
	for _, request := range queue {
		left := request.DueAt.Sub(now)
		due := fmt.Sprintf("due in %d days", int(left.Hours()/24))
		if left < 0 {
			due = fmt.Sprintf("OVERDUE by %d days", int(-left.Hours()/24))
		}
		fmt.Fprintf(&out, "%s  %-10s  %-16s  %s  (%s)  person %s\n",
			request.ID, request.Kind, request.State, request.DueAt.Format("2006-01-02"), due, request.UserID)
		if request.Detail != "" {
			fmt.Fprintf(&out, "    asked: %s\n", request.Detail)
		}
	}
	return out.String()
}

// purgeLines reports what a purge emptied.
func purgeLines(purged []string) string {
	if len(purged) == 0 {
		return "No expired copies to purge.\n"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Purged %d expired %s:\n", len(purged), map[bool]string{true: "copy", false: "copies"}[len(purged) == 1])
	for _, requestID := range purged {
		fmt.Fprintf(&out, "  %s\n", requestID)
	}
	return out.String()
}
