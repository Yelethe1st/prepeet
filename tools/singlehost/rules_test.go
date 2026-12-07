package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The rules on their own, so each one is shown to refuse what it exists to
// refuse rather than only to pass the file as it stands today.

func TestImagePinning(t *testing.T) {
	t.Parallel()

	pinned := []string{
		"caddy:2.10.2-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d",
		"${PREPEET_API_IMAGE:?set by the release file}",
	}
	for _, image := range pinned {
		if err := imageIsPinned(image); err != nil {
			t.Errorf("imageIsPinned(%q) = %v, want nil", image, err)
		}
	}
	unpinned := []string{"", "caddy:2", "caddy:latest", "${PREPEET_API_IMAGE}", "${OTHER_IMAGE:?x}"}
	for _, image := range unpinned {
		if imageIsPinned(image) == nil {
			t.Errorf("imageIsPinned(%q) passed an image that is not pinned", image)
		}
	}
}

func TestSecretNames(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"PREPEET_S3_SECRET_KEY", "POSTGRES_PASSWORD", "PREPEET_AGENT_TOKEN", "LIVEKIT_KEYS", "PREPEET_LLM_API_KEY", "WALG_S3_PREFIX_CREDENTIALS"} {
		if !looksSecret(key) {
			t.Errorf("looksSecret(%q) = false", key)
		}
	}
	for _, key := range []string{"PORT", "HOSTNAME", "PREPEET_ENVIRONMENT", "PGDATA"} {
		if looksSecret(key) {
			t.Errorf("looksSecret(%q) = true", key)
		}
	}
}

func TestEnvFilesAreReadAsDockerReadsThem(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "x.env")
	content := "# comment\n\nA=1\nB=two words\nC=\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	vars, err := readEnvFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if vars["A"] != "1" || vars["B"] != "two words" || len(vars) != 3 {
		t.Fatalf("readEnvFile = %v", vars)
	}
	if _, err := readEnvFile(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("a missing file was read")
	}
	bad := filepath.Join(t.TempDir(), "bad.env")
	if err := os.WriteFile(bad, []byte("NOEQUALS\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readEnvFile(bad); err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("a malformed line was accepted: %v", err)
	}
}

// The code's variables are found by name in its source, including the
// prefixes a family of routes is read under.
func TestVariablesAreFoundInTheSource(t *testing.T) {
	t.Parallel()

	known, err := variablesReadByTheCode(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"PREPEET_DATABASE_URL", "PREPEET_DEEPGRAM_API_KEY", "PREPEET_LLM_API_KEY", "LIVEKIT_URL"} {
		if !known(key) {
			t.Errorf("%s is read by the code and was not found", key)
		}
	}
	if known("PREPEET_DATABSE_URL") {
		t.Error("a misspelt variable was accepted")
	}
	// Images' own variables are not the application's but are still real.
	for _, key := range []string{"POSTGRES_PASSWORD", "WALG_S3_PREFIX", "ACME_EMAIL"} {
		if !known(key) {
			t.Errorf("%s is read by an image and was not accepted", key)
		}
	}
}

func TestAComposeFileThatDoesNotParseIsAnError(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "compose.yaml")
	if err := os.WriteFile(path, []byte("services: [unclosed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCompose(path); err == nil {
		t.Fatal("malformed YAML was read")
	}
	if _, err := readCompose(filepath.Join(t.TempDir(), "absent.yaml")); err == nil {
		t.Fatal("a missing compose file was read")
	}
}
