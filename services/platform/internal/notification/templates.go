package notification

import (
	"fmt"
	"strings"
	"text/template"
)

// The templates, versioned.
//
// Plain text deliberately. Every mail client renders it, screen readers read
// it in order, and there is no tracking pixel to explain to a privacy review.
// The version bumps when the wording changes meaning, not for a typo fix,
// because its job is to answer "what did we tell this person" after the fact.
//
// A template accepts exactly its declared variable struct and nothing else:
// rendering resolves fields against that struct with missing keys as errors,
// so transcript or evaluation content cannot reach a body without someone
// first adding a field for it to a struct in this file, which is the review
// point INT-01's content rule hangs on.

// Input is a variable struct for exactly one template.
//
// Implementations are the closed set below. The interface is what lets the
// queue accept "an email" without a stringly-typed template name that could
// name a template the variables do not fit.
type Input interface {
	// template names which template these variables belong to.
	template() string
}

// VerifyEmail confirms a new address.
type VerifyEmail struct {
	// Link is the single-use verification URL.
	Link string
	// ExpiresMinutes is how long the link works, stated to the recipient so
	// the expired screen is never a surprise.
	ExpiresMinutes int
}

func (VerifyEmail) template() string { return "verify-email" }

// PasswordReset carries a password recovery link.
type PasswordReset struct {
	// Link is the single-use recovery URL.
	Link string
	// ExpiresMinutes is how long the link works.
	ExpiresMinutes int
}

func (PasswordReset) template() string { return "password-reset" }

// MagicLink signs the recipient in without a password.
type MagicLink struct {
	// Link is the single-use sign-in URL.
	Link string
	// ExpiresMinutes is how long the link works.
	ExpiresMinutes int
}

func (MagicLink) template() string { return "magic-link" }

// ScreeningInvitation invites a candidate to a campaign's interview.
//
// Employer and role are named because a candidate may hold invitations from
// several employers at once, and an email that could be any of them is one
// they cannot safely act on. No transcript or evaluation content appears here,
// nor could: an invitation precedes the interview it invites.
type ScreeningInvitation struct {
	// Employer is the workspace's display name, what the candidate recognises.
	Employer string
	// Role is the human role title the campaign interviews for.
	Role string
	// Link is the single-use acceptance URL.
	Link string
	// ExpiresHours is how long the invitation stands, in hours rather than
	// minutes because an invitation is answered over days, not in one sitting.
	ExpiresHours int
}

func (ScreeningInvitation) template() string { return "screening-invitation" }

// PracticeResultsReady tells a candidate their own results are waiting.
//
// The one message this product sends about somebody's own performance,
// and it deliberately says nothing about it: no band, no competency, no
// "you did well". An email is read on a phone in a queue and forwarded
// without thinking, and a result belongs behind the sign-in that
// protects it. The template's variables make that structural rather than
// remembered, because there is no field here a score could be put in.
type PracticeResultsReady struct {
	// Role is what the session was for, so somebody with several sessions
	// knows which one this is about. Not an outcome: a role title is what
	// they chose, not what we concluded.
	Role string
	// Link is the results page, behind the ordinary sign-in.
	Link string
}

func (PracticeResultsReady) template() string { return "practice-results-ready" }

// OTP carries a one-time code.
type OTP struct {
	// Code is the short-lived numeric code. A code rather than a link, for the
	// person typing it on a device other than the one that asked.
	Code string
	// ExpiresMinutes is how long the code works.
	ExpiresMinutes int
}

func (OTP) template() string { return "otp" }

// PrivacyRequestsDigest tells the privacy team their queue needs them
// (DEC-35, DEC-38): requests past their due date, due within a week, or
// never started.
//
// Counts and the command to run, and nothing else. The team reads who asked
// for what through opsctl, as named operators, audited; an email that named
// a person or a request would put that in an inbox anybody might share, so
// there is no field here a name or an identifier could be put in.
type PrivacyRequestsDigest struct {
	// Overdue counts open requests past their due date.
	Overdue int
	// DueSoon counts open requests due within the next seven days.
	DueSoon int
	// Waiting counts open requests nobody has started.
	Waiting int
}

func (PrivacyRequestsDigest) template() string { return "privacy-requests-digest" }

// Rendered is a template applied to its variables, ready to enqueue.
type Rendered struct {
	Template string
	Version  string
	Subject  string
	Body     string
}

// definition is one template at one version.
type definition struct {
	version string
	subject string
	body    string
}

// registry is every template this system can send.
//
// The unsolicited-mail line appears in every body, because each of these can
// arrive unrequested (anyone can type any address into a form), and the person
// who did not ask deserves to be told that ignoring it is safe.
var registry = map[string]definition{
	"privacy-requests-digest": {
		version: "1",
		subject: "Privacy requests need attention",
		body: `The privacy queue needs attention today.

Overdue:              {{.Overdue}}
Due within 7 days:    {{.DueSoon}}
Not yet started:      {{.Waiting}}

Each is somebody's request for a copy of their data, a correction or
deletion, with a deadline they were given when they asked. Read the queue,
earliest deadline first, with:

  opsctl privacy queue

This email names nobody, on purpose: who asked for what is read through
opsctl, as a named operator, and every read is audited.

You receive this because this address is set as the privacy team's. If it
should not be, ask whoever runs the deployment to change
PREPEET_PRIVACY_TEAM_EMAIL.`,
	},
	"verify-email": {
		version: "1",
		subject: "Verify your email address",
		body: `Confirm your email address to finish setting up your Prepeet account:

{{.Link}}

The link works once and expires in {{.ExpiresMinutes}} minutes.

If you did not create a Prepeet account, ignore this email and nothing will happen.`,
	},
	"password-reset": {
		version: "1",
		subject: "Reset your password",
		body: `Use this link to choose a new password for your Prepeet account:

{{.Link}}

The link works once and expires in {{.ExpiresMinutes}} minutes.

If you did not ask to reset your password, ignore this email; your password has not changed.`,
	},
	"magic-link": {
		version: "1",
		subject: "Your sign-in link",
		body: `Use this link to sign in to Prepeet:

{{.Link}}

The link works once and expires in {{.ExpiresMinutes}} minutes.

If you did not ask to sign in, ignore this email and nothing will happen.`,
	},
	"otp": {
		version: "1",
		subject: "Your verification code",
		body: `Your Prepeet verification code is:

{{.Code}}

The code works once and expires in {{.ExpiresMinutes}} minutes.

If you did not ask for a code, ignore this email and nothing will happen.`,
	},
	"screening-invitation": {
		version: "1",
		subject: "You have been invited to an interview",
		body: `{{.Employer}} has invited you to a short voice interview for {{.Role}}.

{{.Link}}

The invitation is yours alone and expires in {{.ExpiresHours}} hours. Before you
begin, you will see exactly what is recorded, who can see it, and how the result
is used, and you decide whether to go ahead.

If you were not expecting this, you can ignore it; nothing happens until you open
the link and agree.`,
	},
	"practice-results-ready": {
		version: "1",
		subject: "Your practice results are ready",
		body: `Your results for the {{.Role}} practice interview are ready.

{{.Link}}

They are visible only to you, and they include the exact sentences behind
every part of them, so you can see what each conclusion was drawn from.

This email says nothing about how the interview went, on purpose: that
belongs behind your sign-in rather than in a message anybody could read
over your shoulder.

You can turn these off in your profile at any time.`,
	},
}

// Templates returns the registered template names and versions.
//
// For the tests that assert coverage; nothing at runtime enumerates templates.
func Templates() map[string]string {
	names := make(map[string]string, len(registry))
	for name, def := range registry {
		names[name] = def.version
	}
	return names
}

// Render applies a template to its variables.
func Render(input Input) (Rendered, error) {
	return renderNamed(input.template(), input)
}

// renderNamed is Render with the template chosen separately, so a test can
// prove that wrong variables fail rather than rendering "<no value>".
func renderNamed(name string, variables any) (Rendered, error) {
	def, ok := registry[name]
	if !ok {
		return Rendered{}, fmt.Errorf("notification: no template named %q", name)
	}

	subject, err := render(name+":subject", def.subject, variables)
	if err != nil {
		return Rendered{}, err
	}
	body, err := render(name+":body", def.body, variables)
	if err != nil {
		return Rendered{}, err
	}

	return Rendered{Template: name, Version: def.version, Subject: subject, Body: body}, nil
}

// render executes one template with missing variables as errors.
func render(name, text string, variables any) (string, error) {
	parsed, err := template.New(name).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", fmt.Errorf("notification: parsing %s: %w", name, err)
	}

	var out strings.Builder
	if err := parsed.Execute(&out, variables); err != nil {
		return "", fmt.Errorf("notification: rendering %s: %w", name, err)
	}
	return out.String(), nil
}
