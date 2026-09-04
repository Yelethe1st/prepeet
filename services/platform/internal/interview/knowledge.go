package interview

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// Answering a candidate's question, from approved words only.
//
// People ask things mid-interview. How long is left, whether they can have a
// moment, what happens next, who to contact about their data. Refusing all of
// it is unhelpful and slightly inhuman.
//
// Letting the model answer freely is worse. An interviewer that can write its
// own answers is an agent making commitments on a company's behalf, and the
// first time it invents a salary band or a start date somebody will hold the
// company to it. There is no good way to un-say that to a candidate.
//
// So there is a pinned pack of approved wording. The model chooses which entry
// applies; Go verifies the pin, the validity window, the mode and the topic,
// and serves the approved words byte for byte. When nothing applies there is a
// pinned way to say so, because a gap the model has to fill is a gap it will.

// KnowledgeSchemaVersion names the pack's shape.
const KnowledgeSchemaVersion = "interview-knowledge-1"

// excludedTopics may not be pinned without explicit governance.
//
// Refused at publication rather than at the moment somebody asks. By then the
// words are already approved, and the person answering has no reason to doubt
// them: an interviewer stating a salary band reads exactly like an
// interviewer stating the interview length.
var excludedTopics = map[string]bool{
	"compensation": true, "salary": true, "pay": true, "equity": true,
	"legal": true, "employment_terms": true, "contract": true,
	"application_status": true, "hiring_decision": true, "outcome": true,
}

// KnowledgeEntry is one approved answer.
type KnowledgeEntry struct {
	ID     string   `json:"id"`
	Topics []string `json:"topics"`
	// Content is served byte for byte and never paraphrased. A model
	// permitted to reword an approved answer is a model writing the answer.
	Content string `json:"content"`
	// ValidFrom and ValidUntil bound when this is true. Approved answers go
	// stale: "we come back within a week" stops being true when the process
	// changes, and an interview still saying it is making a promise nobody
	// approved any more.
	ValidFrom    *time.Time `json:"valid_from,omitempty"`
	ValidUntil   *time.Time `json:"valid_until,omitempty"`
	AllowedModes []string   `json:"allowed_modes"`
}

// KnowledgePack is the tenant-approved set, pinned into the session bundle.
type KnowledgePack struct {
	SchemaVersion string           `json:"schema_version"`
	Entries       []KnowledgeEntry `json:"entries"`
	// DeferTemplate is the approved way to say an answer is not available
	// here. A pack without one leaves every gap as a moment the model has to
	// fill, and it will.
	DeferTemplate string `json:"defer_template"`
	// Digest is checked against the bundle's pin before anything is served.
	Digest string `json:"digest,omitempty"`
}

// KnowledgeRequest is what the controller knows about the question asked.
type KnowledgeRequest struct {
	Mode   string
	Topic  string
	At     time.Time
	Digest string
}

// Sealed answers the pack with its digest computed.
func (p KnowledgePack) Sealed() KnowledgePack {
	p.Digest = ""
	body, err := json.Marshal(p)
	if err != nil {
		return p
	}
	sum := sha256.Sum256(body)
	p.Digest = "sha256:" + hex.EncodeToString(sum[:])
	return p
}

// Verify refuses a pack that may not be pinned.
func (p KnowledgePack) Verify() error {
	if p.SchemaVersion != KnowledgeSchemaVersion {
		return fmt.Errorf("interview: the knowledge pack is %q and this reader implements %q",
			p.SchemaVersion, KnowledgeSchemaVersion)
	}
	if p.DeferTemplate == "" {
		return fmt.Errorf(
			"interview: the pack has no way to say an answer is unavailable, so every gap is one the model has to fill")
	}
	seen := map[string]bool{}
	for _, entry := range p.Entries {
		if entry.ID == "" || entry.Content == "" {
			return fmt.Errorf("interview: a knowledge entry has no id or no content")
		}
		if seen[entry.ID] {
			return fmt.Errorf("interview: two knowledge entries share the id %q", entry.ID)
		}
		seen[entry.ID] = true
		if len(entry.AllowedModes) == 0 {
			return fmt.Errorf("interview: entry %q is approved for no mode", entry.ID)
		}
		if len(entry.Topics) == 0 {
			return fmt.Errorf("interview: entry %q covers no topic, so nothing could match it", entry.ID)
		}
		for _, topic := range entry.Topics {
			if excludedTopics[topic] {
				return fmt.Errorf(
					"interview: entry %q covers %q, which an interview may not answer without explicit governance",
					entry.ID, topic)
			}
		}
	}
	return nil
}

// Answer serves one approved entry, or says why it may not.
//
// Every check is a way an approved answer stops being the right one to give,
// and each is refused separately so a reviewer reading a refusal knows which.
func (p KnowledgePack) Answer(entryID string, request KnowledgeRequest) (string, error) {
	if err := p.Verify(); err != nil {
		return "", err
	}
	if request.Digest != "" && request.Digest != p.Digest {
		// The pack was edited after the session pinned it, so this is not
		// the pack the tenant approved and serving from it is serving
		// unapproved words.
		return "", fmt.Errorf(
			"interview: the session pinned knowledge pack %s and this one is %s",
			request.Digest, p.Digest)
	}

	for _, entry := range p.Entries {
		if entry.ID != entryID {
			continue
		}
		if !contains(entry.AllowedModes, request.Mode) {
			return "", fmt.Errorf("interview: entry %q is approved for %v and this is a %s interview",
				entry.ID, entry.AllowedModes, request.Mode)
		}
		if request.Topic != "" && !contains(entry.Topics, request.Topic) {
			// Stops a model reaching for a plausible entry when nothing
			// fits. An approved answer about accommodations, served to
			// somebody asking about pay, is a non-answer delivered
			// confidently.
			return "", fmt.Errorf("interview: entry %q covers %v and the question was about %q",
				entry.ID, entry.Topics, request.Topic)
		}
		if entry.ValidFrom != nil && request.At.Before(*entry.ValidFrom) {
			return "", fmt.Errorf("interview: entry %q is not approved until %s",
				entry.ID, entry.ValidFrom.Format(time.RFC3339))
		}
		if entry.ValidUntil != nil && request.At.After(*entry.ValidUntil) {
			return "", fmt.Errorf("interview: entry %q stopped being approved at %s",
				entry.ID, entry.ValidUntil.Format(time.RFC3339))
		}
		return entry.Content, nil
	}
	return "", fmt.Errorf(
		"interview: nothing approved covers %q, so the interviewer defers rather than answering",
		entryID)
}

// DiscourseResponse is what the controller does about what the candidate was
// doing.
//
// The model reads the discourse act; the controller decides the response.
// Leaving any of these to the model would let a classification become a
// decision, which is the boundary the whole design rests on.
type DiscourseResponse string

const (
	// RespondRephrase restates the accepted question without widening what
	// it assesses or hinting at a preferred answer.
	RespondRephrase DiscourseResponse = "rephrase"
	// RespondRepeat replays under the heard-content and repetition policy.
	RespondRepeat DiscourseResponse = "repeat"
	// RespondExtendSilence gives more time, within the accommodation and
	// maximum-answer rules and never beyond them.
	RespondExtendSilence DiscourseResponse = "extend_silence"
	// RespondAnswerFromPack serves approved words or defers.
	RespondAnswerFromPack DiscourseResponse = "answer_from_pack"
	// RespondAcknowledgeAndMoveOn records the opportunity and the decline,
	// offers an allowed alternative if there is one, and moves on. Declining
	// is a choice somebody is entitled to make.
	RespondAcknowledgeAndMoveOn DiscourseResponse = "acknowledge_and_move_on"
	// RespondSupersedeMemory moves what the model believes forward while
	// preserving the transcript and what was already acted on.
	RespondSupersedeMemory DiscourseResponse = "supersede_memory"
	// RespondRedirectOnce redirects without shaming; a second is the plan's
	// move-on rule rather than a third attempt.
	RespondRedirectOnce DiscourseResponse = "redirect_once"
	// RespondStopImmediately honours the request. Not weighed against
	// remaining coverage: somebody asking to stop is asking to stop.
	RespondStopImmediately DiscourseResponse = "stop_immediately"
	// RespondEscalate uses an approved escalation action and improvises no
	// clinical, legal or emergency advice.
	RespondEscalate DiscourseResponse = "escalate"
	// RespondClarifyOrAbstain is what unclear gets. Silently classifying an
	// event in the most convenient way is how a decline becomes an answer.
	RespondClarifyOrAbstain DiscourseResponse = "clarify_or_abstain"
	// RespondContinue is an ordinary answer: carry on with the plan.
	RespondContinue DiscourseResponse = "continue"
)

var discourseResponses = map[Intent]DiscourseResponse{
	IntentAnswer:                RespondContinue,
	IntentPartialAnswer:         RespondContinue,
	IntentClarificationRequest:  RespondRephrase,
	IntentRepeatRequest:         RespondRepeat,
	IntentContinueThinking:      RespondExtendSilence,
	IntentInformationalQuestion: RespondAnswerFromPack,
	IntentDecline:               RespondAcknowledgeAndMoveOn,
	IntentCorrection:            RespondSupersedeMemory,
	IntentOffTopic:              RespondRedirectOnce,
	IntentStopRequest:           RespondStopImmediately,
	IntentUnsafeOrEmergency:     RespondEscalate,
	IntentUnresolved:            RespondClarifyOrAbstain,
}

// RespondTo answers what the controller does about one discourse act.
func RespondTo(intent Intent) DiscourseResponse {
	if response, known := discourseResponses[intent]; known {
		return response
	}
	// An intent nobody implemented gets the cautious answer rather than the
	// convenient one.
	return RespondClarifyOrAbstain
}

// IsDeterministic says whether this reading overrides interview optimisation.
//
// Two, and only two. A stop request is about somebody's consent to continue,
// and unsafe content is about their safety; neither is a thing to weigh
// against remaining coverage. Everything else is the model's suggestion and
// the controller may disagree with it.
func IsDeterministic(intent Intent) bool {
	return intent == IntentStopRequest || intent == IntentUnsafeOrEmergency
}
