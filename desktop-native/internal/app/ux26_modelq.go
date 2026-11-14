package app

import (
	"sort"
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The model picker's search reads the way people type a model's name:
// "gpt5" finds GPT-5 and "sonnet45" Claude Sonnet 4.5 (the separators
// don't count), and "opus 4" wants both words. While searching, the best
// match leads — its provider first — so Enter takes it, where the
// selected provider was lifted above it before.

// ux26Squash is s lower-cased without the separators names differ by.
func ux26Squash(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '_', '.', '/', ':':
			return -1
		}
		return r
	}, strings.ToLower(s))
}

// ux26ModelScore is how well q matches m: every term of q in its name,
// provider or id; the name's own tier (ux26Score) ranks. -1: no match.
func ux26ModelScore(m *api.CmpModel, q string) int {
	terms := strings.Fields(q)
	if len(terms) == 0 {
		return 0
	}
	name := ux26Squash(cmpModelLabel(m))
	hay := name + " " + ux26Squash(m.ProviderName) + " " + ux26Squash(m.ID)
	for _, t := range terms {
		if !strings.Contains(hay, ux26Squash(t)) {
			return -1
		}
	}
	if s := ux26Score(name, ux26Squash(q)); s >= 0 && s < 4000 {
		return s
	}
	return 4000
}

// ux26RankModels orders list best match first (stable within a tier).
func ux26RankModels(list []*api.CmpModel, q string) []*api.CmpModel {
	type hit struct {
		m *api.CmpModel
		s int
	}
	hits := make([]hit, 0, len(list))
	for _, m := range list {
		if s := ux26ModelScore(m, q); s >= 0 {
			hits = append(hits, hit{m, s})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].s < hits[j].s })
	out := make([]*api.CmpModel, len(hits))
	for i, h := range hits {
		out[i] = h.m
	}
	return out
}
