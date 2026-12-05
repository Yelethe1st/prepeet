// The Go size ratchet (ADR-0027): measures function length, nesting depth,
// parameter count and file length in hand-written Go, and fails when any of
// them is worse than the limit or than the recorded exception for that code.
//
// Its own module, standard library only, for the reason vulncheck is one: a
// gate must not become a dependency of the code it gates.
module github.com/Yelethe1st/prepeet/tools/golimits

go 1.26
