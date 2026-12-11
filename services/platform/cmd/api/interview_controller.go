package main

// The structured interview controller's side of the adapter: the brief, the
// projection the agent reads, and the proposals it makes. Split from
// interview_adapter.go by concern (T-08); moved, not changed.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// Brief assembles the interviewer's brief entirely from the session's own
// pins: the plan body, and the persona and role, each resolved by the digest
// the bundle froze, so the agent runs exactly what was composed however far
// the registry has moved on since.
//
// Persona and role used to be looked up in the catalogue's current head while
// the plan beside them was pinned. Editing a role while a campaign was open
// therefore briefed later candidates differently, and every session's bundle
// asserted the same configuration throughout: candidates on one campaign
// interviewed to different briefs under one pinned record, with nothing in
// the record able to say so. ICT-02 closed that by pinning the catalogue at
// composition and reading it here by digest.
//
// The session is resolved from the candidate alone, and everything scoped
// afterwards uses the mode and tenant it carries. The agent observes a room
// and a participant; it is in no position to state which tenant owns the
// conversation, so it is not asked to.
func (a interviewAdapter) Brief(ctx context.Context, sessionID, candidateID string) (api.BriefView, error) {
	session, err := a.sessions.SessionForAgent(ctx, sessionID, candidateID)
	if errors.Is(err, interview.ErrNotFound) {
		return api.BriefView{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.BriefView{}, err
	}
	var config struct {
		Role    string `json:"role"`
		Persona string `json:"persona"`
		Minutes int    `json:"minutes"`
	}
	if err := json.Unmarshal(session.Config, &config); err != nil {
		return api.BriefView{}, fmt.Errorf("decoding the session config: %w", err)
	}

	bundle, err := a.sessions.Bundle(ctx, session.ID, session.Mode, candidateID, session.TenantID)
	if err != nil {
		return api.BriefView{}, err
	}
	var pinned struct {
		PinnedInputs []struct {
			ArtifactType string `json:"artifact_type"`
			Digest       string `json:"digest"`
		} `json:"pinned_inputs"`
	}
	if err := json.Unmarshal(bundle, &pinned); err != nil {
		return api.BriefView{}, fmt.Errorf("decoding the bundle: %w", err)
	}

	brief := api.BriefView{SessionID: session.ID, Minutes: config.Minutes, RedoOf: redoOfView(session.Config)}
	var catalogueDigest string
	for _, pin := range pinned.PinnedInputs {
		switch pin.ArtifactType {
		case "plan":
			plan, err := a.registry.GetByDigest(ctx, pin.Digest, session.TenantID)
			if err != nil {
				return api.BriefView{}, fmt.Errorf("resolving the pinned plan: %w", err)
			}
			brief.Plan = plan.Body
		case "catalogue":
			catalogueDigest = pin.Digest
		}
	}

	// A bundle composed before ICT-02 pins no catalogue. Falling back to the
	// current one would be the exact drift this closed, and would do it
	// silently, so an unpinnable brief refuses instead.
	if catalogueDigest == "" {
		return api.BriefView{}, api.ErrBriefUnpinned
	}
	catalogue, err := a.catalogue.ByDigest(ctx, catalogueDigest, session.TenantID)
	if err != nil {
		return api.BriefView{}, err
	}
	briefCast(&brief, catalogue, config.Persona, config.Role)
	if brief.Engine, err = a.studyArm(ctx, session.Mode, candidateID, session.ID, brief.RedoOf != nil); err != nil {
		return api.BriefView{}, err
	}
	return brief, nil
}

// briefCast fills the persona and role the session was composed with, from
// the catalogue its bundle pinned.
func briefCast(brief *api.BriefView, catalogue catalog.Catalogue, personaID, roleID string) {
	for _, persona := range catalogue.Personas {
		if persona.ID == personaID {
			brief.PersonaName, brief.PersonaStyle, brief.PersonaAbout = persona.Name, persona.Style, persona.Description
		}
	}
	for _, role := range catalogue.Roles {
		if role.ID == roleID {
			brief.RoleTitle, brief.Competencies = role.Title, role.Competencies
		}
	}
}

// studyArm answers the engine-comparison arm a session runs on (ICT-21), or
// empty for a session outside the study.
//
// Only practice, and never a retake. Screening is excluded outright, because
// DEC-41 keeps the comparison out of employer authority whoever is enrolled.
// A retake asks one pinned question once, which only the controller can hold
// a model to, and it would retake an answer the study keeps out of
// progression anyway.
//
// A failed read fails the brief rather than briefing composed: an enrolled
// person's session run composed and unrecorded would count as ordinary
// practice in a comparison that meant to measure it.
func (a interviewAdapter) studyArm(ctx context.Context, mode, candidateID, sessionID string, retake bool) (string, error) {
	if a.study == nil || mode != "practice" || retake {
		return "", nil
	}
	arm, inStudy, err := a.study.AssignStudyArm(ctx, candidateID, sessionID)
	if err != nil {
		return "", fmt.Errorf("assigning the engine-comparison arm: %w", err)
	}
	if !inStudy {
		return "", nil
	}
	return arm, nil
}

// SubmitProposal is the only route from a model to a candidate's ears.
//
// It folds the session's current state, validates the proposal against it, and
// on acceptance commits a directive before returning. The order is the whole
// point: the record of what the interviewer was authorized to say exists
// before the words do, so a worker that dies between this call returning and
// the audio starting leaves something the next worker can act on.
//
// A refusal is an outcome rather than an error, because the two kinds call for
// different moves. Stale means the world advanced while the model was
// thinking, which is ordinary in a live conversation and is answered by
// recomputing. Terminal means the proposal will never be admissible, and is
// answered by a plan-aware fallback or a different action.
func (a interviewAdapter) SubmitProposal(ctx context.Context, sessionID, candidateID string, in api.ProposalIn) (api.ProposalOutcomeView, error) {
	session, err := a.sessions.SessionForAgent(ctx, sessionID, candidateID)
	if errors.Is(err, interview.ErrNotFound) {
		return api.ProposalOutcomeView{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.ProposalOutcomeView{}, err
	}

	plan, err := a.boundPlan(ctx, session)
	if err != nil {
		return api.ProposalOutcomeView{}, err
	}
	runtime := interview.RuntimeInputs{
		SessionID: session.ID, BundleDigest: session.BundleDigest, Plan: plan,
	}
	events, state, err := a.foldedState(ctx, session, runtime, candidateID)
	if err != nil {
		return api.ProposalOutcomeView{}, err
	}
	timing, err := a.sessions.TimingPolicyByVersion(ctx, session.TimingPolicyVersion)
	if err != nil {
		timing = interview.TimingPolicy{}
	}

	proposal := interview.ActionProposal{
		SchemaVersion: in.SchemaVersion, ProposalID: in.ProposalID,
		SessionID:       session.ID,
		ConnectionEpoch: in.ConnectionEpoch, BasedOnCursor: in.BasedOnCursor,
		ExpectedStateDigest: in.ExpectedStateDigest,
		Action:              interview.ActionKind(in.Action), StageID: in.StageID,
		TopicID: in.TopicID, Content: in.Content, ReasonCode: in.ReasonCode,
		SourceSegmentIDs: in.SourceSegmentIDs, RequestedWaitMS: in.RequestedWaitMS,
		ObligationID: in.ObligationID, AnswersTurnDigest: in.AnswersTurnDigest,
		Provenance: interview.ModelProvenance{
			Route: in.Route, Model: in.Model, ModelRevision: in.ModelRevision,
			PromptVersion: in.PromptVersion, PolicyVersion: in.PolicyVersion,
		},
	}
	for _, target := range in.CoverageTargets {
		proposal.CoverageTargets = append(proposal.CoverageTargets,
			interview.CoverageTarget{ItemID: target.ItemID, Dimensions: target.Dimensions})
	}
	if len(in.Interpretation) > 0 {
		// Decoded through the same JSON the model sent, so a field the
		// interpreter does not know about is dropped here rather than
		// silently believed further in.
		encoded, err := json.Marshal(in.Interpretation)
		if err != nil {
			return api.ProposalOutcomeView{}, err
		}
		var reading interview.AnswerInterpretation
		if err := json.Unmarshal(encoded, &reading); err != nil {
			return api.ProposalOutcomeView{
				Result:     string(interview.ProposalTerminal),
				ReasonCode: interview.RefusalUngroundedInterpretation,
				Detail:     "the reading attached to this proposal does not decode",
			}, nil
		}
		proposal.Interpretation = &reading
	}
	for _, update := range in.CoverageUpdates {
		proposal.CoverageUpdates = append(proposal.CoverageUpdates, interview.CoverageUpdate{
			ItemID: update.ItemID, Dimension: update.Dimension,
			Status:             interview.ExplorationStatus(update.Status),
			EvidenceSegmentIDs: update.EvidenceSegmentIDs,
		})
	}

	ledger := interview.CoverageFrom(plan, events)
	since, closedTurn := a.advanceEvidence(ctx, session, events, proposal)
	outcome := a.drill.apply(session.ID, proposal, interview.Validation{
		Inputs: runtime, State: state, Mode: session.Mode, Timing: timing,
		RecentQuestions: interview.QuestionsAsked(events), CandidateSegments: interview.CandidateSegmentIDs(events),
		Coverage: ledger, Since: since, ClosedTurnText: closedTurn,
	}.Validate(proposal))

	// Recorded for every outcome, accepted or not, in its own table rather
	// than the timeline: a control event would advance the cursor a proposal
	// binds itself to, and judging one would then make the next one stale
	// for a reason that had nothing to do with the conversation.
	//
	// Not fatal. A refusal rate is worth having and is worth less than the
	// interview it describes.
	bestEffort(ctx, "recording a proposal outcome", a.sessions.RecordOutcome(ctx, session, proposal, outcome))

	view := outcomeView(outcome)
	if outcome.Result != interview.ProposalAccepted && outcome.Result != interview.ProposalNormalized {
		return view, nil
	}

	// The rollout gate again, and deliberately after RecordOutcome. What the
	// controller would have said is the measurement a shadow stage exists to
	// take, so it is judged and recorded in full; what changes here is only
	// whether the judgement becomes a directive.
	//
	// Withholding the projection is the gate that matters, and an agent
	// holding one issued before the stage moved would otherwise keep speaking
	// under a permission the deployment has withdrawn. Rolling back would
	// then mean waiting out every live session rather than taking effect.
	if decision := a.rolloutFor(session); !decision.MaySpeak() {
		return api.ProposalOutcomeView{
			Result:     string(interview.ProposalTerminal),
			ReasonCode: interview.RefusalControllerNotDriving,
			Detail:     decision.Reason,
		}, nil
	}

	// Persist before speak. Everything above this line is a computation that
	// could be repeated; from here the interviewer owes the candidate words.
	// What the interviewer acted on, as the transcript stood when the
	// proposal was computed. A correction landing afterwards changes the
	// record and never this, which is criterion 18's whole requirement.
	actedOn, err := interview.HeardDigest(events, proposal.ConnectionEpoch, proposal.BasedOnCursor)
	if err != nil {
		return api.ProposalOutcomeView{}, err
	}
	directive, claimed, err := a.acceptDirective(ctx, session, outcome.Normalized, actedOn, in.ClaimForSpeech)
	if errors.Is(err, interview.ErrDirectiveInFlight) {
		// Another utterance is already owed or being spoken. Accepting a
		// second would be two questions racing into one candidate's ears,
		// and the model's next proposal should be computed after the first
		// has landed.
		return api.ProposalOutcomeView{
			Result:     string(interview.ProposalStaleRecompute),
			ReasonCode: "DIRECTIVE_IN_FLIGHT",
			Detail:     "an utterance is already owed or being spoken for this session",
		}, nil
	}
	if err != nil {
		return api.ProposalOutcomeView{}, err
	}

	// What this proposal changed about the ledger, written after the
	// directive because coverage describes an interview that is happening: an
	// opportunity recorded for a question that was never authorized would say
	// the candidate had a chance they did not get. And an opportunity is held
	// as proposed until the question is heard (see deliverCoverage), because
	// authorized is not the same as asked either.
	if facts := interview.CoverageFacts(outcome.Normalized, ledger, interview.CandidateSegmentIDs(events)); len(facts) > 0 {
		a.recordCoverage(ctx, session, awaitingDelivery(facts, directive.ID))
	}
	// Acceptance is not delivery. The fold records the obligation only from
	// a final segment containing its complete pinned words and obligation id.

	// The snapshot is written here rather than on a timer, because an
	// accepted directive is the boundary the spec names: it is the moment the
	// interview's position actually changed.
	// A snapshot is an acceleration. Losing one costs a replay on the
	// next read and costs the candidate nothing, so it never fails an
	// utterance the interviewer has already been authorized to say.
	_ = a.sessions.SaveRuntimeSnapshot(ctx, session, state)

	view.Directive = &api.AcceptedDirectiveView{
		DirectiveID: directive.ID, Action: string(directive.Action),
		StageID: directive.StageID, TopicID: directive.TopicID,
		Content: directive.Content, Status: string(directive.Status),
	}
	view.Claimed = claimed
	return view, nil
}

// acceptDirective writes the accepted directive, and claims it for speech in
// the same transaction when the agent asked (ICT-17, ADR-0023). claimed is nil
// when no claim was asked for, so the answer can say nothing about one.
func (a interviewAdapter) acceptDirective(ctx context.Context, session interview.Session, proposal interview.ActionProposal, actedOn string, claim bool) (interview.Directive, *bool, error) {
	if !claim {
		directive, err := a.sessions.AcceptDirective(ctx, session, proposal, actedOn)
		return directive, nil, err
	}
	directive, claimed, err := a.sessions.AcceptAndClaim(ctx, session, proposal, actedOn)
	return directive, &claimed, err
}

// ReportSpeech records what the candidate actually heard.
//
// "started" claims the directive, and the claim is what makes a redelivered
// one spoken once: only a directive still owed moves to speaking, so a second
// worker is told it lost rather than starting a copy over the first.
func (a interviewAdapter) ReportSpeech(ctx context.Context, sessionID, candidateID, directiveID, event, heardText string) (api.DirectiveStateView, error) {
	session, err := a.sessions.SessionForAgent(ctx, sessionID, candidateID)
	if errors.Is(err, interview.ErrNotFound) {
		return api.DirectiveStateView{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.DirectiveStateView{}, err
	}

	switch event {
	case "started":
		directive, claimed, err := a.sessions.ClaimForSpeech(ctx, session, directiveID)
		if err != nil {
			return api.DirectiveStateView{}, err
		}
		if !claimed {
			// Somebody else has it. Reporting the current state rather than
			// an error is what lets the loser carry on without speaking.
			current, found, err := a.sessions.DirectiveInFlight(ctx, session)
			if err != nil {
				return api.DirectiveStateView{}, err
			}
			state := api.DirectiveStateView{DirectiveID: directiveID, Claimed: false}
			if found && current.ID == directiveID {
				state.Status = string(current.Status)
			} else {
				state.Status = string(interview.DirectiveSpoken)
			}
			return state, nil
		}
		return api.DirectiveStateView{
			DirectiveID: directive.ID, Status: string(directive.Status), Claimed: true,
		}, nil

	case "completed", "interrupted":
		status := interview.DirectiveSpoken
		if event == "interrupted" {
			status = interview.DirectiveInterrupted
		}
		if err := a.sessions.FinishSpeech(ctx, session, directiveID, status, heardText); err != nil {
			return api.DirectiveStateView{}, err
		}
		if status == interview.DirectiveSpoken {
			a.deliverCoverage(ctx, session, directiveID)
		}
		return api.DirectiveStateView{
			DirectiveID: directiveID, Status: string(status), Claimed: true,
		}, nil
	}
	return api.DirectiveStateView{}, &api.StartRefusedError{Code: "UNKNOWN_SPEECH_EVENT",
		Message: "That is not a way speech can be reported."}
}

// ControllerContext builds the state the model reasons from (ICT-13).
//
// Everything here is folded from the session's own accepted events against
// its own pinned plan, which is what makes it a projection rather than a
// second record: hand the same session to two workers and they compute the
// same context, and neither of them holds anything the events do not say.
//
// The coverage ledger is rebuilt from the plan on each call rather than
// stored. That is the honest floor until ICT-12's updates are folded into
// runtime state: what it holds today is the plan's obligations and their
// starting state, which is enough for the model to see what is owed and not
// yet enough to see what has been explored.
func (a interviewAdapter) ControllerContext(ctx context.Context, sessionID, candidateID string) (map[string]any, error) {
	session, err := a.sessions.SessionForAgent(ctx, sessionID, candidateID)
	if errors.Is(err, interview.ErrNotFound) {
		return nil, api.ErrSessionMissing
	}
	if err != nil {
		return nil, err
	}

	// The rollout gate, and the place it belongs. A session is controlled
	// exactly when the agent holds a projection, so withholding one is what
	// makes the shadow guarantee real: the interview runs the loop it always
	// ran, the controller observes it from the events, and there is no path
	// from a proposal to a candidate's ears because there are no proposals.
	//
	// Refusing further in would have been worse than not gating at all. The
	// agent speaks only what a directive authorizes, so an observing session
	// that still received a projection would propose, be refused, and sit
	// there in silence with a candidate in the room.
	if decision := a.rolloutFor(session); !decision.MaySpeak() {
		return nil, nil
	}

	plan, err := a.boundPlan(ctx, session)
	if err != nil {
		return nil, err
	}
	runtime := interview.RuntimeInputs{
		SessionID: session.ID, BundleDigest: session.BundleDigest, Plan: plan,
	}
	events, state, err := a.foldedState(ctx, session, runtime, candidateID)
	if err != nil {
		return nil, err
	}

	// Speech a dead worker left in flight is recorded as interrupted before
	// the in-flight read, or the deadlock is served to the new worker as a
	// directive it can never claim.
	if _, err := a.sessions.AbandonStaleSpeech(ctx, session, a.abandonBound()); err != nil {
		return nil, err
	}
	var pending *interview.Directive
	if owed, found, err := a.sessions.DirectiveInFlight(ctx, session); err != nil {
		return nil, err
	} else if found {
		pending = &owed
	}
	timing, err := a.sessions.TimingPolicyByVersion(ctx, session.TimingPolicyVersion)
	if err != nil {
		// A session with no stamped policy is judged by the plan's own
		// ceiling alone, which is stricter than nothing and does not fail
		// the turn a candidate is waiting on.
		timing = interview.TimingPolicy{}
	}

	pacing, bargeIn, speech := a.interactionPolicies(ctx, session)
	context := interview.Project(interview.ProjectionInputs{
		Speech:    speech,
		Pending:   pending,
		Grounding: a.groundingFor(ctx, session),
		Runtime:   runtime, State: state, Mode: session.Mode,
		Coverage: interview.CoverageFrom(plan, events), Timing: timing,
		RecentQuestions: interview.QuestionsAsked(events),
		Turns:           interview.AssembleTurns(interview.SpeechSignalsFrom(events, pacing), pacing),
		Interviewer:     interview.InterviewerSaid(events),
		Pacing:          pacing,
		BargeIn:         bargeIn,
	})
	encoded, err := json.Marshal(context)
	if err != nil {
		return nil, err
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		return nil, err
	}
	return document, nil
}

// boundPlan resolves the session's pinned plan and binds its role coverage.
//
// Both pins come from the bundle, so a session composed months ago runs the
// plan and the catalogue it was composed against however far the registry has
// moved on. A bundle that pins no plan is a session the controller cannot run,
// and saying so beats running an empty one.
func (a interviewAdapter) boundPlan(ctx context.Context, session interview.Session) (interview.Plan, error) {
	bundle, err := a.sessions.Bundle(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID)
	if err != nil {
		return interview.Plan{}, err
	}
	var pinned struct {
		PinnedInputs []struct {
			ArtifactType string `json:"artifact_type"`
			Digest       string `json:"digest"`
		} `json:"pinned_inputs"`
	}
	if err := json.Unmarshal(bundle, &pinned); err != nil {
		return interview.Plan{}, fmt.Errorf("decoding the bundle: %w", err)
	}

	var plan interview.Plan
	var found bool
	var catalogueDigest string
	var rubricDigest string
	for _, pin := range pinned.PinnedInputs {
		switch pin.ArtifactType {
		case "plan":
			artifact, err := a.registry.GetByDigest(ctx, pin.Digest, session.TenantID)
			if err != nil {
				return interview.Plan{}, fmt.Errorf("resolving the pinned plan: %w", err)
			}
			if plan, err = interview.ParsePlan(artifact.Body); err != nil {
				return interview.Plan{}, fmt.Errorf("the pinned plan does not run: %w", err)
			}
			found = true
		case "catalogue":
			catalogueDigest = pin.Digest
		case "rubric":
			rubricDigest = pin.Digest
		}
	}
	if !found {
		return interview.Plan{}, api.ErrBriefUnpinned
	}

	// A retake runs one question, not its parent's interview (PRC-03). It
	// pins the parent's plan so the disclosures are the parent's own words,
	// and is derived from it here, before any role binding, so no coverage
	// the parent owed is ever owed by the retake or closed as unreached
	// when it ends.
	if redo := redoOfView(session.Config); redo != nil {
		return interview.RetakePlan(plan, redo.Question)
	}

	// A role-sourced coverage stage binds here, where the pinned catalogue
	// says which competencies the role actually has. A plan with no such
	// stage binds to itself.
	competencies, err := a.roleCompetencies(ctx, session, catalogueDigest)
	if err != nil {
		return interview.Plan{}, err
	}
	// The candidate's own history decides which of them this session reaches
	// first (PRC-06). Order only: BindRole takes the slice in the order it is
	// given and every competency is still bound, so a wrong reading costs a
	// sequence rather than a topic.
	targeting := a.targetingFor(ctx, session, competencies, rubricDigest)
	return plan.BindRole(targeting.Order)
}

// targetingFor orders a practice session's competencies by what the
// candidate's own sessions have measured.
//
// Never fatal. A history that cannot be read leaves the plan's own order,
// exactly as an unreadable document leaves a session ungrounded: the interview
// the plan describes is always a correct interview, and refusing to compose
// one because a read model was slow would cost somebody their practice.
func (a interviewAdapter) targetingFor(
	ctx context.Context, session interview.Session, competencies []string, rubricDigest string,
) interview.Targeting {
	untargeted := interview.Targeting{Version: interview.TargetingVersion, Order: competencies}
	if a.history == nil {
		return untargeted
	}
	bands := a.pinnedBands(ctx, session, rubricDigest)
	if len(bands) == 0 {
		return untargeted
	}
	return orderFromHistory(ctx, a.history, session, competencies, bands)
}

// composingHistory is what composition reads from the candidate's history:
// whether it may, and then what it says.
type composingHistory interface {
	PersonalisationEnabled(ctx context.Context, owner progression.Owner) (bool, error)
	History(ctx context.Context, owner progression.Owner) ([]progression.Observation, error)
}

// orderFromHistory asks the candidate's switch before it reads anything
// (PRG-06). Turning personalisation off is the candidate saying their
// history should stop shaping what they are asked, and a session ordered by
// it anyway would be the switch honoured by nothing, which it was until this
// read existed. A switch that cannot be read is treated as off: when it is
// unclear whether the history may be used, the plan's own order is the one
// that cannot be wrong about consent.
func orderFromHistory(ctx context.Context, history composingHistory, session interview.Session,
	competencies, bands []string) interview.Targeting {

	untargeted := interview.Targeting{Version: interview.TargetingVersion, Order: competencies}
	owner := progression.Owner{
		Mode: session.Mode, CandidateID: session.CandidateID, TenantID: session.TenantID,
	}
	enabled, err := history.PersonalisationEnabled(ctx, owner)
	if err != nil || !enabled {
		return untargeted
	}
	observations, err := history.History(ctx, owner)
	if err != nil {
		return untargeted
	}
	return interview.TargetOrder(session.Mode, competencies, bands, standingsOf(observations))
}

// pinnedBands reads the band scale out of the rubric this session pinned.
//
// The session's own rubric rather than today's, for the reason every other
// stage resolves by digest: a scale that moved after composition describes a
// different measurement, and ranking this session's readings against it would
// compare two things that were never comparable.
func (a interviewAdapter) pinnedBands(
	ctx context.Context, session interview.Session, digest string,
) []string {
	if digest == "" {
		return nil
	}
	artifact, err := a.registry.GetByDigest(ctx, digest, session.TenantID)
	if err != nil {
		return nil
	}
	rubric, err := evaluation.ParseRubric(artifact.Body)
	if err != nil {
		return nil
	}
	bands := make([]string, 0, len(rubric.Bands))
	for _, band := range rubric.Bands {
		bands = append(bands, band.ID)
	}
	return bands
}

// standingsOf folds a candidate's observation history into one standing per
// competency.
//
// Append-only history, so the rows are the record and this is a read over
// them. A superseded row still counts as a reading that happened; what it does
// not do is supply the band, because a correction exists precisely because the
// earlier reading was wrong about that.
func standingsOf(observations []progression.Observation) []interview.CompetencyStanding {
	superseded := make(map[string]bool, len(observations))
	for _, observation := range observations {
		if observation.Supersedes != "" {
			superseded[observation.Supersedes] = true
		}
	}
	byCompetency := map[string]*interview.CompetencyStanding{}
	// When each competency's standing band was read. Kept apart from the
	// standing's own ObservedAt, which moves on every reading: comparing the
	// band's date against a field the same loop had already advanced meant
	// the first band seen always won and a candidate who improved was ranked
	// on the session they had moved past.
	bandAt := map[string]time.Time{}
	for _, observation := range observations {
		standing, known := byCompetency[observation.CompetencyID]
		if !known {
			standing = &interview.CompetencyStanding{CompetencyID: observation.CompetencyID}
			byCompetency[observation.CompetencyID] = standing
		}
		if observation.Status == "assessed" && observation.Band != "" {
			standing.Assessed++
		} else {
			standing.Unassessed++
		}
		if observation.ObservedAt.After(standing.ObservedAt) {
			standing.ObservedAt = observation.ObservedAt
		}
		// The most recent reading that placed a band and was not corrected. A
		// thin session after a placed one says nothing about the competency,
		// so it does not erase what the placed one said.
		if superseded[observation.ID] || observation.Band == "" {
			continue
		}
		if standing.Band == "" || observation.ObservedAt.After(bandAt[observation.CompetencyID]) {
			standing.Band = observation.Band
			standing.BandAt = observation.ObservedAt
			bandAt[observation.CompetencyID] = observation.ObservedAt
		}
	}
	standings := make([]interview.CompetencyStanding, 0, len(byCompetency))
	for _, standing := range byCompetency {
		standings = append(standings, *standing)
	}
	return standings
}

// advanceEvidence is what the compatible-advance rule judges (ICT-19): the
// events after the proposal's cursor in its epoch, and the text of the last
// candidate turn as the server assembles it. Gathered only for a proposal
// behind the cursor that declares the answer it responds to; for any other
// both are empty and the rule never runs.
func (a interviewAdapter) advanceEvidence(ctx context.Context, session interview.Session, events []interview.ControlEvent, proposal interview.ActionProposal) ([]interview.ControlEvent, string) {
	if proposal.AnswersTurnDigest == "" {
		return nil, ""
	}
	var since []interview.ControlEvent
	for _, event := range events {
		if event.Epoch == proposal.ConnectionEpoch && event.Sequence > proposal.BasedOnCursor {
			since = append(since, event)
		}
	}
	if len(since) == 0 {
		return nil, ""
	}
	pacing, _, _ := a.interactionPolicies(ctx, session)
	turns := interview.AssembleTurns(interview.SpeechSignalsFrom(events, pacing), pacing)
	if len(turns) == 0 {
		return since, ""
	}
	return since, turns[len(turns)-1].Text
}

// outcomeView is validation's answer as the API states it, before any
// directive: what was decided, why, and on a refusal about the action, what
// the moment would have accepted instead.
func outcomeView(outcome interview.ProposalOutcome) api.ProposalOutcomeView {
	view := api.ProposalOutcomeView{
		Result: string(outcome.Result), ReasonCode: outcome.ReasonCode,
		Detail: outcome.Detail, AdmittedBy: outcome.AdmittedBy,
	}
	for _, action := range outcome.Admissible {
		view.Admissible = append(view.Admissible, string(action))
	}
	return view
}
