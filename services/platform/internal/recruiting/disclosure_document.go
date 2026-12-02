package recruiting

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The screening disclosure as a document, and the consent gate it drives.
//
// A campaign pins one of these by digest (SCR-02). It carries the ten areas a
// candidate must be told and the purposes the campaign asks about, each
// marked required or not. Which purposes are required is the employer's
// statement, published and pinned; it is never taken from the candidate's
// request, because a request that could say "nothing here is required" would
// make every consent optional, which is what the platform used to do.

// DisclosureArtifactType is the registry type a campaign pins as its
// disclosure.
const DisclosureArtifactType = "screening_disclosure"

var (
	// ErrDisclosurePurposes refuses a disclosure whose purposes cannot gate
	// an interview: none at all, none required, a nameless one, or one asked
	// twice. A disclosure that requires nothing admits a candidate who agreed
	// to nothing.
	ErrDisclosurePurposes = errors.New("recruiting: the disclosure's purposes cannot gate an interview")
	// ErrUnknownPurpose refuses an answer to a question the disclosure did not
	// ask, or a second answer to one it did. Neither is consent to anything.
	ErrUnknownPurpose = errors.New("recruiting: an answer does not match a purpose the disclosure asked about")
)

// Disclosure is a published screening disclosure, read.
type Disclosure struct {
	// Sections is the text for each required area, keyed by area.
	Sections map[string]string `json:"sections"`
	// Purposes are what the candidate is asked, in the order they are asked.
	Purposes []Purpose `json:"purposes"`
}

// Answer is one candidate answer about one purpose, as they sent it.
type Answer struct {
	Purpose string
	Granted bool
}

// ParseDisclosure reads and validates a disclosure body.
//
// Strict about unknown fields: a field the reader ignores is a promise shown
// to a candidate that nothing keeps.
func ParseDisclosure(body []byte) (Disclosure, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var disclosure Disclosure
	if err := decoder.Decode(&disclosure); err != nil {
		return Disclosure{}, fmt.Errorf("recruiting: reading the disclosure: %w", err)
	}
	if err := ValidateDisclosure(disclosure.Sections); err != nil {
		return Disclosure{}, err
	}
	// The same reasoning as unknown fields, one level down: a section outside
	// the ten is text no screen is obliged to show.
	for area := range disclosure.Sections {
		if !slices.Contains(requiredDisclosureAreas, area) {
			return Disclosure{}, fmt.Errorf("%w: %q is not an area a candidate is shown", ErrDisclosureIncomplete, area)
		}
	}
	if err := ValidatePurposes(disclosure.Purposes); err != nil {
		return Disclosure{}, err
	}
	if len(disclosure.Purposes) == 0 {
		return Disclosure{}, fmt.Errorf("%w: it asks about nothing", ErrDisclosurePurposes)
	}
	seen := map[string]bool{}
	required := false
	for _, purpose := range disclosure.Purposes {
		name := strings.TrimSpace(purpose.Name)
		if name == "" {
			return Disclosure{}, fmt.Errorf("%w: a purpose has no name", ErrDisclosurePurposes)
		}
		if strings.TrimSpace(purpose.Statement) == "" {
			return Disclosure{}, fmt.Errorf("%w: %s has no statement to agree to", ErrDisclosurePurposes, name)
		}
		if seen[name] {
			return Disclosure{}, fmt.Errorf("%w: %s is asked twice", ErrDisclosurePurposes, name)
		}
		seen[name] = true
		required = required || purpose.Required
	}
	if !required {
		return Disclosure{}, fmt.Errorf("%w: it requires nothing", ErrDisclosurePurposes)
	}
	return disclosure, nil
}

// Section is one area of a disclosure and what the candidate is told in it.
type Section struct {
	Area string
	Text string
}

// OrderedSections answers the sections in the order of the required areas,
// which runs from who is asking to who decides. A map has no order, and a
// candidate reading retention before learning who the employer is has been
// told the same things less clearly.
func (d Disclosure) OrderedSections() []Section {
	out := make([]Section, 0, len(requiredDisclosureAreas))
	for _, area := range requiredDisclosureAreas {
		out = append(out, Section{Area: area, Text: d.Sections[area]})
	}
	return out
}

// Admit is the consent gate: it answers the decisions to record, each
// stamped with whether this disclosure required it, or the refusal.
//
// Every answer must be to a purpose the disclosure asked, at most once; then
// MayProceed decides, so an optional purpose may be refused or unanswered and
// a required one must be granted. Nothing is recorded on a refusal: the
// caller writes the decisions only when the interview may go ahead.
func (d Disclosure) Admit(answers []Answer) ([]ConsentDecision, error) {
	asked := make(map[string]Purpose, len(d.Purposes))
	for _, purpose := range d.Purposes {
		asked[purpose.Name] = purpose
	}
	answered := map[string]bool{}
	decisions := make([]ConsentDecision, 0, len(answers))
	for _, answer := range answers {
		purpose, found := asked[answer.Purpose]
		if !found {
			return nil, fmt.Errorf("%w: %q was not asked", ErrUnknownPurpose, answer.Purpose)
		}
		if answered[answer.Purpose] {
			return nil, fmt.Errorf("%w: %q is answered twice", ErrUnknownPurpose, answer.Purpose)
		}
		answered[answer.Purpose] = true
		decisions = append(decisions, ConsentDecision{
			Purpose: purpose.Name, Required: purpose.Required, Granted: answer.Granted,
		})
	}
	if err := MayProceed(d.Purposes, decisions); err != nil {
		return nil, err
	}
	return decisions, nil
}
