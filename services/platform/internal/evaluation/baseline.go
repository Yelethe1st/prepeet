package evaluation

// Personal delivery baselines: ART-07.
//
// A candidate is compared with their own history, never with a universal
// standard. A baseline exists only after MinBaselineSessions measured
// practice sessions, and the range it draws is the middle half of those
// sessions' own values: guidance about where this person usually sits,
// deliberately not a target. Screening is unreachable by construction:
// the history is read under the candidate's practice scope, and a
// screening analysis lives under a tenant that scope cannot see.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/evaluation/db"
)

// MinBaselineSessions is the documented minimum before a range is drawn.
// Fewer sessions describe the sessions, not the person.
const MinBaselineSessions = 5

// BaselineVersion names the derivation.
const BaselineVersion = "baseline-2"

// BaselineNote ships with every baseline: a range is where this person
// usually sits, never a correct rate.
const BaselineNote = "These ranges are where your own measured sessions usually sit. " +
	"They are guidance about you, not a target: there is no correct speaking rate."

// Range is the middle half of a metric's history.
type Range struct {
	Low  float64 `json:"low"`
	High float64 `json:"high"`
}

// Baseline is one candidate's personal ranges, or the honest absence.
type Baseline struct {
	BaselineVersion  string           `json:"baseline_version"`
	SessionsMeasured int              `json:"sessions_measured"`
	MinimumSessions  int              `json:"minimum_sessions"`
	Ready            bool             `json:"ready"`
	Ranges           map[string]Range `json:"ranges"`
	Note             string           `json:"note"`
}

// ArticulationHistory answers every delivery analysis the scope can see
// for the given mode, oldest first.
func (s *Store) ArticulationHistory(ctx context.Context, ref SessionRef) ([]Articulation, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("evaluation: beginning history: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, ref); err != nil {
		return nil, err
	}
	rows, err := db.New(tx).ListArticulation(ctx, ref.Mode)
	if err != nil {
		return nil, fmt.Errorf("evaluation: listing articulation: %w", err)
	}
	history := make([]Articulation, 0, len(rows))
	for _, row := range rows {
		var warnings []string
		_ = json.Unmarshal(row.Warnings, &warnings)
		history = append(history, Articulation{
			ID: row.ID, SessionID: row.SessionID, Status: row.Status, Warnings: warnings,
			Document: json.RawMessage(row.Analysis), CalculationVersion: row.CalculationVersion,
			PolicyVersion: row.PolicyVersion, InputDigest: row.InputDigest, CreatedAt: row.CreatedAt,
		})
	}
	return history, nil
}

// baselineMetrics are the analysis metrics a range is drawn for.
var baselineMetrics = []string{"words_per_minute", "fillers_per_100_words", "long_pause_count"}

// DeriveBaseline draws the ranges from assessable analyses, or answers
// the honest absence with the count and the minimum.
func DeriveBaseline(history []Articulation) Baseline {
	values := map[string][]float64{}
	measured := 0
	for _, analysis := range history {
		if analysis.Status != "assessable" && analysis.Status != "partially_assessable" {
			continue
		}
		var document struct {
			Metrics map[string]float64 `json:"metrics"`
		}
		if err := json.Unmarshal(analysis.Document, &document); err != nil || document.Metrics == nil {
			continue
		}
		measured++
		for _, metric := range baselineMetrics {
			if value, present := document.Metrics[metric]; present {
				values[metric] = append(values[metric], value)
			}
		}
	}

	baseline := Baseline{
		BaselineVersion: BaselineVersion, SessionsMeasured: measured,
		MinimumSessions: MinBaselineSessions, Ranges: map[string]Range{}, Note: BaselineNote,
	}
	if measured < MinBaselineSessions {
		return baseline
	}
	baseline.Ready = true
	for _, metric := range baselineMetrics {
		series := values[metric]
		if len(series) < MinBaselineSessions {
			continue
		}
		sort.Float64s(series)
		baseline.Ranges[metric] = Range{
			Low:  quantile(series, 0.25),
			High: quantile(series, 0.75),
		}
	}
	return baseline
}

// quantile is the nearest-rank value at q of a sorted series: no
// interpolation, so a range is always made of values that occurred.
//
// Nearest rank is ceil(q*n). baseline-1 rounded instead, which agrees at
// eight sessions and not at five, where it drew the low end from the
// slowest session and left the range leaning low.
func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := int(math.Ceil(q * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

// DeliveryReading is one dimension's level from one measured session,
// with the versions that make two readings comparable.
//
// The shape progression's goal tracking reads, produced here because the
// analyses live here. Deliberately not progression's own type: this
// context does not import that one, and cmd translates, which is where a
// cross-context read belongs.
type DeliveryReading struct {
	AnalysisID string
	SessionID  string
	Dimension  string
	Level      string
	// ProfileVersion pins the scale, exactly as a rubric reference pins a
	// competency's: a profile that changes what "solid" means makes older
	// readings incomparable rather than quietly wrong.
	ProfileVersion     string
	CalculationVersion string
	ObservedAt         time.Time
}

// DeliveryReadings reads a scope's history into per-dimension readings.
//
// Only assessable analyses and only dimensions that were measured: a
// dimension the calculator could not assess has no level, and inventing
// one would make an absence look like a poor result, which is the rule
// this whole context is built around.
func (s *Store) DeliveryReadings(ctx context.Context, ref SessionRef) ([]DeliveryReading, error) {
	history, err := s.ArticulationHistory(ctx, ref)
	if err != nil {
		return nil, err
	}
	readings := make([]DeliveryReading, 0, len(history))
	for _, analysis := range history {
		var document struct {
			Profile struct {
				ProfileVersion string `json:"profile_version"`
				Dimensions     map[string]struct {
					Level string `json:"level"`
				} `json:"dimensions"`
			} `json:"profile"`
		}
		if err := json.Unmarshal(analysis.Document, &document); err != nil {
			// A stored analysis that no longer decodes is a bug in what
			// wrote it. It is skipped rather than failing the read: a
			// candidate's goals should not stop tracking because one old
			// session's document is unreadable.
			continue
		}
		for dimension, reading := range document.Profile.Dimensions {
			if reading.Level == "" || reading.Level == "not_assessable" {
				continue
			}
			readings = append(readings, DeliveryReading{
				AnalysisID: analysis.ID, SessionID: analysis.SessionID,
				Dimension: dimension, Level: reading.Level,
				ProfileVersion:     document.Profile.ProfileVersion,
				CalculationVersion: analysis.CalculationVersion,
				ObservedAt:         analysis.CreatedAt,
			})
		}
	}
	sort.Slice(readings, func(i, j int) bool {
		if readings[i].ObservedAt.Equal(readings[j].ObservedAt) {
			return readings[i].Dimension < readings[j].Dimension
		}
		return readings[i].ObservedAt.Before(readings[j].ObservedAt)
	})
	return readings, nil
}
