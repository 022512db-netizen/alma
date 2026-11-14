package app

import (
	"sort"
	"strings"
)

// The palette's commands are found as the composer's models and skills
// are (ux26_rank.go): "newchat" finds New Chat, "tglterm" the letters in
// order, and the row whose label matches best leads its group, where
// before only an unbroken piece of the label or a keyword matched, in the
// registry's order (T3Code's searchRanking.ts).

// palHit scores a command row for search: its label's tier
// (ux26Score), a keyword-only match after every label match; -1 for no
// match.
func palHit(value, label string, kw []string, search string) int {
	q := strings.ToLower(strings.TrimSpace(search))
	if q == "" {
		return 0
	}
	l := strings.ToLower(label)
	if palMatch(value, kw, search) {
		if s := ux26Score(l, q); s >= 0 && s < 4000 {
			return s
		}
		return 5000
	}
	if sq := ux26Squash(q); sq != "" && strings.Contains(ux26Squash(l), sq) {
		return 3500
	}
	if len([]rune(q)) >= 3 {
		if s := ux26Score(l, q); s >= 4000 {
			return s
		}
	}
	return -1
}

// palRanked is rows ordered by their scores, ties kept in place.
func palRanked(rows []palRow, score []int) []palRow {
	sort.Stable(palByScore{rows, score})
	return rows
}

type palByScore struct {
	rows  []palRow
	score []int
}

func (b palByScore) Len() int           { return len(b.rows) }
func (b palByScore) Less(i, j int) bool { return b.score[i] < b.score[j] }
func (b palByScore) Swap(i, j int) {
	b.rows[i], b.rows[j] = b.rows[j], b.rows[i]
	b.score[i], b.score[j] = b.score[j], b.score[i]
}
