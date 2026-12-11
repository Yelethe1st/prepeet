package interview

import "encoding/json"

// Reading the durable timeline: what the candidate said and how each answer
// ended, what the interviewer said, and what the coverage ledger holds.
//
// Every function here decodes interview's own events, whose payloads this
// package defines. They lived in the api's adapter, beside the reads that
// fetch the events, which put the meaning of interview's record in a package
// only one binary could import and the coverage floor never measured. The
// fetching stays in the adapter; what the events say is decided here.

// SpeechSignalsFrom turns durable events into the assembler's inputs.
//
// Assembly runs here, over the events, rather than in the agent's own memory.
// One algorithm over the durable record means a resumed session assembles the
// same answer a replay does, and it means an answer cannot change shape
// because a different worker picked the session up.
//
// A recognition final is a chunk of recognition and not a finished answer, so
// what closes a turn is silence past the candidate's own tolerance, an
// explicit ending, or the length bound. The events carry the first two; the
// gaps between segments carry the silence.
//
// An ending the browser recorded is held rather than folded where it lands.
// The candidate presses done when they finish speaking, and the final for
// what they had just said is usually recognised after the press, so it sits
// later in the record. Folded at once, the press closed the answer without
// that sentence and the sentence opened an answer of its own. Held, it closes
// the answer when the record settles it: the agent's own boundary, which it
// posts after waiting out the same flush and which then speaks for the
// ending; the interviewer speaking; or the end of the record, which is a
// worker that stopped before posting its boundary.
func SpeechSignalsFrom(events []ControlEvent, pacing PacingPolicy) []SpeechSignal {
	var signals []SpeechSignal
	var lastSpeechMS int64
	var haveSpeech bool
	var held *SpeechSignal

	// release folds a held ending, timed at the last thing said before it.
	release := func() {
		if held == nil {
			return
		}
		held.AtMS = lastSpeechMS
		signals = append(signals, *held)
		held = nil
		haveSpeech = false
	}

	for _, event := range events {
		switch event.Type {
		case "transcript.segment.final", "transcript.segment.corrected":
			var segment struct {
				Speaker    string  `json:"speaker"`
				Text       string  `json:"text"`
				StartMs    int64   `json:"start_ms"`
				EndMs      int64   `json:"end_ms"`
				Confidence float64 `json:"confidence"`
			}
			if err := json.Unmarshal(event.Payload, &segment); err != nil {
				continue
			}
			if segment.Speaker != "candidate" {
				// The interviewer speaking is the end of the candidate's
				// turn by construction: a question could not have been asked
				// while they were still answering.
				release()
				if haveSpeech {
					signals = append(signals, SpeechSignal{
						Kind: SignalSilence,
						AtMS: lastSpeechMS + pacing.EffectiveSilenceMS(),
					})
					haveSpeech = false
				}
				continue
			}
			// Silence since the last thing they said, so a pause long enough
			// to end an answer does, and a pause inside one does not.
			if haveSpeech && segment.StartMs > lastSpeechMS {
				signals = append(signals, SpeechSignal{
					Kind: SignalSilence, AtMS: segment.StartMs,
				})
			}
			signals = append(signals, SpeechSignal{
				Kind: SignalFinalSegment, SegmentID: event.EventID,
				Text: segment.Text, StartMS: segment.StartMs, EndMS: segment.EndMs,
				Confidence: segment.Confidence,
			})
			lastSpeechMS, haveSpeech = segment.EndMs, true

		case "candidate.push_to_talk_released":
			// The candidate let go of the key, which is them saying they
			// have finished. Deliberate, and so better information than
			// any threshold over their audio. Held until the record settles
			// the answer, so the sentence still being recognised is part of
			// it; a second press before then is the same ending.
			if held == nil {
				held = &SpeechSignal{Kind: SignalPushToTalkReleased}
			}

		case "candidate.done_answering":
			// The accessible explicit ending, from a control the candidate
			// can reach. Deliberate, like a release, and the only ending
			// there is for somebody whose turn mode does not close on
			// silence. Held the same way.
			if held == nil {
				held = &SpeechSignal{Kind: SignalDoneAnswering}
			}

		case "turn.boundary":
			// The agent's own assembled boundary, which says how the answer
			// ended. It used to fold to "done answering" whatever the kind,
			// which counted every silence timeout as an explicit ending and
			// left the assembler with nothing to assemble. The kind maps to
			// the signal the agent actually saw, so the server's fold and the
			// agent's agree turn for turn.
			var boundary struct {
				Speaker        string `json:"speaker"`
				CompletionKind string `json:"completion_kind"`
			}
			if err := json.Unmarshal(event.Payload, &boundary); err != nil || boundary.Speaker != "candidate" {
				continue
			}
			// The agent's boundary is the ending it saw after its own
			// flush, so it speaks for any press still held rather than
			// closing the answer a second time.
			held = nil
			signals = append(signals, BoundarySignals(boundary.CompletionKind, signals, lastSpeechMS, pacing)...)
			haveSpeech = false

		case "connection.lost":
			signals = append(signals, SpeechSignal{
				Kind: SignalConnectionLost, AtMS: lastSpeechMS,
			})
		case "connection.resumed":
			signals = append(signals, SpeechSignal{
				Kind: SignalConnectionResumed, AtMS: lastSpeechMS,
			})
		}
	}
	release()
	return signals
}

// BoundarySignals are the speech signals an assembled boundary stands for.
//
// A silence timeout is placed one tolerance after the last speech, which is
// where the agent's assembler saw it; an explicit ending is placed at the
// last speech, which is when the candidate acted. A boundary that names no
// kind is from an agent that predates the field, and is read as the explicit
// ending it always was.
//
// A semantic close (ICT-18) is the agent's classifier judging the answer
// finished and silence passing the floor. The server has no classifier, so it
// replays the verdict as a full-confidence reading of the last words folded so
// far, then the silence at the floor, and its assembler closes the answer by
// the same rule the agent's did. Read as anything else, an answer the
// candidate resumed inside the tolerance would merge into the next one, and
// the record would hold fewer answers than the interviewer replied to.
func BoundarySignals(
	kind string, folded []SpeechSignal, lastSpeechMS int64, pacing PacingPolicy,
) []SpeechSignal {
	switch CompletionKind(kind) {
	case CompletedBySilence, CompletedByMaximumLength, CompletedByEndOfStream:
		return []SpeechSignal{{
			Kind: SignalSilence, AtMS: lastSpeechMS + pacing.EffectiveSilenceMS(),
		}}
	case CompletedBySemantic:
		return []SpeechSignal{
			{Kind: SignalEndOfTurnEstimate, SegmentID: lastSegmentID(folded), Confidence: 1},
			{Kind: SignalSilence, AtMS: lastSpeechMS + pacing.EffectiveSemanticFloorMS()},
		}
	case CompletedByPushToTalk:
		return []SpeechSignal{{Kind: SignalPushToTalkReleased, AtMS: lastSpeechMS}}
	default:
		return []SpeechSignal{{Kind: SignalDoneAnswering, AtMS: lastSpeechMS}}
	}
}

// lastSegmentID is the id of the last recognized final among the signals, or
// empty when there is none, which no reading can match.
func lastSegmentID(signals []SpeechSignal) string {
	for i := len(signals) - 1; i >= 0; i-- {
		if signals[i].Kind == SignalFinalSegment {
			return signals[i].SegmentID
		}
	}
	return ""
}

// CandidateSegmentIDs is the set of segments the candidate authored.
//
// An exploration claim must cite one of these. A claim grounded in the
// interviewer's own question would record a dimension as covered because it
// was asked about, which is the model marking its own homework.
func CandidateSegmentIDs(events []ControlEvent) map[string]bool {
	authored := map[string]bool{}
	for _, event := range events {
		if event.Type != "transcript.segment.final" && event.Type != "transcript.segment.corrected" {
			continue
		}
		var segment struct {
			Speaker string `json:"speaker"`
		}
		if err := json.Unmarshal(event.Payload, &segment); err != nil {
			continue
		}
		if segment.Speaker == "candidate" {
			authored[event.EventID] = true
		}
	}
	return authored
}

// FollowUpsFrom counts adaptive probing per coverage item, and the plan's own
// bound on it.
//
// The bound is the tightest any coverage stage sets. A plan whose stages
// disagree is one where the answer to "was this bounded" depends on where the
// interview happened to be, and the strict reading is the one that protects
// the candidate who was probed hardest.
func FollowUpsFrom(
	plan Plan, events []ControlEvent,
) (int, map[string]int) {
	limit := 0
	for _, stage := range plan.Stages {
		if stage.MaxFollowUpsPerTopic == nil {
			continue
		}
		if limit == 0 || *stage.MaxFollowUpsPerTopic < limit {
			limit = *stage.MaxFollowUpsPerTopic
		}
	}

	counts := map[string]int{}
	for _, event := range events {
		if event.Type != "runtime.coverage.updated" {
			continue
		}
		var fact CoverageEvent
		if err := json.Unmarshal(event.Payload, &fact); err != nil {
			continue
		}
		if fact.Kind == "offered" && fact.ItemID != "" {
			counts[fact.ItemID]++
		}
	}
	// The first opportunity on an item is the question the plan owed, not an
	// adaptive probe. Counting it would report every plan as exceeding a bound
	// of zero.
	for item, count := range counts {
		if count <= 1 {
			delete(counts, item)
			continue
		}
		counts[item] = count - 1
	}
	return limit, counts
}

// CoverageFacts is what an accepted proposal changed about the ledger.
//
// A proposal's targets are an intention to ask, and become an offered
// opportunity. Its updates are observations about what the candidate already
// said, and become explorations. Keeping them separate is what stops asking
// about a topic from recording it as covered.
func CoverageFacts(proposal ActionProposal, ledger *Coverage,
	candidateSegments map[string]bool,
) []CoverageEvent {
	var facts []CoverageEvent

	// Observations first: they describe the answer that has already been
	// given, and the ledger requires a response before an exploration.
	for _, update := range proposal.CoverageUpdates {
		if err := ledger.Explored(update, candidateSegments); err != nil {
			// Refused without pretending the dimension was explored, which
			// is the whole point of validating a claim about somebody's
			// answer rather than recording it.
			continue
		}
		facts = append(facts, CoverageEvent{
			ItemID: update.ItemID, Kind: "explored",
			Dimension: update.Dimension, Status: update.Status,
		})
	}

	// A decline in the reading is about the item last offered: the candidate
	// was asked about it and chose to move on. Recorded before the targets,
	// because the proposal carrying the reading is the next question, which
	// may itself be the one respectful alternative.
	if proposal.Interpretation != nil && proposal.Interpretation.Intent == IntentDecline {
		if declined, offered := ledger.LastOffered(); offered {
			if err := ledger.Declined(declined); err == nil {
				facts = append(facts, CoverageEvent{ItemID: declined, Kind: "declined"})
			}
		}
	}

	for _, target := range proposal.CoverageTargets {
		if err := ledger.Offered(target.ItemID, proposal.BasedOnCursor); err != nil {
			// Already offered. A follow-up is a second question about an
			// item whose opportunity was given once, and spends one of the
			// probes the stage allows it; the scheduler and the validator
			// both count these.
			if proposal.Action == ActionFollowUp {
				if err := ledger.FollowedUp(target.ItemID); err == nil {
					facts = append(facts, CoverageEvent{ItemID: target.ItemID, Kind: "followed_up"})
				}
			}
			continue
		}
		facts = append(facts, CoverageEvent{
			ItemID: target.ItemID, Kind: "offered", Cursor: proposal.BasedOnCursor,
		})
	}
	return facts
}

// CoverageFrom folds the ledger out of the accepted events.
//
// Folded rather than stored in a table of its own, for the reason the runtime
// state is: a second place to hold coverage is a second thing that can
// disagree with the transcript it was derived from, and the transcript is what
// a reviewer would be shown.
//
// A fact the ledger cannot take is logged past rather than fatal. It was
// validated when it was accepted, so a refusal here means the fold and the
// timeline disagree, which is a bug in the fold and not a reason to fail an
// interview somebody is sitting in.
func CoverageFrom(plan Plan, events []ControlEvent) *Coverage {
	ledger := NewCoverage(plan)
	for _, event := range events {
		if event.Type != "runtime.coverage.updated" {
			continue
		}
		var fact CoverageEvent
		if err := json.Unmarshal(event.Payload, &fact); err != nil {
			continue
		}
		_ = ledger.Apply(fact)
	}
	return ledger
}

// QuestionsAsked lists the interviewer's own words from the event stream, so
// the model can avoid repeating one rather than be refused for it.
func QuestionsAsked(events []ControlEvent) []string {
	var asked []string
	for _, event := range events {
		if event.Type != "transcript.segment.final" {
			continue
		}
		var segment struct {
			Speaker string `json:"speaker"`
			Text    string `json:"text"`
		}
		if err := json.Unmarshal(event.Payload, &segment); err != nil {
			continue
		}
		if segment.Speaker == "interviewer" && segment.Text != "" {
			asked = append(asked, segment.Text)
		}
	}
	return asked
}

// InterviewerSaid is what the interviewer said, as heard, oldest first.
//
// For the projection's conversation, which a worker joining a session already
// under way resumes from. The final segment's text is what the candidate heard,
// so an interrupted question is read back as far as it got. An empty final is
// a wait or an ending, which said nothing and has nothing to restore. A final
// with no action predates actions being recorded and was a question, which is
// how the runtime fold reads it as well.
func InterviewerSaid(events []ControlEvent) []InterviewerUtterance {
	var said []InterviewerUtterance
	for _, event := range events {
		if event.Type != "transcript.segment.final" {
			continue
		}
		var segment struct {
			Speaker string `json:"speaker"`
			Text    string `json:"text"`
			StartMs int64  `json:"start_ms"`
			Action  string `json:"action"`
		}
		if err := json.Unmarshal(event.Payload, &segment); err != nil {
			continue
		}
		if segment.Speaker != "interviewer" || segment.Text == "" {
			continue
		}
		action := segment.Action
		if action == "" {
			action = string(ActionAskQuestion)
		}
		said = append(said, InterviewerUtterance{
			SegmentID: event.EventID, Text: segment.Text, Action: action, StartMS: segment.StartMs,
		})
	}
	return said
}
