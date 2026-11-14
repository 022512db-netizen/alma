package herdrtranscript

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// parseCodex reads a Codex rollout file: Responses API items, one per line
// (`response_item`), tool calls and their outputs as items of their own.
func (t *Transcript) parseCodex(buf []byte, tools map[string]*Item) []*Item {
	p := t.newParser(tools)
	lines(buf, func(line []byte) {
		if !bytes.Contains(line, []byte(`"response_item"`)) && !bytes.Contains(line, []byte(`"turn_aborted"`)) && !bytes.Contains(line, []byte(`"compacted"`)) {
			return
		}
		e, ok := parseJSON(line)
		if !ok {
			return
		}
		pl := get(e, "payload")
		if !truthy(pl) || !isObj(pl) {
			return
		}
		time := func() string { return timeOf(e) }
		// Not every item carries an ID; the line itself is stable.
		id := func() string {
			if s := orStr(get(pl, "id")); s != "" {
				return s
			}
			sum := sha1.Sum(line)
			return "codex-" + hex.EncodeToString(sum[:])[:16]
		}
		etype := get(e, "type")
		if etype == "compacted" {
			p.push(&Item{ID: id(), Kind: "notice", Time: time(), Text: "Context compacted"})
			return
		}
		if etype == "event_msg" {
			if get(pl, "type") == "turn_aborted" {
				p.push(&Item{ID: id(), Kind: "notice", Time: time(), Text: "Interrupted"})
			}
			return
		}
		if etype != "response_item" {
			return
		}
		ptype, _ := get(pl, "type").(string)
		switch ptype {
		case "message":
			role := get(pl, "role")
			if role != "user" && role != "assistant" {
				return // the TypeScript joins their text only to drop it
			}
			blocks, _ := get(pl, "content").([]any)
			text := codexText(blocks)
			switch role {
			case "user":
				if strings.HasPrefix(trimStart(text), "# AGENTS.md instructions") || isCodexContext(text) {
					return
				}
				images := t.codexImages(blocks)
				if item := userItem(id(), time(), text, images); item != nil {
					p.push(item)
				}
			case "assistant":
				if trim(text) != "" && !isGuardianAssessment(text) {
					p.push(&Item{ID: id(), Kind: "assistant", Time: time(), Text: trim(text)})
				}
			}
		case "reasoning":
			summary := get(pl, "summary")
			var parts []string
			if summary != nil {
				list, ok := summary.([]any)
				if !ok {
					unsure() // `.map` of a non-array throws
				}
				for _, b := range list {
					parts = append(parts, nz(get(b, "text"), ""))
				}
			}
			if text := trim(join(parts, "\n\n")); text != "" {
				p.push(&Item{ID: id(), Kind: "thinking", Time: time(), Text: truncate(text, 8000)})
			}
		case "function_call", "custom_tool_call", "local_shell_call":
			name, input := CodexTool(pl)
			itemID := id()
			callID := nz(get(pl, "call_id"), itemID)
			item := &Item{ID: itemID, Kind: "tool", Time: time(), Tool: newTool(
				"id", callID, "name", name, "summary", summaryOrUndef(name, input),
				"input", trimInput(input), "done", ptype == "local_shell_call" && is(pl, "status", "completed"))}
			p.local[callID] = item
			p.push(item)
		case "function_call_output", "custom_tool_call_output":
			item := p.call(nz(get(pl, "call_id"), ""))
			if item == nil || item.Tool == nil {
				return
			}
			text, images, failed := t.codexOutput(get(pl, "output"))
			var isError any = undef
			if failed {
				isError = true
			}
			setResult(item.Tool, stripANSI(text), images, isError)
		}
	})
	return p.done()
}

// codexText is the input_text and output_text blocks, joined by "\n".
func codexText(blocks []any) string {
	var parts []string
	for _, b := range blocks {
		if is(b, "type", "input_text") || is(b, "type", "output_text") {
			parts = append(parts, nz(get(b, "text"), ""))
		}
	}
	return join(parts, "\n")
}

func (t *Transcript) codexImages(blocks []any) []Image {
	var out []Image
	for _, b := range blocks {
		if is(b, "type", "input_image") {
			if img := t.storeDataURL(get(b, "image_url")); img != nil {
				out = append(out, *img)
			}
		}
	}
	return out
}

// codexOutput is a tool's output: plain text, `{output, metadata}` JSON, or
// content blocks.
func (t *Transcript) codexOutput(raw any) (string, []Image, bool) {
	if blocks, ok := raw.([]any); ok {
		return codexText(blocks), t.codexImages(blocks), false
	}
	s, ok := raw.(string)
	if !ok {
		return "", nil, false
	}
	if strings.HasPrefix(s, "{") {
		if o, ok := parseJSONString(s); ok {
			if out, ok := get(o, "output").(string); ok {
				code := orDefault(getU(get(o, "metadata"), "exit_code"), 0.0)
				return out, nil, code != 0.0
			}
		}
	}
	return s, nil, exitCodeFailed(s)
}

func (t *Transcript) storeDataURL(url any) *Image {
	if !truthy(url) {
		return nil
	}
	s, ok := url.(string)
	if !ok {
		unsure()
	}
	m := reDataURL.FindStringSubmatch(s)
	if m == nil || t.Images == nil {
		return nil
	}
	return t.Images.image(m[2], m[1])
}

// isCodexContext: `<environment_context>…</environment_context>` and its
// kin, what Codex tells the model, not what the user typed.
func isCodexContext(text string) bool {
	if m := reCodexContext.FindStringSubmatch(text); m != nil && strings.Contains(text, "</"+m[1]+">") {
		return true
	}
	return strings.HasPrefix(trimStart(text), "The following is the Codex agent history") || strings.Contains(text, ">>> RETAINED USER INSTRUCTIONS START")
}

// isGuardianAssessment: the verdict Codex's approval reviewer answers with,
// maybe in a json fence; Codex talking to itself, never a reply.
func isGuardianAssessment(text string) bool {
	t := trim(text)
	if m := reGuardianFence.FindStringSubmatch(t); m != nil {
		t = trim(m[1])
	}
	if !strings.HasPrefix(t, "{") || !strings.HasSuffix(t, "}") || !strings.Contains(t, `"risk_level"`) {
		return false
	}
	v, ok := parseJSONString(t)
	if !ok {
		return false
	}
	o, isO := jsonx.AsObject(v)
	if !isO {
		return false
	}
	return o.Has("risk_level") && (o.Has("outcome") || o.Has("user_authorization") || o.Has("rationale"))
}
