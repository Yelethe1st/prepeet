// Package emailaddr holds the one rule for turning a typed address into the
// thing the system compares.
//
// It lives in platform because two layers need it and neither may import the
// other. Identity canonicalises before it stores or looks up an account; the
// API canonicalises before it counts an attempt. When those two disagreed, the
// rate limiter counted "Alice@Example.com " and "alice@example.com" as
// different subjects while identity resolved them to the same account, so the
// per-address limit was one capitalisation away from being absent.
//
// Duplicating four characters of string handling in both would have been
// cheaper to write and is exactly how they drifted the first time.
package emailaddr

import "strings"

// Canonical prepares an address for storage, lookup and counting.
//
// Case folding and trimming only. Treating dots or plus addressing as
// equivalent is a provider-specific rule, and applying it here would merge two
// addresses the provider considers different, which silently hands one
// person's account to another.
func Canonical(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}
