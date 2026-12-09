// Package candidate owns the candidate's own data: their profile, and in
// later tickets their documents, extracted facts and private evidence.
//
// Everything here is owner-scoped. No tenant authority reaches it through any
// route - IAM-06's guarantee, which the candidate schema's structural guards
// enforce below this package and this package must never work around.
//
// Implements PRO-01.
package candidate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/candidate/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
)

// Profile is the candidate's own record: practice targets, interview
// defaults, accessibility and notification preferences.
//
// Every field is optional. PRO-01 requires a partial profile to be usable,
// so the zero value of this struct IS a valid profile - the one every
// candidate has before their first save.
type Profile struct {
	Disciplines            []string
	TargetRoles            []string
	Seniority              string
	CareerContext          string
	DefaultDurationMinutes int
	DefaultStyle           string
	DefaultPressure        string

	// The accessibility preferences the prepare and live screens honour by
	// default. Voluntarily stored, per the domain model.
	ExtendedTime       bool
	Captions           bool
	ReducedMotion      bool
	AccessibilityNotes string

	NotifyProductUpdates    bool
	NotifyPracticeReminders bool
	// NotifyResults is being told your own results are ready. Its own
	// answer rather than part of the reminders one: nudging somebody to
	// practise and telling them an outcome they are waiting for are
	// different questions, and somebody may well want one and not the
	// other.
	NotifyResults bool

	// QuietHours is when this candidate would rather not hear from us, in
	// their own local time. Zero means they have not said, which is
	// different from a window of zero length.
	QuietHours QuietHours

	UpdatedAt time.Time
}

// QuietHours is a window in the candidate's own local day.
//
// Minutes from midnight rather than a time, because the arithmetic is
// minutes and a time carries a date nobody has. A window that wraps
// midnight is the normal case: most people's quiet hours do.
type QuietHours struct {
	StartMinute int
	EndMinute   int
	// Zone is the IANA name the window is expressed in. Empty means the
	// candidate set hours and did not say where they are, and the window
	// is then applied in UTC rather than guessed at from an address
	// nobody asked for.
	Zone string
	// Set says whether the candidate has quiet hours at all.
	Set bool
}

// Validation refusals, each a stable code the API maps to a field error.
var (
	ErrQuietHoursInvalid    = errors.New("candidate: QUIET_HOURS_INVALID: quiet hours are minutes from midnight, both ends or neither")
	ErrTimeZoneUnknown      = errors.New("candidate: TIME_ZONE_UNKNOWN: that is not a time zone this system knows")
	ErrCareerContextTooLong = errors.New("candidate: CAREER_CONTEXT_TOO_LONG: keep the career context under 4000 characters")
	ErrTooManyEntries       = errors.New("candidate: TOO_MANY_ENTRIES: at most 20 disciplines or target roles")
	ErrEntryTooLong         = errors.New("candidate: ENTRY_TOO_LONG: keep each discipline or role under 80 characters")
	ErrPressureUnknown      = errors.New("candidate: PRESSURE_UNKNOWN: pressure is low, standard or high")
	ErrDurationOutOfRange   = errors.New("candidate: DURATION_OUT_OF_RANGE: a default duration is between 10 and 90 minutes")
)

// Refusal names the profile field a validation error belongs to.
//
// The sentinel alone was not enough: TOO_MANY_ENTRIES and ENTRY_TOO_LONG
// guard two lists, and a form told "disciplines" about a target role points
// at the input that is fine. The field is the profile column's name, which
// is also the name the API speaks, so the adapter passes it through.
type Refusal struct {
	Field string
	Err   error
}

func (r *Refusal) Error() string { return r.Err.Error() }
func (r *Refusal) Unwrap() error { return r.Err }

func refused(field string, err error) error { return &Refusal{Field: field, Err: err} }

// Service is the candidate use cases.
type Service struct {
	store *Store
}

// NewService builds the service.
func NewService(store *Store) *Service {
	return &Service{store: store}
}

// GetProfile returns the candidate's profile, empty if never saved.
//
// Absence is not an error: a candidate who never opened the profile screen
// has the empty profile, and telling them "not found" about their own record
// would make the first visit look broken.
func (s *Service) GetProfile(ctx context.Context, userID string) (Profile, error) {
	return s.store.Get(ctx, userID)
}

// SaveProfile validates and stores the whole profile.
//
// Whole-record replace rather than patch: the profile is one screen, the
// screen submits what it shows, and field-level merges are where two tabs
// quietly assemble a profile neither of them displayed.
func (s *Service) SaveProfile(ctx context.Context, userID string, profile Profile) (Profile, error) {
	if err := validate(profile); err != nil {
		return Profile{}, err
	}
	if err := s.store.Upsert(ctx, userID, normalise(profile)); err != nil {
		return Profile{}, err
	}
	return s.store.Get(ctx, userID)
}

// validate refuses what the schema cannot express.
func validate(profile Profile) error {
	if len(profile.CareerContext) > 4000 {
		return ErrCareerContextTooLong
	}
	for _, list := range []struct {
		field   string
		entries []string
	}{
		{"disciplines", profile.Disciplines},
		{"target_roles", profile.TargetRoles},
	} {
		if len(list.entries) > 20 {
			return refused(list.field, ErrTooManyEntries)
		}
		for _, entry := range list.entries {
			if len(entry) > 80 {
				return refused(list.field, ErrEntryTooLong)
			}
		}
	}
	switch profile.DefaultPressure {
	case "", "low", "standard", "high":
	default:
		return ErrPressureUnknown
	}
	if profile.DefaultDurationMinutes != 0 &&
		(profile.DefaultDurationMinutes < 10 || profile.DefaultDurationMinutes > 90) {
		return ErrDurationOutOfRange
	}
	if profile.QuietHours.Set {
		for _, minute := range []int{profile.QuietHours.StartMinute, profile.QuietHours.EndMinute} {
			if minute < 0 || minute > 1439 {
				return ErrQuietHoursInvalid
			}
		}
	}
	if zone := strings.TrimSpace(profile.QuietHours.Zone); zone != "" {
		// Checked here rather than trusted, because a zone this process
		// cannot load would make the window silently mean UTC, and
		// somebody would be woken at the wrong hour by a setting that
		// looked correct on the screen where they set it.
		if _, err := time.LoadLocation(zone); err != nil {
			return ErrTimeZoneUnknown
		}
	}
	return nil
}

// normalise trims and drops empty entries, so "React, , Go" is two
// disciplines rather than three, and does nothing cleverer: these are the
// candidate's own words until CAT-03's catalogue exists.
func normalise(profile Profile) Profile {
	profile.Disciplines = cleaned(profile.Disciplines)
	profile.TargetRoles = cleaned(profile.TargetRoles)
	profile.Seniority = strings.TrimSpace(profile.Seniority)
	profile.CareerContext = strings.TrimSpace(profile.CareerContext)
	return profile
}

func cleaned(entries []string) []string {
	kept := make([]string, 0, len(entries))
	for _, entry := range entries {
		if trimmed := strings.TrimSpace(entry); trimmed != "" {
			kept = append(kept, trimmed)
		}
	}
	return kept
}

// Store persists profiles, always as the owner.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore builds the store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Get reads the owner's profile, or the empty one.
func (s *Store) Get(ctx context.Context, userID string) (Profile, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Profile{}, fmt.Errorf("candidate: beginning read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return Profile{}, err
	}

	row, err := db.New(tx).GetProfile(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		// The empty profile every candidate has before their first save.
		// Both notification defaults are on, which is what the columns
		// default to: a candidate who never opened the settings screen
		// should be told when their own results arrive.
		return Profile{NotifyPracticeReminders: true, NotifyResults: true}, nil
	}
	if err != nil {
		return Profile{}, fmt.Errorf("candidate: reading profile: %w", err)
	}
	return Profile{
		Disciplines:             row.Disciplines,
		TargetRoles:             row.TargetRoles,
		Seniority:               row.Seniority,
		CareerContext:           row.CareerContext,
		DefaultDurationMinutes:  int(row.DefaultDurationMinutes),
		DefaultStyle:            row.DefaultStyle,
		DefaultPressure:         row.DefaultPressure,
		ExtendedTime:            row.ExtendedTime,
		Captions:                row.Captions,
		ReducedMotion:           row.ReducedMotion,
		AccessibilityNotes:      row.AccessibilityNotes,
		NotifyProductUpdates:    row.NotifyProductUpdates,
		NotifyPracticeReminders: row.NotifyPracticeReminders,
		NotifyResults:           row.NotifyResults,
		QuietHours:              quietHoursOf(int(row.QuietHoursStartMinute), int(row.QuietHoursEndMinute), row.TimeZone),
		UpdatedAt:               row.UpdatedAt,
	}, nil
}

// quietHoursOf reads the stored window, treating the sentinel as absent.
//
// The database has null for "no quiet hours" and the query maps it to
// minus one, because a nullable integer through sqlc is a pointer at every
// call site for a value that is never a real minute.
func quietHoursOf(start, end int, zone string) QuietHours {
	if start < 0 || end < 0 {
		return QuietHours{Zone: zone}
	}
	return QuietHours{StartMinute: start, EndMinute: end, Zone: zone, Set: true}
}

// quietMinute writes the sentinel back for a candidate with no window.
func quietMinute(hours QuietHours, minute int) int32 {
	if !hours.Set {
		return -1
	}
	return int32(minute)
}

// NotificationPreferences answers what one candidate said about being
// contacted, without reading the rest of their profile.
//
// Read as the candidate, like everything else here. The worker acts on
// their behalf and sets their scope; nothing here can read a preference
// belonging to somebody else.
func (s *Store) NotificationPreferences(ctx context.Context, userID string) (Profile, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Profile{}, fmt.Errorf("candidate: beginning preferences read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return Profile{}, err
	}
	row, err := db.New(tx).NotificationPreferences(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		// No saved profile is the default, not a refusal: a candidate who
		// never opened the settings screen still gets their results.
		return Profile{NotifyPracticeReminders: true, NotifyResults: true}, nil
	}
	if err != nil {
		return Profile{}, fmt.Errorf("candidate: reading preferences: %w", err)
	}
	return Profile{
		NotifyResults:           row.NotifyResults,
		NotifyPracticeReminders: row.NotifyPracticeReminders,
		QuietHours: quietHoursOf(
			int(row.QuietHoursStartMinute), int(row.QuietHoursEndMinute), row.TimeZone),
	}, nil
}

// Upsert writes the whole profile as the owner.
func (s *Store) Upsert(ctx context.Context, userID string, profile Profile) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("candidate: beginning save: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return err
	}

	if err := db.New(tx).UpsertProfile(ctx, db.UpsertProfileParams{
		UserID:                  userID,
		Disciplines:             profile.Disciplines,
		TargetRoles:             profile.TargetRoles,
		Seniority:               profile.Seniority,
		CareerContext:           profile.CareerContext,
		DefaultDurationMinutes:  int32(profile.DefaultDurationMinutes),
		DefaultStyle:            profile.DefaultStyle,
		DefaultPressure:         profile.DefaultPressure,
		ExtendedTime:            profile.ExtendedTime,
		Captions:                profile.Captions,
		ReducedMotion:           profile.ReducedMotion,
		AccessibilityNotes:      profile.AccessibilityNotes,
		NotifyProductUpdates:    profile.NotifyProductUpdates,
		NotifyPracticeReminders: profile.NotifyPracticeReminders,
		NotifyResults:           profile.NotifyResults,
		QuietHoursStartMinute:   quietMinute(profile.QuietHours, profile.QuietHours.StartMinute),
		QuietHoursEndMinute:     quietMinute(profile.QuietHours, profile.QuietHours.EndMinute),
		TimeZone:                strings.TrimSpace(profile.QuietHours.Zone),
	}); err != nil {
		return fmt.Errorf("candidate: saving profile: %w", err)
	}
	return tx.Commit(ctx)
}
