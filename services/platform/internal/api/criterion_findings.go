package api

// Encoding the assessor's per-criterion findings onto the wire.
//
// The generated contract spells this shape as an anonymous struct inside
// CompetencyResultView, so there is no named type to convert to. The alias
// below is that exact shape, written once: an alias rather than a defined
// type, because Go then treats the two as the same type and the encoder
// stays an assignment instead of a conversion nobody can read.

import (
	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// criterionFindingBody is the contract's own shape for one finding.
type criterionFindingBody = struct {
	// Band The anchor this criterion reached, where it reached one.
	Band *string `json:"band,omitempty"`

	// Basis Which part of the criterion the cited evidence bears on.
	Basis       string `json:"basis"`
	CriterionID string `json:"criterion_id"`

	// HigherAnchorGap What the next anchor up would have needed. This is the
	// sentence a practice candidate acts on.
	HigherAnchorGap string `json:"higher_anchor_gap"`

	// LimitingEvidenceIds Evidence that holds the finding back rather than
	// contradicting it: a claim with nothing behind it, an
	// answer that stopped short.
	LimitingEvidenceIds   []string                                      `json:"limiting_evidence_ids"`
	Status                prepeetapi.CompetencyResultViewCriteriaStatus `json:"status"`
	SupportingEvidenceIds []string                                      `json:"supporting_evidence_ids"`
}

// criterionFindings encodes the findings, or nil where no assessor ran.
//
// Nil rather than an empty array, because the field is optional in the
// contract and an empty array would tell a surface "assessed, and it found
// nothing", which is a different statement from "nothing assessed this".
func criterionFindings(findings []CriterionFindingView) *[]criterionFindingBody {
	if len(findings) == 0 {
		return nil
	}
	encoded := make([]criterionFindingBody, 0, len(findings))
	for _, finding := range findings {
		one := criterionFindingBody{
			CriterionID:           finding.CriterionID,
			Status:                prepeetapi.CompetencyResultViewCriteriaStatus(finding.Status),
			SupportingEvidenceIds: finding.SupportingEvidenceIDs,
			LimitingEvidenceIds:   finding.LimitingEvidenceIDs,
			Basis:                 finding.Basis,
			HigherAnchorGap:       finding.HigherAnchorGap,
		}
		// Empty lists rather than null: a surface that maps over them
		// should not have to check first.
		if one.SupportingEvidenceIds == nil {
			one.SupportingEvidenceIds = []string{}
		}
		if one.LimitingEvidenceIds == nil {
			one.LimitingEvidenceIds = []string{}
		}
		if finding.Band != "" {
			band := finding.Band
			one.Band = &band
		}
		encoded = append(encoded, one)
	}
	return &encoded
}
