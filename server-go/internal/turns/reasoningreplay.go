package turns

import (
	"regexp"

	"github.com/yetone/alma/server-go/ai/openaicompat"
	"github.com/yetone/alma/server-go/ai/provider"
)

// reasoning-replay.ts: the OpenAI-compatible chat model replays every earlier
// assistant reasoning part as plain `reasoning_content`. A Claude model behind
// a Chat Completions gateway can only take thinking as a signed block, and a
// history carrying its raw chain of thought as text is what OpenCode's
// anti-distillation check blocks (Discord: 琪露诺).

var claudeModelRE = regexp.MustCompile(`(?i)claude`)

// replaysReasoningAsText is a Claude model on the OpenAI-compatible chat model.
func replaysReasoningAsText(m provider.LanguageModel) bool {
	cm, ok := m.(*openaicompat.ChatModel)
	return ok && claudeModelRE.MatchString(cm.ModelID())
}

// stripAssistantReasoning drops assistant reasoning parts; an assistant
// message left empty is dropped rather than sent without content.
func stripAssistantReasoning(prompt provider.Prompt) provider.Prompt {
	changed := false
	out := make(provider.Prompt, 0, len(prompt))
	for _, msg := range prompt {
		if msg.Role != provider.RoleAssistant {
			out = append(out, msg)
			continue
		}
		var content []provider.Part
		for _, p := range msg.Content {
			if p.Type != provider.PartReasoning {
				content = append(content, p)
			}
		}
		if len(content) == len(msg.Content) {
			out = append(out, msg)
			continue
		}
		changed = true
		if len(content) > 0 {
			msg.Content = content
			out = append(out, msg)
		}
	}
	if !changed {
		return prompt
	}
	return out
}
