package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// The deployed module and the image that builds it, relative to the
// repository root. Only these two name the toolchain that ships: CI installs
// Go from this go.mod for every job (setup-go's go-version-file), and the
// other modules' go directives are language minimums built by that same
// toolchain, so moving them would change nothing that runs.
const (
	platformGoMod      = "services/platform/go.mod"
	platformDockerfile = "services/platform/Dockerfile"
)

var (
	// The go directive, on its own line. A full patch release is required
	// here because "go 1.26" names a language version, not a compiler.
	goLine = regexp.MustCompile(`(?m)^go (\S+)$`)
	// The golang build stage: tag version, the -alpine variant and a digest.
	// Anchored to FROM so a comment naming an image is never rewritten.
	golangFrom = regexp.MustCompile(`(?m)^FROM golang:(\d+\.\d+\.\d+)-alpine@sha256:[0-9a-f]+`)
	// A Go patch release, the only kind of version a bump moves to.
	patchRelease = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	// An image digest as tools/images/pinned.sh accepts it.
	imageDigest = regexp.MustCompile(`^sha256:[0-9a-f]+$`)
)

// goDirective reads the toolchain a go.mod names.
func goDirective(mod []byte) (string, error) {
	match := goLine.FindSubmatch(mod)
	if match == nil {
		return "", errors.New("go.mod has no go directive")
	}
	return string(match[1]), nil
}

// buildImageVersion reads the Go release the Dockerfile's build stage uses.
func buildImageVersion(dockerfile []byte) (string, error) {
	match := golangFrom.FindSubmatch(dockerfile)
	if match == nil {
		return "", errors.New("the Dockerfile has no digest-pinned golang:<version>-alpine stage")
	}
	return string(match[1]), nil
}

// agree is ADR-0026's fourth decision: the toolchain CI tests with and the
// one the image compiles with are the same release. A difference means the
// shipped binary was built by a compiler no test ran under.
func agree(mod, dockerfile []byte) error {
	toolchain, err := goDirective(mod)
	if err != nil {
		return err
	}
	image, err := buildImageVersion(dockerfile)
	if err != nil {
		return err
	}
	if toolchain != image {
		return fmt.Errorf("%s says go %s but %s builds with golang:%s; bump them together with `make toolchain-bump`",
			platformGoMod, toolchain, platformDockerfile, image)
	}
	return nil
}

// bump moves both files to a Go release in one step, which is the only way
// ADR-0026 allows them to move. The digest is required: an image named by tag
// alone is refused by tools/images/pinned.sh, and refusing it here says so
// where the mistake is made rather than one CI job later.
func bump(mod, dockerfile []byte, version, digest string) ([]byte, []byte, error) {
	if !patchRelease.MatchString(version) {
		return nil, nil, fmt.Errorf("version %q is not a Go patch release such as 1.26.12", version)
	}
	if !imageDigest.MatchString(digest) {
		return nil, nil, fmt.Errorf("digest %q is not sha256:<hex>", digest)
	}
	if _, err := goDirective(mod); err != nil {
		return nil, nil, err
	}
	if _, err := buildImageVersion(dockerfile); err != nil {
		return nil, nil, err
	}
	newMod := goLine.ReplaceAll(mod, []byte("go "+version))
	newImage := golangFrom.ReplaceAll(dockerfile, []byte("FROM golang:"+version+"-alpine@"+digest))
	return newMod, newImage, nil
}

// runBump is `vulncheck bump`: rewrite the repository's two files in place.
func runBump(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("vulncheck bump", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("root", ".", "the repository root")
	version := flags.String("version", "", "the Go patch release to move to, such as 1.26.12")
	digest := flags.String("digest", "", "the golang:<version>-alpine image digest, sha256:<hex>")
	if err := flags.Parse(args); err != nil {
		return exitUsage
	}
	if *version == "" || *digest == "" {
		fmt.Fprintln(stderr, "vulncheck bump: -version and -digest are both required")
		return exitUsage
	}

	modPath := filepath.Join(*root, platformGoMod)
	imagePath := filepath.Join(*root, platformDockerfile)
	if err := rewrite(modPath, imagePath, *version, *digest); err != nil {
		fmt.Fprintf(stderr, "vulncheck bump: %v\n", err)
		return exitRefused
	}
	fmt.Fprintf(stdout, "moved %s and %s to Go %s\n", platformGoMod, platformDockerfile, *version)
	return exitPass
}

// rewrite reads both files, bumps them, and writes them only if both bumped,
// so a failure never leaves one moved and the other not.
func rewrite(modPath, imagePath, version, digest string) error {
	mod, err := os.ReadFile(modPath)
	if err != nil {
		return err
	}
	image, err := os.ReadFile(imagePath)
	if err != nil {
		return err
	}
	newMod, newImage, err := bump(mod, image, version, digest)
	if err != nil {
		return err
	}
	if err := os.WriteFile(modPath, newMod, 0o644); err != nil {
		return err
	}
	return os.WriteFile(imagePath, newImage, 0o644)
}
