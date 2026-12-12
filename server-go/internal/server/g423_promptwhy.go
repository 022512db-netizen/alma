package server

// G423: a send the idle driver gave back for a turn_prompt section woke
// Node as "given back: prompt skills", with nothing about why. The wake
// now names the fixed phrase the section failed on; anything after it
// (an error's text, a skill or model name) is left out.

import (
	"slices"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/turnrefs"
)

// promptWhyHeads are the fixed phrases a prompt section's why starts with
// (before ":" or " (", or the whole why): turnSkillsBody, SkillsBody,
// PromptBodies, turnPromptFacts and driveBorrowed.
var promptWhyHeads = []string{
	"no workspace read", "messages", "no settings, skills or workspaces service", "not a database provider's model",
	"thread skillIds", "cron check", "settings", "skills boundary", "a non-ASCII skill in the project boundary",
	"skills", "auto skills with no typed text", "a non-ASCII skill name under a project allow-list",
	"skills analysis ran in Node", "off", "workspace", "the shell fact on Windows", "no settings service",
	"agents settings", "ephemeral context", "Use Herdr off",
}

// promptWhyHead is why's fixed head ("" when it is not one).
func promptWhyHead(why string) string {
	if turnrefs.IsWhy(why) { // G471: the refs section's give-back
		return why
	}
	if why == "skills analysis: no answer" || why == "skills analysis: Node ran its own (Go's fallback)" {
		return strings.TrimSuffix(why, " (Go's fallback)")
	}
	if strings.Contains(why, "'s offer gate") {
		return "offer gate" // the gated skill's name comes first
	}
	head := why
	for _, sep := range []string{":", " ("} {
		if i := strings.Index(head, sep); i >= 0 {
			head = head[:i]
		}
	}
	if slices.Contains(promptWhyHeads, head) {
		return head
	}
	return ""
}

// promptFallbackWhy (G471) is the fixed phrase a section's fallback gave,
// "" when it gave none: only the refs section names its give-backs.
func promptFallbackWhy(section string, ans *jsonx.Object) string {
	if section != "refs" || ans == nil {
		return ""
	}
	r, _ := ans.Val("fallback").(string)
	return turnrefs.FallbackWhy(r)
}
