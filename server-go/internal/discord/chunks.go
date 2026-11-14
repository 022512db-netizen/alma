package discord

import (
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A port of electron/channels/discord-chunks.ts splitDiscordMessage, over
// UTF-16 code units as the TS indexes them.

const (
	discordMessageLimit = 2000
	closeReserve        = 12
	maxReopenLine       = 100
)

// splitDiscordMessage splits text into Discord-sized messages: a cut
// prefers a newline, then a space, in the back half of the window, never
// splits a surrogate pair, and closes a code fence it cuts inside (reopening
// it, with its language, at the top of the next part).
func splitDiscordMessage(text string) []string {
	return splitUnits(utf16.Encode([]rune(text)), discordMessageLimit)
}

func splitUnits(text []uint16, limit int) []string {
	if len(text) <= limit {
		return []string{decode16(text)}
	}
	var chunks []string
	rest := text
	var reopen []uint16
	for len(rest) > 0 {
		var prefix []uint16
		if len(reopen) > 0 {
			prefix = append(append([]uint16{}, reopen...), '\n')
		}
		body := append(append([]uint16{}, prefix...), rest...)
		if len(body) <= limit {
			chunks = append(chunks, decode16(body))
			break
		}
		window := limit - closeReserve
		floor := len(prefix) + (window-len(prefix))/2
		cut := lastIndex16(body, '\n', window)
		skip := 1
		if cut <= floor {
			cut = lastIndex16(body, ' ', window)
			if cut <= floor {
				cut = window
				skip = 0
				if last := body[cut-1]; last >= 0xd800 && last <= 0xdbff {
					cut--
				}
			}
		}
		piece := append([]uint16{}, body[:cut]...)
		if cut+skip < len(body) {
			rest = body[cut+skip:]
		} else {
			rest = nil
		}
		if marker, line, ok := openFenceAtEnd(piece); ok {
			piece = append(append(piece, '\n'), marker...)
			if len(line) <= maxReopenLine {
				reopen = line
			} else {
				reopen = marker
			}
		} else {
			reopen = nil
		}
		chunks = append(chunks, decode16(piece))
	}
	return chunks
}

// lastIndex16 is String.prototype.lastIndexOf(c, from).
func lastIndex16(s []uint16, c uint16, from int) int {
	if from > len(s)-1 {
		from = len(s) - 1
	}
	for i := from; i >= 0; i-- {
		if s[i] == c {
			return i
		}
	}
	return -1
}

func decode16(s []uint16) string { return string(utf16.Decode(s)) }

// openFenceAtEnd is the fence still open at the end of text, if any.
func openFenceAtEnd(text []uint16) (marker, line []uint16, open bool) {
	start := 0
	for i := 0; i <= len(text); i++ {
		if i < len(text) && text[i] != '\n' {
			continue
		}
		l := text[start:i]
		start = i + 1
		m, tail, ok := fenceLine(l)
		if !ok {
			continue
		}
		if !open {
			marker, line, open = m, utf16.Encode([]rune(jsonx.TrimJS(decode16(l)))), true
		} else if m[0] == marker[0] && len(m) >= len(marker) && jsonx.TrimJS(decode16(tail)) == "" {
			marker, line, open = nil, nil, false
		}
	}
	return marker, line, open
}

// fenceLine matches /^\s*(`{3,}|~{3,})(.*)$/ on one line (no "\n" in it):
// "." stops at "\r", U+2028 and U+2029, so a line holding one never matches.
func fenceLine(l []uint16) (marker, tail []uint16, ok bool) {
	i := 0
	for i < len(l) && isJSSpace16(l[i]) {
		i++
	}
	if i >= len(l) || (l[i] != '`' && l[i] != '~') {
		return nil, nil, false
	}
	c := l[i]
	j := i
	for j < len(l) && l[j] == c {
		j++
	}
	if j-i < 3 {
		return nil, nil, false
	}
	for _, u := range l[j:] {
		if u == '\r' || u == 0x2028 || u == 0x2029 {
			return nil, nil, false
		}
	}
	return l[i:j], l[j:], true
}

func isJSSpace16(u uint16) bool {
	if u >= 0xd800 && u <= 0xdfff {
		return false
	}
	return jsonx.IsJSSpace(rune(u))
}
