package app

// p2: the composer drives the Mentions tab, as origin does. Chat.tsx
// mirrors the draft's tokens into it (reconcileMentionTabs over
// tokensInDraft(input, referenceTokens)), ChatComposer arms the page while
// the @ picker is open, and a send keeps only the pins (tabsAfterSend).
// The hooks existed (artifacts_mentions.go) but nothing called them.

// p2MentionsSig is what the mirror last saw, so it reconciles only on a
// change of draft text or token table.
type p2MentionsSig struct {
	key, text string
	ntoks     int
}

var p2MentionsLast = map[*App]p2MentionsSig{}

// p2MentionsWatch runs with cmpRefWatch for the composer of key.
func (a *App) p2MentionsWatch(key string, s *cmpRefState) {
	if s.want && !a.artS().ment.armed {
		a.artMentionArm(true)
	}
	toks := s.toks[key]
	sig := p2MentionsSig{key, s.text, len(toks)}
	if p2MentionsLast[a] == sig {
		return
	}
	first := p2MentionsLast[a] == (p2MentionsSig{})
	p2MentionsLast[a] = sig
	var in []artMentionToken
	seen := map[string]bool{}
	for _, g := range cmpRefSegments(s.text, toks, nil) {
		if g.tok.uri == "" || seen[g.tok.uri] {
			continue
		}
		seen[g.tok.uri] = true
		in = append(in, artMentionToken{URI: g.tok.uri, Label: g.tok.label, Kind: g.tok.kind})
	}
	if first && len(in) == 0 {
		return // nothing to mirror yet: don't load the strip on startup
	}
	a.artMentionsSetDraft(in)
}
