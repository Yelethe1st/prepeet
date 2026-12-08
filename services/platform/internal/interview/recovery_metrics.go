package interview

// Recoveries after two refused proposals, per session (ADR-0030). When the
// model's proposal and its reconsideration are both refused, the agent
// proposes the plan's own question once, on RouteRecovery. Counted from the
// route stored with each judgement, because a refused recovery is never
// spoken and so leaves no boundary to count it from.

// RouteRecovery is the route the agent proposes a recovery question on. It is
// provenance, not control: Go validates the question like any other.
const RouteRecovery = "interviewer-recovery"

// RecoveryCounts is the recovery line in a session's measurement.
type RecoveryCounts struct {
	// Proposed counts every judgement on the recovery route, including a
	// stale one proposed again as it stood.
	Proposed int `json:"proposed"`
	// Asked is recoveries accepted, which the candidate then heard.
	Asked int `json:"asked"`
	Stale int `json:"stale"`
	// Refused is recoveries refused outright: a candidate who finished an
	// answer and heard nothing. The number ADR-0030 asks to watch.
	Refused int `json:"refused"`
}

// observeRecovery adds one judgement to the recovery line. The line exists
// only once a recovery was proposed, so a session that never needed one reads
// as such rather than as measured and zero.
func (f *loopFold) observeRecovery(judged ProposalJudgement) {
	if judged.Route != RouteRecovery {
		return
	}
	if f.metrics.RefusalRecovery == nil {
		f.metrics.RefusalRecovery = &RecoveryCounts{}
	}
	line := f.metrics.RefusalRecovery
	line.Proposed++
	switch judged.Result {
	case string(ProposalAccepted), string(ProposalNormalized):
		line.Asked++
	case string(ProposalStaleRecompute):
		line.Stale++
	default:
		line.Refused++
	}
}
