package api

import "context"

// Who is calling: the one place a handler turns the request's session into a
// principal (T-07).
//
// Every handler used to write this out itself, sixty-four times: read the
// session token, refuse an absent one as unauthenticated, resolve it, and map a
// failure through `failed`. The copies agreed, which is the only reason it
// worked; a change to how an absent session is answered would have been
// sixty-four edits, and any one missed would answer differently from the rest.
//
// Three questions, because handlers ask three: is this a signed-in person, may
// they do what this route requires, and may they do it within this campaign.
// Each answers the principal, or the response to send instead.

// signedIn resolves the session to its principal without asking about any
// capability: the route's own checks, or the absence of a parameter naming
// anybody else, decide the rest.
//
// On an operation behind requireCaller the session was resolved before the
// handler ran, so that principal is answered without a second lookup.
func (a *authentication) signedIn(ctx context.Context) (Principal, *failure) {
	if principal, resolved := principalFrom(ctx); resolved {
		return principal, nil
	}
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		refusal := a.rejectedSession(ctx)
		return Principal{}, &refusal
	}
	principal, err := a.identity.Lookup(ctx, presented)
	if err != nil {
		refusal := a.failed(ctx, err)
		return Principal{}, &refusal
	}
	return principal, nil
}

// authorize resolves the session and checks the capability, in the caller's
// active workspace.
func (a *authentication) authorize(ctx context.Context, capability string) (Principal, *failure) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		refusal := a.rejectedSession(ctx)
		return Principal{}, &refusal
	}
	principal, err := a.identity.Authorize(ctx, presented, capability)
	if err != nil {
		refusal := a.failed(ctx, err)
		return Principal{}, &refusal
	}
	return principal, nil
}

// authorizeIn resolves the session and checks the capability within one
// campaign, which is how a reviewer scoped to a campaign is told apart from
// one who is not.
func (a *authentication) authorizeIn(ctx context.Context, capability, campaignID string) (Principal, *failure) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		refusal := a.rejectedSession(ctx)
		return Principal{}, &refusal
	}
	principal, err := a.identity.AuthorizeIn(ctx, presented, capability, campaignID)
	if err != nil {
		refusal := a.failed(ctx, err)
		return Principal{}, &refusal
	}
	return principal, nil
}
