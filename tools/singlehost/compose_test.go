package main

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// ADR-0024: production is one host running infrastructure/single-host's
// compose file. These hold that file to the decision, so a hurried edit on
// the day something breaks cannot quietly publish the database, unpin an
// image or put a secret where `docker inspect` prints it.

func loadProduction(t *testing.T) composeFile {
	t.Helper()
	compose, err := readCompose(filepath.Join(repoRoot, singleHostDir, "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return compose
}

func TestEveryServiceTheADRNamesIsDefined(t *testing.T) {
	t.Parallel()

	compose := loadProduction(t)
	for _, name := range adrServices {
		if _, ok := compose.Services[name]; !ok {
			t.Errorf("ADR-0024 names %q and the compose file does not define it", name)
		}
	}
}

func TestEveryImageIsPinnedOrComesFromTheRelease(t *testing.T) {
	t.Parallel()

	for name, service := range loadProduction(t).Services {
		if err := imageIsPinned(service.Image); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Only Caddy is reachable from outside, on 80 and 443. PostgreSQL, Temporal
// and the API answer only on the host's internal network: a published
// database port is one firewall mistake from the internet.
func TestOnlyTheEdgePublishesPorts(t *testing.T) {
	t.Parallel()

	for name, service := range loadProduction(t).Services {
		if name == "caddy" {
			continue
		}
		if len(service.Ports) > 0 {
			t.Errorf("%s publishes %v; only caddy may publish ports", name, service.Ports)
		}
	}
	edge := loadProduction(t).Services["caddy"].Ports
	sort.Strings(edge)
	if want := []string{"443:443", "443:443/udp", "80:80"}; !slices.Equal(edge, want) {
		t.Errorf("caddy publishes %v, want %v", edge, want)
	}
}

// LiveKit runs on host networking, as its self-hosting guidance recommends:
// media on a UDP port Docker would otherwise have to forward per packet.
func TestLiveKitUsesHostNetworking(t *testing.T) {
	t.Parallel()

	if got := loadProduction(t).Services["livekit"].NetworkMode; got != "host" {
		t.Fatalf("livekit network_mode is %q, want host", got)
	}
}

// Secrets reach a container through its root-owned environment file and never
// through `environment:`, which is written into the compose file and printed
// by `docker inspect` and `docker compose config`.
func TestNoSecretIsSetInline(t *testing.T) {
	t.Parallel()

	for name, service := range loadProduction(t).Services {
		for key := range service.Environment {
			if looksSecret(key) {
				t.Errorf("%s sets %s inline; secrets belong in its env_file", name, key)
			}
		}
	}
}

func TestEveryEnvFileIsOnTheHostAndHasATemplate(t *testing.T) {
	t.Parallel()

	for name, service := range loadProduction(t).Services {
		for _, file := range service.EnvFile {
			if !strings.HasPrefix(file, hostSecretsDir+"/") {
				t.Errorf("%s reads %s; environment files live in %s", name, file, hostSecretsDir)
				continue
			}
			template := filepath.Join(repoRoot, singleHostDir, "env", filepath.Base(file)+".example")
			if !fileExists(template) {
				t.Errorf("%s reads %s and there is no template %s", name, file, template)
			}
		}
	}
}

// A process that dies is restarted, and a one-shot that dies is not, because
// a migration restarted in a loop is worse than one that stopped.
func TestLongRunningServicesRestartAndOneShotsDoNot(t *testing.T) {
	t.Parallel()

	for name, service := range loadProduction(t).Services {
		want := "unless-stopped"
		if slices.Contains(oneShots, name) {
			want = "no"
		}
		if service.Restart != want {
			t.Errorf("%s restart is %q, want %q", name, service.Restart, want)
		}
	}
}

// Container logs are capped, because the first thing a full disk stops is
// PostgreSQL (ADR-0024's risks table).
func TestEveryServiceCapsItsLogs(t *testing.T) {
	t.Parallel()

	for name, service := range loadProduction(t).Services {
		if service.Logging.Options["max-size"] == "" || service.Logging.Options["max-file"] == "" {
			t.Errorf("%s does not cap its logs with max-size and max-file", name)
		}
	}
}

// The API and the worker start only after the schema they expect exists.
func TestTheApplicationWaitsForItsMigrations(t *testing.T) {
	t.Parallel()

	compose := loadProduction(t)
	for _, name := range []string{"api", "worker"} {
		if got := compose.Services[name].DependsOn["migrate"].Condition; got != "service_completed_successfully" {
			t.Errorf("%s depends on migrate with condition %q, want service_completed_successfully", name, got)
		}
	}
}

func TestPracticeIsTheProductionProfile(t *testing.T) {
	t.Parallel()

	for _, file := range []string{"api.env.example", "worker.env.example"} {
		vars, err := readEnvFile(filepath.Join(repoRoot, singleHostDir, "env", file))
		if err != nil {
			t.Fatal(err)
		}
		if vars["PREPEET_PROFILE"] != "practice" {
			t.Errorf("%s sets PREPEET_PROFILE=%q, want practice (ADR-0025)", file, vars["PREPEET_PROFILE"])
		}
		if vars["PREPEET_ENVIRONMENT"] != "production" {
			t.Errorf("%s sets PREPEET_ENVIRONMENT=%q, want production", file, vars["PREPEET_ENVIRONMENT"])
		}
	}
}

// A variable in a template that no service reads is a typo that would be
// silently ignored on the host, and the setting it meant would fall back to
// its default.
func TestEveryTemplateVariableIsOneSomethingReads(t *testing.T) {
	t.Parallel()

	known, err := variablesReadByTheCode(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	templates, err := filepath.Glob(filepath.Join(repoRoot, singleHostDir, "env", "*.env.example"))
	if err != nil || len(templates) == 0 {
		t.Fatalf("no templates found: %v", err)
	}
	for _, template := range templates {
		vars, err := readEnvFile(template)
		if err != nil {
			t.Fatal(err)
		}
		for key := range vars {
			if !known(key) {
				t.Errorf("%s sets %s, which nothing reads", filepath.Base(template), key)
			}
		}
	}
}

// Every script is executable. The postgres image's init hook runs an
// executable script and otherwise fails it, and a failed init does not stop
// the server: the rehearsal for this file came up healthy with no temporal
// role at all, and the hook never runs again on an existing data directory.
func TestEveryScriptIsExecutable(t *testing.T) {
	t.Parallel()

	scripts, err := scriptsUnder(filepath.Join(repoRoot, singleHostDir))
	if err != nil || len(scripts) == 0 {
		t.Fatalf("no scripts found: %v", err)
	}
	for _, script := range scripts {
		info, err := os.Stat(script)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Errorf("%s is not executable", script)
		}
	}
}
