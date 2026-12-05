package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/internal/operations"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ICT-21's engine comparison, under DEC-41: who takes part.
//
// An operator enrols a person only after they have consented in writing, and
// names where that consent is kept; nobody enrols themselves, and there is
// no screen for it, because the comparison is a study and not a feature.
// Every enrolment and withdrawal is recorded with the operator who made it,
// append-only, so who was put in the study, on whose word, stays answerable.

// studyCommand is one parsed `opsctl study` invocation.
type studyCommand struct {
	action   string // show, enrol or withdraw
	userID   string
	firstArm string
	// note is the consent reference for an enrolment and the person's own
	// request for a withdrawal.
	note string
}

// parseStudy reads `<user>`, `enrol <user> <arm> <consent...>` or
// `withdraw <user> <reason...>`. The free text is positional and last, as
// the other commands here take their reasons, so it cannot be forgotten.
func parseStudy(args []string) (studyCommand, error) {
	command := studyCommand{action: "show"}
	if len(args) > 0 && (args[0] == "enrol" || args[0] == "withdraw") {
		command.action, args = args[0], args[1:]
	}
	if len(args) == 0 {
		return command, fmt.Errorf("study needs a person's user id\n%s", usage)
	}
	if _, err := id.Parse(args[0]); err != nil {
		return command, fmt.Errorf("the participant is a user id, not %q", args[0])
	}
	command.userID, args = args[0], args[1:]

	switch command.action {
	case "enrol":
		if len(args) == 0 || (args[0] != candidate.ArmComposed && args[0] != candidate.ArmNative) {
			return command, fmt.Errorf("an enrolment names the first arm: composed or native")
		}
		command.firstArm, args = args[0], args[1:]
		command.note = strings.TrimSpace(strings.Join(args, " "))
		if command.note == "" {
			return command, fmt.Errorf("an enrolment names where the written consent is kept (DEC-41)")
		}
	case "withdraw":
		command.note = strings.TrimSpace(strings.Join(args, " "))
		if command.note == "" {
			return command, fmt.Errorf("a withdrawal says how they asked to stop")
		}
	}
	return command, nil
}

// studyCommandRun dispatches `opsctl study ...`.
func studyCommandRun(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	operator := strings.TrimSpace(os.Getenv("PREPEET_OPERATOR"))
	if operator == "" {
		return fmt.Errorf("PREPEET_OPERATOR is required: an enrolment is recorded against a named person")
	}
	command, err := parseStudy(args)
	if err != nil {
		return err
	}
	store := candidate.NewStore(pool)
	switch command.action {
	case "enrol":
		if err := store.EnrolInEngineStudy(ctx, command.userID, command.firstArm, command.note, operator); err != nil {
			return err
		}
		fmt.Printf("%s: enrolled, first arm %s; their next practice session takes it\n",
			command.userID, command.firstArm)
		return nil
	case "withdraw":
		if err := store.WithdrawFromEngineStudy(ctx, command.userID, command.note, operator); err != nil {
			return err
		}
		fmt.Printf("%s: withdrawn; their sessions run composed and count as ordinary practice from now\n",
			command.userID)
		return nil
	}
	// Audited before it is read, as every read across people here is.
	acting := operations.Operator{UserID: operator, RequestID: id.New().String()}
	if err := operations.NewConsole(pool, nil).Observe(ctx, acting, command.userID, "engine study enrolment"); err != nil {
		return err
	}
	standing, err := store.EngineStudyEnrolment(ctx, command.userID)
	if err != nil {
		return err
	}
	fmt.Print(studyLines(command.userID, standing))
	return nil
}

// studyLines renders where somebody stands, decoupled from the store so it
// is testable without a database.
func studyLines(userID string, standing candidate.StudyEnrolment) string {
	if standing.EnrolledAt == nil {
		return fmt.Sprintf("%s: not enrolled in the engine study\n", userID)
	}
	var lines strings.Builder
	state := "enrolled"
	if !standing.Enrolled && standing.WithdrawnAt != nil {
		state = "withdrawn " + standing.WithdrawnAt.Format("2006-01-02")
	}
	fmt.Fprintf(&lines, "%s: %s\n", userID, state)
	fmt.Fprintf(&lines, "  enrolled %s by %s, first arm %s\n",
		standing.EnrolledAt.Format("2006-01-02"), standing.OperatorID, standing.FirstArm)
	fmt.Fprintf(&lines, "  consent: %s\n", standing.ConsentReference)
	return lines.String()
}
