package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ADR-0024's delivery: a deploy writes the digests CI built into the release
// file and runs `docker compose up -d`; a rollback is the previous file. The
// release file is the one thing a deploy changes, so it is checked before it
// replaces the running one.

const digest = "@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d"

func completeRelease() string {
	var b strings.Builder
	for _, name := range releaseImages {
		b.WriteString(name + "=ghcr.io/example/" + strings.ToLower(name) + digest + "\n")
	}
	return b.String()
}

func TestACompleteReleaseIsAccepted(t *testing.T) {
	t.Parallel()

	if problems := checkRelease(parseEnv(completeRelease())); len(problems) != 0 {
		t.Fatalf("a complete release was refused: %v", problems)
	}
}

func TestAReleaseMissingAnImageIsRefused(t *testing.T) {
	t.Parallel()

	release := parseEnv(completeRelease())
	delete(release, "PREPEET_API_IMAGE")
	problems := checkRelease(release)
	if len(problems) != 1 || !strings.Contains(problems[0], "PREPEET_API_IMAGE") {
		t.Fatalf("problems = %v, want one naming PREPEET_API_IMAGE", problems)
	}
}

// A tag can move between the check and the pull, so a release names digests.
func TestAReleaseNamingATagIsRefused(t *testing.T) {
	t.Parallel()

	release := parseEnv(completeRelease())
	release["PREPEET_WEB_IMAGE"] = "ghcr.io/example/web:latest"
	problems := checkRelease(release)
	if len(problems) != 1 || !strings.Contains(problems[0], "digest") {
		t.Fatalf("problems = %v, want one about the digest", problems)
	}
}

// An unknown key is most likely a renamed image, which would leave the real
// one at whatever the previous release said.
func TestAReleaseWithAnUnknownKeyIsRefused(t *testing.T) {
	t.Parallel()

	release := parseEnv(completeRelease())
	release["PREPEET_APII_IMAGE"] = "ghcr.io/example/api" + digest
	if problems := checkRelease(release); len(problems) != 1 {
		t.Fatalf("problems = %v, want one naming the unknown key", problems)
	}
}

// Every image a release names is one the compose file uses, and the reverse.
func TestTheReleaseImagesAreTheOnesTheComposeFileReads(t *testing.T) {
	t.Parallel()

	used := map[string]bool{}
	for _, service := range loadProduction(t).Services {
		if name := releaseVariable(service.Image); name != "" {
			used[name] = true
		}
	}
	for _, name := range releaseImages {
		if !used[name] {
			t.Errorf("the release names %s and no service uses it", name)
		}
		delete(used, name)
	}
	for name := range used {
		t.Errorf("a service uses %s and the release does not name it", name)
	}
}

func TestTheExampleReleaseIsComplete(t *testing.T) {
	t.Parallel()

	vars, err := readEnvFile(filepath.Join(repoRoot, singleHostDir, "release.env.example"))
	if err != nil {
		t.Fatal(err)
	}
	if problems := checkRelease(vars); len(problems) != 0 {
		t.Fatalf("release.env.example is not a valid release: %v", problems)
	}
}

func TestTheCommandChecksAReleaseFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	good := filepath.Join(dir, "good.env")
	bad := filepath.Join(dir, "bad.env")
	if err := os.WriteFile(good, []byte(completeRelease()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("PREPEET_API_IMAGE=api:latest\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if code := run([]string{"check-release", good}, &out); code != 0 {
		t.Fatalf("a good release exited %d:\n%s", code, out.String())
	}
	out.Reset()
	if code := run([]string{"check-release", bad}, &out); code != 1 || !strings.Contains(out.String(), "PREPEET_WEB_IMAGE") {
		t.Fatalf("a bad release exited %d:\n%s", code, out.String())
	}
	if code := run([]string{"check-release", filepath.Join(dir, "absent.env")}, &out); code != 1 {
		t.Fatalf("a missing release exited %d, want 1", code)
	}
	if code := run(nil, &out); code != 2 {
		t.Fatalf("no arguments exited %d, want 2", code)
	}
}
