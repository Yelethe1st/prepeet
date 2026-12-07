package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The command line the Makefile and the workflows call. Each mode is one exit
// code and one piece of output, so these check exactly that.

func runWith(t *testing.T, stdin string, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &out)
	return code, out.String()
}

func TestThePullRequestGateIsUnchanged(t *testing.T) {
	t.Parallel()

	code, out := runWith(t, stdlibReport("2020-01-01T00:00:00Z"))
	if code != 0 {
		t.Fatalf("a stdlib advisory failed the pull request gate (exit %d):\n%s", code, out)
	}
	code, _ = runWith(t, configLine+calledFinding("GO-1", "v1.0.0", "github.com/example/lib", "F"))
	if code != 1 {
		t.Fatalf("a called dependency vulnerability passed (exit %d)", code)
	}
}

func TestTheDeployModeRefusesAStaleToolchain(t *testing.T) {
	t.Parallel()

	code, out := runWith(t, stdlibReport("2020-01-01T00:00:00Z"), "-deploy")
	if code != 1 {
		t.Fatalf("a years-old stdlib fix passed the deploy (exit %d):\n%s", code, out)
	}
	code, out = runWith(t, stdlibReport("2020-01-01T00:00:00Z"), "-deploy", "-override", "incident 7")
	if code != 0 || !strings.Contains(out, "incident 7") {
		t.Fatalf("the override did not pass and log (exit %d):\n%s", code, out)
	}
}

func TestAnOverrideOutsideDeployModeIsAMistake(t *testing.T) {
	t.Parallel()

	code, out := runWith(t, configLine, "-override", "x")
	if code != 2 {
		t.Fatalf("-override without -deploy was accepted (exit %d):\n%s", code, out)
	}
}

func TestTheToolchainFixIsPrintedForTheBumpJob(t *testing.T) {
	t.Parallel()

	code, out := runWith(t, stdlibReport("2026-12-01T00:00:00Z"), "-toolchain-fix")
	if code != 0 || out != "1.26.12\n" {
		t.Fatalf("toolchain fix = %q (exit %d), want 1.26.12", out, code)
	}
	code, out = runWith(t, configLine, "-toolchain-fix")
	if code != 0 || out != "" {
		t.Fatalf("a clean report printed %q (exit %d), want nothing", out, code)
	}
}

func TestBumpRewritesTheRepositoryFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(platformGoMod, goMod)
	write(platformDockerfile, dockerfile)

	code, out := runWith(t, "", "bump", "-root", root, "-version", "1.26.12", "-digest", "sha256:dddd")
	if code != 0 {
		t.Fatalf("bump failed (exit %d):\n%s", code, out)
	}
	mod, _ := os.ReadFile(filepath.Join(root, platformGoMod))
	image, _ := os.ReadFile(filepath.Join(root, platformDockerfile))
	if err := agree(mod, image); err != nil {
		t.Fatalf("after the bump the files disagree: %v", err)
	}
	if got, _ := goDirective(mod); got != "1.26.12" {
		t.Fatalf("go directive is %q after the bump", got)
	}
}

func TestBumpWithoutItsArgumentsIsAMistake(t *testing.T) {
	t.Parallel()

	code, _ := runWith(t, "", "bump", "-root", t.TempDir())
	if code != 2 {
		t.Fatalf("bump with no version or digest exited %d, want 2", code)
	}
}

// A bump that cannot rewrite both files rewrites neither, and says why.
func TestBumpOfAMissingRepositoryFails(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	code, out := runWith(t, "", "bump", "-root", root, "-version", "1.26.12", "-digest", "sha256:dddd")
	if code != 1 || !strings.Contains(out, "go.mod") {
		t.Fatalf("bump of an empty directory exited %d:\n%s", code, out)
	}

	if err := os.MkdirAll(filepath.Join(root, "services", "platform"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, platformGoMod), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _ = runWith(t, "", "bump", "-root", root, "-version", "1.26.12", "-digest", "sha256:dddd")
	mod, _ := os.ReadFile(filepath.Join(root, platformGoMod))
	if code != 1 || string(mod) != goMod {
		t.Fatalf("bump with no Dockerfile exited %d and left go.mod as:\n%s", code, mod)
	}

	code, _ = runWith(t, "", "bump", "-root", root, "-version", "1.26", "-digest", "sha256:dddd")
	if code != 1 {
		t.Fatalf("bump to a non-patch version exited %d, want 1", code)
	}
}

func TestAnUnknownFlagOrNoReportIsNotAPass(t *testing.T) {
	t.Parallel()

	if code, _ := runWith(t, configLine, "-nonsense"); code != 2 {
		t.Errorf("an unknown flag exited %d, want 2", code)
	}
	if code, _ := runWith(t, "", "bump", "-nonsense"); code != 2 {
		t.Errorf("an unknown bump flag exited %d, want 2", code)
	}
	if code, _ := runWith(t, "", "-deploy"); code != 1 {
		t.Errorf("a deploy with no report exited %d, want 1", code)
	}
}

func TestADeployInsideTheGracePasses(t *testing.T) {
	t.Parallel()

	recent := time.Now().Add(-24 * time.Hour).Format(time.RFC3339)
	if code, out := runWith(t, stdlibReport(recent), "-deploy"); code != 0 {
		t.Fatalf("a day-old fix refused the deploy (exit %d):\n%s", code, out)
	}
}
