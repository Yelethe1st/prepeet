package telemetry_test

import (
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/platform/telemetry"
)

/*
The human-readable format, for the one audience JSON is wrong for.

A deployed process writes to a log store that parses JSON, and a person running
the stack on a laptop reads with their eyes. One object per line answers the
first well and the second badly: the level is a quoted field rather than
something the eye catches, and the message sits behind four keys of preamble.

Two properties matter more than the shape. Everything the JSON format scrubs,
this scrubs, because a format is not a reason to put a candidate's address in
front of somebody. And the format is a choice the deployment makes, defaulting
to JSON, so nothing starts emitting colour into a log store because a developer
liked it locally.
*/

func TestTheDefaultFormatIsStillJSON(t *testing.T) {
	var written strings.Builder
	telemetry.NewLogger(telemetry.Config{
		ServiceName: "prepeet-api", Environment: "local",
	}, &written).Info("stored")

	line := written.String()
	if !strings.HasPrefix(strings.TrimSpace(line), "{") {
		t.Fatalf("a logger asked for nothing in particular stopped emitting JSON: %s", line)
	}
}

func TestTheConsoleFormatLeadsWithTheLevelAndTheMessage(t *testing.T) {
	var written strings.Builder
	telemetry.NewLogger(telemetry.Config{
		ServiceName: "prepeet-api", Environment: "local",
		LogFormat: telemetry.FormatConsole,
	}, &written).With("stage", "evidence").Info("stored the evidence")

	line := strings.TrimSpace(written.String())
	if strings.HasPrefix(line, "{") {
		t.Fatalf("the console format emitted JSON: %s", line)
	}
	for _, expected := range []string{"INFO", "stored the evidence", "stage", "evidence"} {
		if !strings.Contains(line, expected) {
			t.Errorf("the line is missing %q: %s", expected, line)
		}
	}
	// The message before the attributes, because the message is what somebody
	// is scanning for and a line that buries it is the thing being fixed.
	if strings.Index(line, "stored the evidence") > strings.Index(line, "stage=") {
		t.Errorf("the attributes come before the message: %s", line)
	}
}

func TestTheConsoleFormatScrubsEverythingTheJSONFormatDoes(t *testing.T) {
	// The property worth protecting. A format nobody reviewed for this is how
	// a candidate's address reaches a terminal, a screen share and a bug
	// report, which is a worse audience than a log store.
	// Both halves of a line, because they are scrubbed by different code and
	// the message is the more dangerous one: an attribute key was chosen from
	// an approved list, and a message is whatever somebody typed while
	// debugging.
	for _, written := range []struct {
		name string
		emit func(*strings.Builder)
	}{
		{"an attribute", func(out *strings.Builder) {
			telemetry.NewLogger(telemetry.Config{
				ServiceName: "prepeet-api", Environment: "local",
				LogFormat: telemetry.FormatConsole,
			}, out).Info("resolving", "address", "candidate@example.com")
		}},
		{"the message itself", func(out *strings.Builder) {
			telemetry.NewLogger(telemetry.Config{
				ServiceName: "prepeet-api", Environment: "local",
				LogFormat: telemetry.FormatConsole,
			}, out).Info("no account for candidate@example.com")
		}},
	} {
		t.Run(written.name, func(t *testing.T) {
			var out strings.Builder
			written.emit(&out)
			if strings.Contains(out.String(), "candidate@example.com") {
				t.Fatalf("an address reached the console unscrubbed: %s", out.String())
			}
		})
	}
}

func TestColourIsOffUnlessItIsAskedFor(t *testing.T) {
	// A strings.Builder is not a terminal, and auto must answer no for it:
	// escape codes in a redirected file are the reason colour is conditional
	// rather than a preference.
	for _, colour := range []telemetry.Colour{telemetry.ColourAuto, telemetry.ColourNever} {
		var written strings.Builder
		telemetry.NewLogger(telemetry.Config{
			ServiceName: "prepeet-api", Environment: "local",
			LogFormat: telemetry.FormatConsole, LogColour: colour,
		}, &written).Info("stored")

		if strings.Contains(written.String(), "\x1b[") {
			t.Errorf("colour %q wrote escape codes to something that is not a terminal: %q",
				colour, written.String())
		}
	}
}

func TestColourIsWrittenWhenItIsAskedForOutright(t *testing.T) {
	// Always exists because the one place that wants colour is `make dev`,
	// which prefixes each process through a pipe, so the writer is never a
	// terminal however the terminal is configured.
	var written strings.Builder
	telemetry.NewLogger(telemetry.Config{
		ServiceName: "prepeet-api", Environment: "local",
		LogFormat: telemetry.FormatConsole, LogColour: telemetry.ColourAlways,
	}, &written).Error("the provider is unavailable")

	line := written.String()
	if !strings.Contains(line, "\x1b[") {
		t.Fatalf("colour was asked for and none was written: %q", line)
	}
	if !strings.Contains(line, "the provider is unavailable") {
		t.Errorf("the message did not survive being coloured: %q", line)
	}
}

func TestColourNeverReachesTheJSONFormat(t *testing.T) {
	// Asking for colour and leaving the format alone must not put escape codes
	// inside a JSON string, which is how a log store ends up with values
	// nothing can parse.
	var written strings.Builder
	telemetry.NewLogger(telemetry.Config{
		ServiceName: "prepeet-api", Environment: "local",
		LogColour: telemetry.ColourAlways,
	}, &written).Error("the provider is unavailable")

	if strings.Contains(written.String(), "\x1b[") {
		t.Fatalf("colour reached the JSON format: %q", written.String())
	}
}

func TestTheConsoleFormatKeepsTheServiceAndTheEnvironment(t *testing.T) {
	// The correlating handler adds both to every line, and a second format is
	// exactly where that quietly stops being true.
	var written strings.Builder
	telemetry.NewLogger(telemetry.Config{
		ServiceName: "prepeet-worker", Environment: "local",
		LogFormat: telemetry.FormatConsole,
	}, &written).Info("stored")

	line := written.String()
	for _, expected := range []string{"prepeet-worker", "local"} {
		if !strings.Contains(line, expected) {
			t.Errorf("the line is missing %q: %s", expected, line)
		}
	}
}

func TestAnUnknownFormatIsJSONRatherThanAFailure(t *testing.T) {
	// A misspelled value must not stop a process starting, and must not fall
	// to the format that is only right for a person: a deployment whose logs
	// silently became prose would be a log store that parses nothing.
	var written strings.Builder
	telemetry.NewLogger(telemetry.Config{
		ServiceName: "prepeet-api", Environment: "local",
		LogFormat: telemetry.Format("pretty"),
	}, &written).Info("stored")

	if !strings.HasPrefix(strings.TrimSpace(written.String()), "{") {
		t.Fatalf("an unknown format was not JSON: %s", written.String())
	}
}
