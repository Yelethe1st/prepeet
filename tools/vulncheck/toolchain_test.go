package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ADR-0026, decisions 2 and 4: the toolchain and the build image move
// together. The bump rewrites both; the agreement test fails when they differ.

const goMod = "module example\n\ngo 1.26.11\n\nrequire x v1.0.0\n"

const dockerfile = "# comment naming golang:1.26-alpine stays\n" +
	"FROM golang:1.26.11-alpine@sha256:aaaa AS build\n" +
	"RUN go build\n" +
	"FROM gcr.io/distroless/static@sha256:bbbb\n"

func TestTheGoDirectiveIsRead(t *testing.T) {
	t.Parallel()

	got, err := goDirective([]byte(goMod))
	if err != nil || got != "1.26.11" {
		t.Fatalf("goDirective = %q, %v; want 1.26.11", got, err)
	}
}

func TestTheBuildImageVersionIsRead(t *testing.T) {
	t.Parallel()

	got, err := buildImageVersion([]byte(dockerfile))
	if err != nil || got != "1.26.11" {
		t.Fatalf("buildImageVersion = %q, %v; want 1.26.11", got, err)
	}
}

func TestAMissingDirectiveOrImageIsAnError(t *testing.T) {
	t.Parallel()

	if _, err := goDirective([]byte("module example\n")); err == nil {
		t.Error("a go.mod with no go directive was read as a version")
	}
	if _, err := buildImageVersion([]byte("FROM alpine@sha256:cccc\n")); err == nil {
		t.Error("a Dockerfile with no golang stage was read as a version")
	}
}

func TestTheBumpMovesTheDirectiveAndTheImageTogether(t *testing.T) {
	t.Parallel()

	mod, image, err := bump([]byte(goMod), []byte(dockerfile), "1.26.12", "sha256:dddd")
	if err != nil {
		t.Fatalf("bump: %v", err)
	}
	if !strings.Contains(string(mod), "\ngo 1.26.12\n") || strings.Contains(string(mod), "1.26.11") {
		t.Errorf("go.mod not bumped:\n%s", mod)
	}
	if !strings.Contains(string(image), "FROM golang:1.26.12-alpine@sha256:dddd AS build\n") {
		t.Errorf("Dockerfile not bumped:\n%s", image)
	}
	// Only the FROM line moves: comments and other stages are left alone.
	for _, kept := range []string{"golang:1.26-alpine stays", "distroless/static@sha256:bbbb", "RUN go build"} {
		if !strings.Contains(string(image), kept) {
			t.Errorf("bump changed a line it should not have; %q missing:\n%s", kept, image)
		}
	}
}

// A bump without a digest would leave the image named by tag, which
// tools/images/pinned.sh refuses. Better refused here, where it is made.
func TestABumpWithoutADigestIsRefused(t *testing.T) {
	t.Parallel()

	if _, _, err := bump([]byte(goMod), []byte(dockerfile), "1.26.12", ""); err == nil {
		t.Fatal("bump accepted an image with no digest")
	}
	if _, _, err := bump([]byte(goMod), []byte(dockerfile), "1.26", "sha256:dddd"); err == nil {
		t.Fatal("bump accepted a version that is not a patch release")
	}
}

// The repository itself: the deployed module's toolchain and the image that
// builds it name the same Go release. CI installs the toolchain from go.mod,
// the image builds from the Dockerfile, and a disagreement means the tested
// binary and the shipped one were compiled by different compilers.
func TestTheToolchainAndTheBuildImageAgree(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..")
	mod, err := os.ReadFile(filepath.Join(root, platformGoMod))
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(filepath.Join(root, platformDockerfile))
	if err != nil {
		t.Fatal(err)
	}
	if err := agree(mod, image); err != nil {
		t.Fatal(err)
	}
}

func TestADisagreementIsNamed(t *testing.T) {
	t.Parallel()

	err := agree([]byte("go 1.26.12\n"), []byte(dockerfile))
	if err == nil {
		t.Fatal("agree accepted 1.26.12 against an image of 1.26.11")
	}
	for _, want := range []string{"1.26.12", "1.26.11"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not name %q: %v", want, err)
		}
	}
}

// Neither file is guessed at: a bump or an agreement check against a file
// that does not say what it is refuses rather than writes or passes.
func TestUnreadableFilesAreRefusedNotRewritten(t *testing.T) {
	t.Parallel()

	noImage := []byte("FROM alpine@sha256:cccc\n")
	if err := agree([]byte("module x\n"), []byte(dockerfile)); err == nil {
		t.Error("agree passed a go.mod with no directive")
	}
	if err := agree([]byte(goMod), noImage); err == nil {
		t.Error("agree passed a Dockerfile with no golang stage")
	}
	if _, _, err := bump([]byte("module x\n"), []byte(dockerfile), "1.26.12", "sha256:dddd"); err == nil {
		t.Error("bump rewrote a go.mod with no directive")
	}
	if _, _, err := bump([]byte(goMod), noImage, "1.26.12", "sha256:dddd"); err == nil {
		t.Error("bump rewrote a Dockerfile with no golang stage")
	}
}
