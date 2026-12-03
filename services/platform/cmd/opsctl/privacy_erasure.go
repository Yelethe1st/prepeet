package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
)

// SEC-06's operator half (DEC-38): plan a deletion and review it, then
// erase. Two commands rather than one so the plan is read by a person
// before anything irreversible happens; erase refuses a deletion nobody
// planned.

// planDeletion runs `opsctl privacy plan <request-id>`.
func planDeletion(ctx context.Context, store *privacy.Store, operator string, args []string) error {
	requestID, err := requestArgument(args, "plan")
	if err != nil {
		return err
	}
	plan, err := store.PlanDeletion(ctx, operator, requestID)
	if err != nil {
		return err
	}
	fmt.Print(planLines(plan))
	return nil
}

// eraseDeletion runs `opsctl privacy erase <request-id>`.
func eraseDeletion(ctx context.Context, store *privacy.Store, operator string, args []string) error {
	requestID, err := requestArgument(args, "erase")
	if err != nil {
		return err
	}
	files, err := candidateFiles(ctx)
	if err != nil {
		return err
	}
	report, err := store.EraseDeletion(ctx, operator, requestID, files)
	if err != nil {
		return err
	}
	fmt.Print(reportLines(report))
	return nil
}

func requestArgument(args []string, command string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("%s needs one request id\n%s", command, usage)
	}
	if _, err := id.Parse(args[0]); err != nil {
		return "", fmt.Errorf("the request is a request id, not %q", args[0])
	}
	return args[0], nil
}

// s3Files empties a person's storage prefix through the deployment's
// object store, read from the same configuration the api and worker use.
type s3Files struct {
	store *objectstore.S3Store
}

func (f s3Files) EmptyCandidate(ctx context.Context, personID string) (int, error) {
	prefix, err := objectstore.CandidatePrefix(personID)
	if err != nil {
		return 0, err
	}
	return objectstore.EmptyPrefix(ctx, f.store, prefix)
}

func candidateFiles(ctx context.Context) (s3Files, error) {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return s3Files{}, err
	}
	if cfg.S3Bucket == "" {
		// Without a bucket the files cannot be shown gone, and erasing the
		// rows alone would answer the request on a claim nobody checked.
		return s3Files{}, fmt.Errorf("PREPEET_S3_BUCKET is required to erase: the person's files must be deleted and shown gone")
	}
	store, err := objectstore.NewS3Store(ctx, objectstore.S3Config{
		Endpoint: cfg.S3Endpoint, Region: cfg.S3Region, Bucket: cfg.S3Bucket,
		AccessKey: cfg.S3AccessKey, SecretKey: cfg.S3SecretKey,
		UsePathStyle: cfg.S3UsePathStyle,
	})
	if err != nil {
		return s3Files{}, fmt.Errorf("object storage is not usable: %w", err)
	}
	return s3Files{store: store}, nil
}

// planLines renders a plan for the operator to read before erasing.
func planLines(plan privacy.Plan) string {
	var out strings.Builder
	fmt.Fprintf(&out, "Deletion %s for person %s\n\nWill erase:\n", plan.RequestID, plan.PersonID)
	for _, area := range plan.Erase {
		fmt.Fprintf(&out, "  %6d  %s\n", area.Amount, area.Area)
	}
	out.WriteString("  and every file under their storage prefix\n\nWill keep:\n")
	for _, area := range plan.Keep {
		fmt.Fprintf(&out, "  %6d  %s\n", area.Amount, area.Area)
	}
	for _, reason := range privacy.Kept {
		fmt.Fprintf(&out, "  - %s\n", reason)
	}
	if running := plan.Running(); running > 0 {
		fmt.Fprintf(&out, "\nWAIT: %d practice session(s) still running; erase refuses until they finish.\n", running)
	} else {
		fmt.Fprintf(&out, "\nReviewed? Run: opsctl privacy erase %s\n", plan.RequestID)
	}
	return out.String()
}

// reportLines renders what an erasure did.
func reportLines(report privacy.Report) string {
	var out strings.Builder
	fmt.Fprintf(&out, "Deletion %s complete.\nErased:\n", report.RequestID)
	for _, area := range report.Erased {
		fmt.Fprintf(&out, "  %6d  %s\n", area.Amount, area.Area)
	}
	fmt.Fprintf(&out, "  %6d  stored files, listed empty afterwards\n", report.Objects)
	out.WriteString("The person has been told what was kept and why.\n")
	return out.String()
}
