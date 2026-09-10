package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
)

// What the feedback report says, and the two things it must never say.
//
// It must not print a percentage of a handful of answers, because a
// hundred percent of two is the most misleading number this table can
// produce. And it must not read an empty window as a healthy one: nobody
// pressing a thumb is not the same as everybody agreeing.

func rate(digest, kind, dimension string, verdicts, unhelpful int) evaluation.InsightRate {
	return evaluation.InsightRate{
		ArtifactDigest: digest, PolicyVersion: "articulation-practice-v1",
		Kind: kind, Dimension: dimension,
		Verdicts: verdicts, Unhelpful: unhelpful,
		FirstVerdict: time.Now().Add(-72 * time.Hour), LastVerdict: time.Now(),
	}
}

func TestTheReportRanksByShareAndNamesTheArtifact(t *testing.T) {
	rendered := renderFeedback([]evaluation.InsightRate{
		rate("sha256:aaaaaaaaaaaaaaaaaaaaaaaa", "priority", "structure", 40, 4),
		rate("sha256:bbbbbbbbbbbbbbbbbbbbbbbb", "priority", "precision", 30, 21),
	}, 30)

	// The worst-received first: the point of the report is what to look at.
	worst := strings.Index(rendered, "precision")
	best := strings.Index(rendered, "structure")
	if worst < 0 || best < 0 || worst > best {
		t.Fatalf("the report does not lead with the worst-received insight:\n%s", rendered)
	}
	if !strings.Contains(rendered, "bbbbbbbbbbbbbbbb") {
		t.Fatalf("the artifact version is not named:\n%s", rendered)
	}
	if !strings.Contains(rendered, "70%") {
		t.Fatalf("the share is not reported:\n%s", rendered)
	}
}

func TestAHandfulOfAnswersIsNotAPercentage(t *testing.T) {
	rendered := renderFeedback([]evaluation.InsightRate{
		rate("sha256:cccccccccccccccccccccccc", "drill", "", 2, 2),
	}, 30)

	if strings.Contains(rendered, "100%") {
		t.Fatalf("two answers were reported as a rate:\n%s", rendered)
	}
	if !strings.Contains(rendered, "too few") {
		t.Fatalf("the thin row does not say why it has no share:\n%s", rendered)
	}
	// Shown rather than hidden: an insight nobody answers about is a
	// different problem from one everybody rejects.
	if !strings.Contains(rendered, "drill") {
		t.Fatalf("the thin row was hidden:\n%s", rendered)
	}
}

func TestAnEmptyWindowSaysNobodyAnsweredRatherThanNothingIsWrong(t *testing.T) {
	rendered := renderFeedback(nil, 7)

	if !strings.Contains(rendered, "nobody pressed a thumb") {
		t.Fatalf("silence was reported as agreement:\n%s", rendered)
	}
}

func TestTheReportSaysWhatAThumbsDownMeans(t *testing.T) {
	// The misreading ART-09 names: a rejection read as "this was harsh"
	// rather than "this did not describe me". Only the second is a quality
	// signal, and tuning on the first is how the honest coaching goes.
	rendered := renderFeedback([]evaluation.InsightRate{
		rate("sha256:dddddddddddddddddddddddd", "priority", "fluency", 25, 5),
	}, 30)

	if !strings.Contains(rendered, "did not describe me") {
		t.Fatalf("the report does not say what a verdict means:\n%s", rendered)
	}
	if !strings.Contains(rendered, "not actionable on its own") {
		t.Fatalf("the report does not say an individual verdict is not a finding:\n%s", rendered)
	}
}

func TestAShareOfNothingIsZeroRatherThanUndefined(t *testing.T) {
	empty := evaluation.InsightRate{Verdicts: 0, Unhelpful: 0}
	if empty.Share() != 0 {
		t.Fatalf("share = %v", empty.Share())
	}
}
