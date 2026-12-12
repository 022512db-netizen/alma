package server

// G417: a send the idle driver gave back for its turn_tools sections woke
// Node as "given back: tools" (8 users in three days), with nothing about
// which section or why. toolsKind names the section and the fixed phrase
// of the code it failed on; anything else after it is left out.

import (
	"slices"
	"strings"
)

// toolsWhyHeads are the fixed phrases a tools why starts with (before ":"
// or " (", or the whole why).
var toolsWhyHeads = []string{
	// toolsFrameBodies and turnToolsFrameInputs.
	"no turn_prompt inputs", "no messages read", "no settings service", "not a database provider's model",
	"thread skillIds", "cron check", "settings",
	// The sections' own whys (turnprep).
	"skills", "auto tools with no typed text", "tools analysis", "tools analysis ran in Node",
	"the host's time zone is unknown", "workspace",
}

// pluginToolsWhys are turnbody.go's PluginToolsWhy phrases.
var pluginToolsWhys = []string{"no database", "no plugins directory", "a plugin may have tools"}

// toolsWhyHead is why's fixed head ("" when it is not one).
func toolsWhyHead(why string) string {
	if rest, ok := strings.CutPrefix(why, "plugin tools: "); ok {
		for _, p := range pluginToolsWhys {
			if strings.HasPrefix(rest, p) {
				return "plugin tools: " + p
			}
		}
		return "plugin tools"
	}
	if why == "tools analysis: no answer" || why == "tools analysis: Node ran its own (Go's fallback)" {
		return strings.TrimSuffix(why, " (Go's fallback)")
	}
	head := why
	for _, sep := range []string{":", " ("} {
		if i := strings.Index(head, sep); i >= 0 {
			head = head[:i]
		}
	}
	if slices.Contains(toolsWhyHeads, head) {
		return head
	}
	return ""
}

// toolsKind is the "tools" kind of an idle why that starts with "tools":
// "tools: <why>", "tools <key>: <why>", "tools <key> absent" or "tools
// <key> not answered in Go" (idledrive.go), the key a section of
// toolsBodyKeys.
func toolsKind(why string) string {
	if rest, ok := strings.CutPrefix(why, "tools: "); ok {
		if h := toolsWhyHead(rest); h != "" {
			return "tools: " + h
		}
		return "tools"
	}
	rest, ok := strings.CutPrefix(why, "tools ")
	if !ok {
		return "tools"
	}
	k, tail, _ := strings.Cut(rest, " ")
	k, colon := strings.CutSuffix(k, ":")
	if !slices.Contains(toolsBodyKeys, k) {
		return "tools"
	}
	switch {
	case colon:
		if h := toolsWhyHead(tail); h != "" {
			return "tools " + k + ": " + h
		}
	case tail == "absent" || tail == "not answered in Go":
		return "tools " + k + " " + tail
	}
	return "tools " + k
}
