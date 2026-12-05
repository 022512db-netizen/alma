// Package tzcanon is validMessageTimeZone's Intl canonicalization
// (shared/lib/conversationTime.ts): the zone names Intl.DateTimeFormat
// resolves to themselves, from Node's ICU (tzcanon_gen.go).
package tzcanon

// Canonical reports whether Intl resolves the zone name to itself: a
// sentAtTimeZone Node keeps as it is. Any other name Intl renames or
// rejects, which Go does not reproduce.
func Canonical(name string) bool { return canonicalZones[name] }
