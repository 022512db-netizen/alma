package app

import "strings"

// ux26SkillScore ranks a skill in the slash menu: its name before its
// description, as prompts already rank, and the name read without its
// separators ("pdftools" finds pdf-tools) or, last among names, by its
// letters in order. -1: no match.
func ux26SkillScore(name, desc, search, lower string) int {
	if search == "" {
		return 0
	}
	bare := strings.TrimPrefix(lower, "skills:")
	if bare == "" {
		return 0
	}
	n := strings.ToLower(name)
	switch {
	case strings.HasPrefix(n, bare):
		return 0
	case strings.Contains(n, bare) || strings.Contains(ux26Squash(n), ux26Squash(bare)):
		return 1
	case strings.Contains(strings.ToLower(desc), lower):
		return 2
	case len(bare) >= 2 && ux26Score(n, bare) >= 0:
		return 3
	}
	return -1
}
