// Command singlehost holds production's deployment description to ADR-0024.
//
// Production is one host running infrastructure/single-host/compose.yaml. The
// file is short and will be edited under pressure, which is when a database
// port gets published or an image loses its digest. The tests in this module
// read the real file and refuse those, and the command checks a release file
// before a deploy swaps it in:
//
//	singlehost check-release release.env
//
// Its own module, for the reason vulncheck and golimits are: a gate must not
// become a dependency of the code it gates.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Paths relative to the repository root.
const (
	singleHostDir = "infrastructure/single-host"
	// hostSecretsDir is where the root-owned environment files live on the
	// host, rendered from the SOPS file kept outside the repository.
	hostSecretsDir = "/etc/prepeet"
	// edgeNetwork is the one network the web container is on, shared with
	// Caddy alone (ADR-0031).
	edgeNetwork = "edge"
)

// repoRoot is the repository root as the tests see it, from this module.
var repoRoot = filepath.Join("..", "..")

// adrServices are the services ADR-0024's table names. More may exist (the
// one-shots that prepare a schema), but none of these may be missing.
var adrServices = []string{
	"caddy", "web", "api", "worker", "intelligence", "agent", "migrate",
	"postgres", "temporal", "livekit", "otel-collector", "backup",
}

// oneShots run to completion and are not restarted. A migration restarted in
// a loop is worse than one that stopped and said why.
var oneShots = []string{"migrate", "content", "temporal-schema", "temporal-namespace"}

// releaseImages are the images CI builds and a release names by digest. Every
// other image in the compose file is a third party's, pinned in the file.
var releaseImages = []string{
	"PREPEET_API_IMAGE",
	"PREPEET_CONTENT_IMAGE",
	"PREPEET_INTELLIGENCE_IMAGE",
	"PREPEET_MIGRATE_IMAGE",
	"PREPEET_POSTGRES_IMAGE",
	"PREPEET_WEB_IMAGE",
	"PREPEET_WORKER_IMAGE",
}

// composeFile is the part of a compose file these rules read. The long and
// short forms compose accepts are not both supported: the file uses maps for
// environment and depends_on and the short form for ports, and a change of
// form fails to decode here rather than slipping past a rule.
type composeFile struct {
	Services map[string]service `yaml:"services"`
	Networks map[string]network `yaml:"networks"`
}

// network is a declared network. Only whether it has a route out is read.
type network struct {
	Internal bool `yaml:"internal"`
}

type service struct {
	Image       string                `yaml:"image"`
	Ports       []string              `yaml:"ports"`
	NetworkMode string                `yaml:"network_mode"`
	Networks    []string              `yaml:"networks"`
	Environment map[string]string     `yaml:"environment"`
	EnvFile     []string              `yaml:"env_file"`
	Restart     string                `yaml:"restart"`
	DependsOn   map[string]dependency `yaml:"depends_on"`
	Logging     struct {
		Options map[string]string `yaml:"options"`
	} `yaml:"logging"`
}

type dependency struct {
	Condition string `yaml:"condition"`
}

// readCompose decodes a compose file. YAML anchors and merge keys are
// resolved by the decoder, so a service that takes its logging from a shared
// anchor is read with it.
func readCompose(path string) (composeFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return composeFile{}, err
	}
	var compose composeFile
	if err := yaml.Unmarshal(raw, &compose); err != nil {
		return composeFile{}, fmt.Errorf("%s: %w", path, err)
	}
	return compose, nil
}

var (
	// A third-party image pinned by digest, as tools/images/pinned.sh
	// requires of the Dockerfiles.
	digestPinned = regexp.MustCompile(`^[a-z0-9./_-]+(:[A-Za-z0-9._-]+)?@sha256:[0-9a-f]{64}$`)
	// One of ours, from the release file, required rather than defaulted:
	// `${X:?...}` makes compose refuse to start without it, where `${X}`
	// would start a container from an empty image name.
	fromRelease = regexp.MustCompile(`^\$\{(PREPEET_[A-Z]+_IMAGE):\?[^}]*\}$`)
	// A digest-addressed reference, which is all a release may name.
	releaseRef = regexp.MustCompile(`^[a-z0-9./_-]+@sha256:[0-9a-f]{64}$`)
)

// imageIsPinned accepts a digest-pinned image or a required release variable.
func imageIsPinned(image string) error {
	if digestPinned.MatchString(image) {
		return nil
	}
	if name := releaseVariable(image); name != "" {
		return nil
	}
	return fmt.Errorf("image %q is neither pinned by digest nor a required ${PREPEET_*_IMAGE:?} from the release", image)
}

// releaseVariable is the release variable an image reads, or "".
func releaseVariable(image string) string {
	match := fromRelease.FindStringSubmatch(image)
	if match == nil {
		return ""
	}
	return match[1]
}

// secretWords mark a variable whose value is a credential.
var secretWords = regexp.MustCompile(`(^|_)(PASSWORD|PWD|SECRET|TOKEN|KEYS?|CREDENTIALS?)(_|$)`)

// looksSecret reports whether a variable's name says it holds a credential.
func looksSecret(key string) bool {
	return secretWords.MatchString(key)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// readEnvFile reads KEY=VALUE lines as Docker's env_file does: no quoting,
// no expansion, blank lines and # comments skipped.
func readEnvFile(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	vars := map[string]string{}
	scanner := bufio.NewScanner(file)
	for number := 1; scanner.Scan(); number++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("%s line %d: want KEY=VALUE", path, number)
		}
		vars[key] = value
	}
	return vars, scanner.Err()
}

// parseEnv is readEnvFile for a string, for the tests.
func parseEnv(content string) map[string]string {
	vars := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			vars[key] = value
		}
	}
	return vars
}

// checkRelease lists what is wrong with a release: an image missing, one
// named by tag, or a key that is not an image the compose file reads.
func checkRelease(release map[string]string) []string {
	var problems []string
	for _, name := range releaseImages {
		ref, ok := release[name]
		switch {
		case !ok || ref == "":
			problems = append(problems, name+" is missing")
		case !releaseRef.MatchString(ref):
			problems = append(problems, fmt.Sprintf("%s=%s is not addressed by digest", name, ref))
		}
	}
	for key := range release {
		if !contains(releaseImages, key) {
			problems = append(problems, key+" is not an image the compose file reads")
		}
	}
	sort.Strings(problems)
	return problems
}

func contains(list []string, item string) bool {
	for _, each := range list {
		if each == item {
			return true
		}
	}
	return false
}

// variableName is a variable the application reads, or a prefix ending in _
// under which it reads a family of them (a model route's settings).
var variableName = regexp.MustCompile(`\b(?:PREPEET|LIVEKIT)_[A-Z0-9_]*`)

// imageVariables are read by third-party images rather than by our code:
// PostgreSQL's entrypoint, WAL-G, the AWS SDK WAL-G uses, LiveKit's server,
// Temporal's server and schema tool, and the host's own Caddyfile and scripts.
var imageVariables = []string{
	"POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_DB", "POSTGRES_PWD", "POSTGRES_SEEDS",
	"DB", "DB_PORT", "DBNAME", "VISIBILITY_DBNAME", "SQL_PASSWORD",
	"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_REGION",
	"ACME_EMAIL", "TEMPORAL_ADDRESS",
}

// imageVariablePrefixes are families read by those images.
var imageVariablePrefixes = []string{"WALG_", "LIVEKIT_"}

// variablesReadByTheCode returns a predicate for whether a variable is one
// something in production reads: named in the Go or Python source, in the
// single-host configuration, or by a third-party image.
func variablesReadByTheCode(root string) (func(string) bool, error) {
	exact := map[string]bool{}
	var prefixes []string
	for _, name := range imageVariables {
		exact[name] = true
	}
	prefixes = append(prefixes, imageVariablePrefixes...)

	sources := []string{"services/platform", "services/intelligence/src", singleHostDir}
	for _, dir := range sources {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !readable(path) {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, name := range variableName.FindAllString(string(raw), -1) {
				// A bare PREPEET_ or LIVEKIT_ is a pattern being built or
				// matched (deploy.sh's image check), not a family the code
				// reads, and taken as a prefix it would accept every typo.
				if name == "PREPEET_" || name == "LIVEKIT_" {
					continue
				}
				if strings.HasSuffix(name, "_") {
					prefixes = append(prefixes, name)
				} else {
					exact[name] = true
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	return func(key string) bool {
		if exact[key] {
			return true
		}
		for _, prefix := range prefixes {
			if strings.HasPrefix(key, prefix) && key != prefix {
				return true
			}
		}
		return false
	}, nil
}

// readable is a source file worth scanning: code and configuration, but not
// tests, which name variables precisely to show they are not read, and not
// the environment templates being checked.
func readable(path string) bool {
	base := filepath.Base(path)
	if strings.HasSuffix(base, "_test.go") || strings.HasPrefix(base, "test_") || strings.HasSuffix(base, ".example") {
		return false
	}
	// Caddyfile is the one extensionless file worth reading; the others in
	// services/platform are compiled binaries, which are large and say nothing.
	switch filepath.Ext(base) {
	case ".go", ".py", ".yaml", ".yml", ".sh":
		return true
	}
	return base == "Caddyfile"
}

// scriptsUnder lists the shell scripts in a directory tree.
func scriptsUnder(dir string) ([]string, error) {
	var scripts []string
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && filepath.Ext(path) == ".sh" {
			scripts = append(scripts, path)
		}
		return err
	})
	return scripts, err
}

const (
	exitPass    = 0
	exitRefused = 1
	exitUsage   = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout))
}

// run is the command, taking its output so the tests drive what deploy.sh does.
func run(args []string, out io.Writer) int {
	if len(args) != 2 || args[0] != "check-release" {
		fmt.Fprintln(out, "usage: singlehost check-release <release.env>")
		return exitUsage
	}
	release, err := readEnvFile(args[1])
	if err != nil {
		fmt.Fprintf(out, "singlehost: %v\n", err)
		return exitRefused
	}
	if problems := checkRelease(release); len(problems) > 0 {
		fmt.Fprintf(out, "singlehost: %s is not a release that can be deployed:\n", args[1])
		for _, problem := range problems {
			fmt.Fprintf(out, "  %s\n", problem)
		}
		return exitRefused
	}
	fmt.Fprintf(out, "singlehost: %s names every image by digest\n", args[1])
	return exitPass
}
