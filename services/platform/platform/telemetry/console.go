package telemetry

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"
	"sync"
)

// The human-readable log format.
//
// A deployed process writes to a log store that parses JSON, and a person
// running the stack on a laptop reads with their eyes. One object per line
// answers the first well and the second badly: the level is a quoted field
// rather than something the eye catches, and the message sits behind four keys
// of preamble.
//
// So the format is a choice the deployment makes and JSON is the default.
// Nothing starts emitting prose into a log store because somebody liked it
// locally, and an unrecognised value falls back to JSON rather than to the
// format that is only right for a person.

// Format is how a log line is written.
type Format string

const (
	// FormatJSON is one object per line, for a log store.
	FormatJSON Format = "json"
	// FormatConsole is a line for a person: time, level, message, then
	// whatever the line carried.
	FormatConsole Format = "console"
)

// Colour says whether to write escape codes.
type Colour string

const (
	// ColourAuto writes them only when the destination is a terminal.
	ColourAuto Colour = "auto"
	// ColourAlways writes them regardless.
	//
	// It exists for one caller. `make dev` prefixes each process through a
	// pipe so the logs of four services can be read together, which means the
	// writer is never a terminal however the terminal is configured, and auto
	// would answer no every time. That target decides for itself whether its
	// own output is a terminal and passes the answer down.
	ColourAlways Colour = "always"
	// ColourNever writes none.
	ColourNever Colour = "never"
)

// The eight-colour codes, which every terminal worth the name renders and no
// terminal renders differently. A 256-colour palette would look better on the
// machine it was chosen on.
const (
	reset     = "\x1b[0m"
	dim       = "\x1b[2m"
	bold      = "\x1b[1m"
	red       = "\x1b[31m"
	amber     = "\x1b[33m"
	blue      = "\x1b[34m"
	grey      = "\x1b[90m"
	magenta   = "\x1b[35m"
	timeStamp = "15:04:05.000"
)

// consoleHandler writes a line a person can scan.
//
// It is a handler rather than a formatter wrapped around the JSON one, because
// the scrubbing has to happen on the way out either way and doing it twice
// would be two places to get it wrong.
type consoleHandler struct {
	out    io.Writer
	level  slog.Leveler
	colour bool

	// mu guards out. Two goroutines logging at once must not interleave half a
	// line each, which is the one thing worse than an unreadable format.
	mu *sync.Mutex

	// groups and attrs are what With and WithGroup accumulated, held rather
	// than applied so a handler can be cloned without mutating its parent.
	groups []string
	attrs  []slog.Attr
}

func newConsoleHandler(out io.Writer, level slog.Leveler, colour bool) *consoleHandler {
	return &consoleHandler{out: out, level: level, colour: colour, mu: &sync.Mutex{}}
}

func (h *consoleHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level.Level()
}

func (h *consoleHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	cloned := *h
	cloned.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return &cloned
}

func (h *consoleHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	cloned := *h
	cloned.groups = append(append([]string(nil), h.groups...), name)
	return &cloned
}

func (h *consoleHandler) Handle(_ context.Context, record slog.Record) error {
	var line strings.Builder

	line.WriteString(h.paint(record.Time.Format(timeStamp), grey))
	line.WriteString(" ")
	line.WriteString(h.paint(fmt.Sprintf("%-5s", record.Level.String()), levelColour(record.Level)))
	line.WriteString(" ")
	// The message next, because it is what somebody is scanning for.
	//
	// Not scrubbed here. The correlating handler this is always constructed
	// inside scrubs it before delegating, and a second call was unreachable:
	// no mutation of it could be told from the wrapper doing the work. The
	// attributes below are a different matter, because nothing upstream
	// touches those.
	line.WriteString(h.paint(record.Message, bold))

	// Attributes after, sorted, so the same line twice reads the same twice.
	pairs := make([]string, 0, record.NumAttrs()+len(h.attrs))
	for _, attr := range h.attrs {
		pairs = append(pairs, h.pair(h.groups, attr)...)
	}
	record.Attrs(func(attr slog.Attr) bool {
		pairs = append(pairs, h.pair(h.groups, attr)...)
		return true
	})
	sort.Strings(pairs)
	for _, pair := range pairs {
		line.WriteString(" ")
		line.WriteString(pair)
	}
	line.WriteString("\n")

	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := io.WriteString(h.out, line.String())
	return err
}

// pair renders one attribute, flattening a group into dotted keys.
func (h *consoleHandler) pair(groups []string, attr slog.Attr) []string {
	attr.Value = attr.Value.Resolve()
	if attr.Value.Kind() == slog.KindGroup {
		nested := append(append([]string(nil), groups...), attr.Key)
		out := []string{}
		for _, inner := range attr.Value.Group() {
			out = append(out, h.pair(nested, inner)...)
		}
		return out
	}
	key := attr.Key
	if len(groups) > 0 {
		key = strings.Join(append(append([]string(nil), groups...), key), ".")
	}
	value := attr.Value.String()
	if attr.Value.Kind() == slog.KindString {
		value = Scrub(value)
	}
	return []string{h.paint(key, dim) + "=" + value}
}

func (h *consoleHandler) paint(text, colour string) string {
	if !h.colour {
		return text
	}
	return colour + text + reset
}

func levelColour(level slog.Level) string {
	switch {
	case level >= slog.LevelError:
		return red
	case level >= slog.LevelWarn:
		return amber
	case level >= slog.LevelInfo:
		return blue
	default:
		return magenta
	}
}

// wantsColour decides whether escape codes reach this writer.
//
// Auto asks the writer rather than the environment: a terminal is a property of
// where the bytes are going, and a process whose output is redirected to a file
// has no terminal however it was started.
func wantsColour(choice Colour, out io.Writer) bool {
	switch choice {
	case ColourAlways:
		return true
	case ColourNever:
		return false
	}
	file, ok := out.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
