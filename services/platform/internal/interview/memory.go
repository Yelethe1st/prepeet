package interview

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// Semantic memory: a projection over accepted facts, not a chat history.
//
// A provider's conversation history is whatever tokens happened to be sent,
// held by the provider, in an order nobody chose, and lost when the route
// changes. Treating it as the interview's memory gives a model that
// contradicts itself after a reconnect and a system that cannot say what it
// believed at any moment, which is exactly the question a candidate disputing
// an interview would ask.
//
// So memory is derived: rebuildable from the transcript and the accepted
// interpretations, versioned by the interpreter that produced it, and
// discarded rather than trusted when its citations no longer resolve.
//
// It is advisory throughout. Evaluation never reads it and returns to the
// accepted transcript, because the normalized text here is a paraphrase the
// model wrote, and a paraphrase is not evidence about a person.

// MemorySchemaVersion names this projection's shape.
const MemorySchemaVersion = "semantic-memory-1"

// MemoryDerivation records what produced a projection.
//
// The whole reason it is safe to keep one. Without it, memory built by one
// interpreter is indistinguishable from memory built by another, and changing
// the interpreter would silently carry forward beliefs the current system
// would not have drawn.
type MemoryDerivation struct {
	ModelRoute         string `json:"model_route"`
	ModelRevision      string `json:"model_revision"`
	PromptVersion      string `json:"prompt_version"`
	InterpreterVersion string `json:"interpreter_version"`
}

// AcceptedObservation is one grounded belief the projection holds.
type AcceptedObservation struct {
	ID               string   `json:"id"`
	Kind             string   `json:"kind"`
	NormalizedText   string   `json:"normalized_text"`
	SourceSegmentIDs []string `json:"source_segment_ids"`
	Support          Support  `json:"support"`
	// AtCursor is where in the timeline this was accepted, so a reader can
	// place a belief against the conversation that produced it.
	AtCursor int `json:"at_cursor"`
	// Supersedes names an earlier observation this replaces, which is how a
	// candidate's own correction moves what the model believes going
	// forward without erasing what they first said.
	Supersedes string `json:"supersedes,omitempty"`
}

// SemanticMemory is the projection handed to the model.
type SemanticMemory struct {
	SchemaVersion string           `json:"schema_version"`
	ThroughCursor int              `json:"through_cursor"`
	Derivation    MemoryDerivation `json:"derivation"`

	AskedQuestions        []string              `json:"asked_questions,omitempty"`
	AcceptedObservations  []AcceptedObservation `json:"accepted_observations,omitempty"`
	UnresolvedAmbiguities []Ambiguity           `json:"unresolved_ambiguities,omitempty"`
	// SupersededObservations are what a correction replaced. Kept, because
	// what the interviewer acted on at the time is part of the record of the
	// interview and a later correction does not unmake it.
	SupersededObservations []AcceptedObservation `json:"superseded_observations,omitempty"`
	// Dropped is what could not be carried forward, and why.
	Dropped []DroppedClaim `json:"dropped,omitempty"`

	// Advisory is always true and is stated rather than assumed, so nothing
	// reading this document has to know the convention to be safe.
	Advisory bool `json:"advisory"`

	// Digest covers everything above. Checked before the projection is
	// trusted, and a failure rebuilds rather than repairs.
	Digest string `json:"digest"`
}

// MemoryInputs are the accepted facts a projection is built from.
type MemoryInputs struct {
	ThroughCursor  int
	Derivation     MemoryDerivation
	AskedQuestions []string
	Observations   []AcceptedObservation
	Ambiguities    []Ambiguity
	// CandidateSegments is what the transcript still holds. An observation
	// citing anything outside it has lost its grounding, which a correction
	// or a redaction can do at any time.
	CandidateSegments map[string]bool
}

// BuildMemory derives the projection from accepted facts.
//
// Deterministic: two builds of one interview agree, which is what makes this a
// view of the record rather than a second record. If they disagreed, the model
// would believe whichever it happened to be handed.
func BuildMemory(inputs MemoryInputs) SemanticMemory {
	memory := SemanticMemory{
		SchemaVersion:  MemorySchemaVersion,
		ThroughCursor:  inputs.ThroughCursor,
		Derivation:     inputs.Derivation,
		AskedQuestions: inputs.AskedQuestions,
		Advisory:       true,
	}

	superseded := map[string]bool{}
	for _, observation := range inputs.Observations {
		if observation.Supersedes != "" {
			superseded[observation.Supersedes] = true
		}
	}

	for _, observation := range inputs.Observations {
		// A correction or a redaction can take a segment away. An
		// observation still pointing at one is a belief about words that are
		// no longer in the record, and carrying it forward would let the
		// model reason from something a reviewer cannot find.
		if !stillGrounded(observation.SourceSegmentIDs, inputs.CandidateSegments) {
			memory.Dropped = append(memory.Dropped, DroppedClaim{
				What: observation.ID,
				Why:  "the words it cited are no longer in the transcript",
			})
			continue
		}
		if superseded[observation.ID] {
			memory.SupersededObservations = append(memory.SupersededObservations, observation)
			continue
		}
		memory.AcceptedObservations = append(memory.AcceptedObservations, observation)
	}

	for _, ambiguity := range inputs.Ambiguities {
		if stillGrounded(ambiguity.SourceSegmentIDs, inputs.CandidateSegments) {
			memory.UnresolvedAmbiguities = append(memory.UnresolvedAmbiguities, ambiguity)
		}
	}

	memory.Digest = digestOf(memory)
	return memory
}

// VerifyMemory refuses a projection that cannot be trusted.
//
// Rebuilding from the authoritative record is always available and always
// correct, so there is never a reason to accept a doubtful projection to
// avoid the cost. A failure here is not an incident; it is the mechanism
// working.
func VerifyMemory(memory SemanticMemory) error {
	if memory.SchemaVersion != MemorySchemaVersion {
		return fmt.Errorf("interview: the projection is %q and this reader implements %q",
			memory.SchemaVersion, MemorySchemaVersion)
	}
	if memory.Derivation.InterpreterVersion != InterpretationSchemaVersion {
		return fmt.Errorf(
			"interview: the projection was built by interpreter %q and this one is %q; its beliefs are not ones this system would draw",
			memory.Derivation.InterpreterVersion, InterpretationSchemaVersion)
	}
	if memory.Digest == "" {
		return fmt.Errorf("interview: the projection carries no digest")
	}
	if computed := digestOf(memory); computed != memory.Digest {
		return fmt.Errorf("interview: the projection's digest is %s and its contents hash to %s",
			memory.Digest, computed)
	}
	return nil
}

// digestOf hashes everything but the digest field itself.
func digestOf(memory SemanticMemory) string {
	memory.Digest = ""
	body, err := json.Marshal(memory)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func stillGrounded(ids []string, candidateSegments map[string]bool) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		if !candidateSegments[id] {
			return false
		}
	}
	return true
}

// ContextSection is one part of what the model is sent, and whether it may be
// dropped when the budget is tight.
type ContextSection struct {
	Name string `json:"name"`
	// Mandatory sections are never truncated. An interview that silently
	// loses its own prohibitions is worse than one that fails to start,
	// because it runs and nobody can tell from the outside.
	Mandatory bool `json:"mandatory"`
}

// ContextOrder is the order a long interview's context is built in.
//
// A safety property rather than a preference. When something has to go it must
// be the older excerpts, and never the rules that constrain the model: the
// failure mode of dropping those is an interview that behaves worse and looks
// identical.
func ContextOrder() []ContextSection {
	return []ContextSection{
		{Name: "policy_and_schema", Mandatory: true},
		{Name: "controller_state", Mandatory: true},
		{Name: "plan_and_coverage", Mandatory: true},
		{Name: "current_turn", Mandatory: true},
		{Name: "accepted_observations", Mandatory: false},
		{Name: "recent_verbatim_turns", Mandatory: false},
		{Name: "older_excerpts", Mandatory: false},
	}
}

// FitContext drops optional sections from the end until the context fits.
//
// A budget too small for the mandatory sections is an error rather than a
// tighter trim. The answer to that is a larger approved route or a fallback,
// never an interview running without its own limits.
func FitContext(sections []ContextSection, costs map[string]int, budget int) ([]ContextSection, error) {
	required := 0
	for _, section := range sections {
		if section.Mandatory {
			required += costs[section.Name]
		}
	}
	if required > budget {
		return nil, fmt.Errorf(
			"interview: the rules that constrain the model need %d and the budget is %d; use a larger route or fall back rather than dropping them",
			required, budget)
	}

	kept := make([]ContextSection, 0, len(sections))
	spent := 0
	for _, section := range sections {
		if section.Mandatory {
			kept = append(kept, section)
			spent += costs[section.Name]
		}
	}
	for _, section := range sections {
		if section.Mandatory {
			continue
		}
		if spent+costs[section.Name] > budget {
			// Everything after this is lower priority, so stopping here
			// keeps the order meaningful rather than fitting whatever
			// happens to be small.
			break
		}
		kept = append(kept, section)
		spent += costs[section.Name]
	}
	return inOriginalOrder(sections, kept), nil
}

// inOriginalOrder restores the spec's ordering, since the mandatory pass
// above collects out of order.
func inOriginalOrder(sections, kept []ContextSection) []ContextSection {
	keeping := map[string]bool{}
	for _, section := range kept {
		keeping[section.Name] = true
	}
	ordered := make([]ContextSection, 0, len(kept))
	for _, section := range sections {
		if keeping[section.Name] {
			ordered = append(ordered, section)
		}
	}
	return ordered
}
