package editor

// A completion with Fields is a snippet, as CodeMirror's: accepted at one
// caret, its first field is selected, and Tab and Shift+Tab go to the next
// and the one before until the last, Escape or a caret outside the field
// ends it. A field of several ranges (a name used twice) selects them all,
// to type into together. The fields move with the text, so typing into
// one grows it.

// snippet is the fields of the snippet being filled in, and which one
// the caret is in.
type snippet struct {
	fields [][]Range
	at     int
}

func (sn *snippet) active() bool { return len(sn.fields) > 0 }

func (sn *snippet) clear() { sn.fields, sn.at = nil, 0 }

// moved moves the fields through changes: one grows by what is typed at
// either end of it.
func (sn *snippet) moved(cs []change) {
	for _, f := range sn.fields {
		for i := range f {
			r := &f[i]
			r.Start, r.End = mapOffset(r.Start, cs, biasLeft), mapOffset(r.End, cs, biasRight)
			r.End = max(r.End, r.Start)
		}
	}
}

// startSnippet selects the first of fields, offsets in the text inserted
// at base, and keeps the rest for Tab.
func (ed *editor) startSnippet(base int, fields [][]Range) {
	ed.snippet.clear()
	for _, f := range fields {
		var rs []Range
		for _, r := range f {
			rs = append(rs, Range{Start: base + r.Start, End: base + r.End})
		}
		if len(rs) > 0 {
			ed.snippet.fields = append(ed.snippet.fields, rs)
		}
	}
	if ed.snippet.active() {
		ed.snippetSelect(0)
	}
}

// snippetSelect selects field i; the last ends the snippet, as CodeMirror's.
func (ed *editor) snippetSelect(i int) {
	var sels []sel
	for _, r := range ed.snippet.fields[i] {
		sels = append(sels, ed.newSel(r.Start, r.End))
	}
	ed.setSels(sels, revealFit)
	ed.snippet.at = i
	if i == len(ed.snippet.fields)-1 {
		ed.snippet.clear()
	}
}

// snippetNext goes to the field dir away, and reports whether it did. A
// caret no longer in the field it was in ends the snippet.
func (ed *editor) snippetNext(dir int) bool {
	sn := &ed.snippet
	if !sn.active() {
		return false
	}
	p := ed.primary()
	in := false
	for _, r := range sn.fields[sn.at] {
		if p.start() >= r.Start && p.end() <= r.End {
			in = true
		}
	}
	if !in {
		sn.clear()
		return false
	}
	i := sn.at + dir
	if i < 0 || i >= len(sn.fields) {
		return false // Shift+Tab at the first indents back, as CodeMirror's
	}
	ed.snippetSelect(i)
	return true
}
