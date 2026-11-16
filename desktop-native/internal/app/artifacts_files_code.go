package app

// The Files tab's source view (FilePreview's ShikiHighlighter): a gutter
// of line numbers beside highlighted lines, one-light / one-dark-pro as
// shiki colors them, 13px*0.8125 mono on 19.5 DIP rows, wrapped or not.
// Rows are built only where the viewport shows them.

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	artCodeRow    = 19.5    // LINE_HEIGHT
	artCodeSize   = 10.5625 // text-[0.8125rem] in the dock's 13px root
	artCodeGutter = 39      // min-w-[3rem]
	artCodeTab    = 8       // the browser's tab-size
)

// Roles a token plays, finer than the lexer's kinds where shiki's
// TextMate scopes color them apart.
type artRole uint8

const (
	artRText artRole = iota
	artRPunct
	artRKeyword
	artRFunction
	artRString
	artRComment
	artROperator
	artRProperty // a member, an import specifier, a JSON key
	artRDecl     // a const/let/var name
	artRObject   // a variable before a dot
	artRVariable
	artRType
	artRNumber
	artRConstant
	artRTag
	artRAttribute
	artREscape
	artRMeta
	artRHeading
	artRLink
	artRCode
	artRInserted
	artRDeleted
	artRCount
)

var artCodeLight = [artRCount]string{
	artRText: "#383a42", artRPunct: "#383a42", artRKeyword: "#a626a4", artRFunction: "#4078f2",
	artRString: "#50a14f", artRComment: "#a0a1a7", artROperator: "#0184bc", artRProperty: "#e45649",
	artRDecl: "#986801", artRObject: "#383a42", artRVariable: "#383a42", artRType: "#c18401",
	artRNumber: "#986801", artRConstant: "#0184bc", artRTag: "#e45649", artRAttribute: "#986801",
	artREscape: "#0184bc", artRMeta: "#4078f2", artRHeading: "#e45649", artRLink: "#4078f2",
	artRCode: "#50a14f", artRInserted: "#50a14f", artRDeleted: "#e45649",
}

var artCodeDark = [artRCount]string{
	artRText: "#abb2bf", artRPunct: "#abb2bf", artRKeyword: "#c678dd", artRFunction: "#61afef",
	artRString: "#98c379", artRComment: "#7f848e", artROperator: "#56b6c2", artRProperty: "#e06c75",
	artRDecl: "#e5c07b", artRObject: "#e5c07b", artRVariable: "#e06c75", artRType: "#e5c07b",
	artRNumber: "#d19a66", artRConstant: "#d19a66", artRTag: "#e06c75", artRAttribute: "#d19a66",
	artREscape: "#56b6c2", artRMeta: "#61afef", artRHeading: "#e06c75", artRLink: "#61afef",
	artRCode: "#98c379", artRInserted: "#98c379", artRDeleted: "#e06c75",
}

func artKindRole(k editor.TokenKind) artRole {
	switch k {
	case editor.TokenKeyword:
		return artRKeyword
	case editor.TokenType:
		return artRType
	case editor.TokenFunction:
		return artRFunction
	case editor.TokenVariable:
		return artRVariable
	case editor.TokenProperty:
		return artRProperty
	case editor.TokenConstant:
		return artRConstant
	case editor.TokenNumber:
		return artRNumber
	case editor.TokenString:
		return artRString
	case editor.TokenEscape, editor.TokenRegexp:
		return artREscape
	case editor.TokenComment:
		return artRComment
	case editor.TokenOperator:
		return artROperator
	case editor.TokenPunctuation:
		return artRPunct
	case editor.TokenTag:
		return artRTag
	case editor.TokenAttribute:
		return artRAttribute
	case editor.TokenMeta:
		return artRMeta
	case editor.TokenHeading, editor.TokenStrong:
		return artRHeading
	case editor.TokenLink:
		return artRLink
	case editor.TokenCode:
		return artRCode
	case editor.TokenInserted:
		return artRInserted
	case editor.TokenDeleted:
		return artRDeleted
	}
	return artRText
}

// artTok is a run of a line with its role.
type artTok struct {
	text string
	role artRole
}

// artTokenize splits text into lines of roled runs, tabs expanded. A nil
// language gives plain lines.
func artTokenize(lang *editor.Language, text string) [][]artTok {
	raw := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := make([][]artTok, len(raw))
	js := lang != nil && (lang.Name == "JavaScript" || lang.Name == "TypeScript")
	var state uint64
	var toks []editor.Token
	inImport := false
	for i, line := range raw {
		line = artExpandTabs(line)
		if lang == nil || lang.Tokenizer == nil || len(line) > 4000 {
			if line != "" {
				out[i] = []artTok{{line, artRText}}
			}
			continue
		}
		toks, state = lang.Tokenizer.Tokenize(line, state, toks[:0])
		var runs []artTok
		start := 0
		for _, t := range toks {
			end := min(t.End, len(line))
			if end <= start {
				continue
			}
			runs = append(runs, artTok{line[start:end], artKindRole(t.Kind)})
			start = end
		}
		if start < len(line) {
			runs = append(runs, artTok{line[start:], artRText})
		}
		if js {
			inImport = artJSRoles(runs, inImport)
		} else {
			artGenericRoles(runs)
		}
		out[i] = runs
	}
	return out
}

func artExpandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			n := artCodeTab - col%artCodeTab
			b.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String()
}

// artNextSig is the first non-blank run after i, or -1.
func artNextSig(runs []artTok, i int) int {
	for j := i + 1; j < len(runs); j++ {
		if strings.TrimSpace(runs[j].text) != "" {
			return j
		}
	}
	return -1
}

func artPrevSig(runs []artTok, i int) int {
	for j := i - 1; j >= 0; j-- {
		if strings.TrimSpace(runs[j].text) != "" {
			return j
		}
	}
	return -1
}

// artPunctRuns colors bare punctuation (the lexer may call it operator
// or text) as shiki does.
func artPunctRun(t *artTok) {
	if s := strings.TrimSpace(t.text); s != "" && strings.Trim(s, ".,;:()[]{}") == "" && t.role != artRString && t.role != artRComment {
		t.role = artRPunct
	}
}

// artGenericRoles: a member called is a function.
func artGenericRoles(runs []artTok) {
	for i := range runs {
		t := &runs[i]
		artPunctRun(t)
		if t.role == artRProperty {
			if j := artNextSig(runs, i); j >= 0 && strings.HasPrefix(strings.TrimSpace(runs[j].text), "(") {
				t.role = artRFunction
			}
		}
	}
}

// artJSRoles gives JS/TS identifiers shiki's roles: declared names,
// import specifiers, objects before a dot, members called. It returns
// whether the line ends inside import braces.
func artJSRoles(runs []artTok, inImport bool) bool {
	importLine := false
	for i := range runs {
		t := &runs[i]
		artPunctRun(t)
		word := strings.TrimSpace(t.text)
		if t.role == artRKeyword && word == "import" {
			importLine = true
		}
		if t.role == artRPunct {
			if importLine && strings.Contains(word, "{") {
				inImport = true
			}
			if inImport && strings.Contains(word, "}") {
				inImport = false
			}
		}
		next := artNextSig(runs, i)
		nextText := ""
		if next >= 0 {
			nextText = strings.TrimSpace(runs[next].text)
		}
		switch t.role {
		case artRVariable:
			prev := artPrevSig(runs, i)
			switch {
			case inImport:
				t.role = artRProperty
			case prev >= 0 && runs[prev].role == artRKeyword && (strings.TrimSpace(runs[prev].text) == "const" || strings.TrimSpace(runs[prev].text) == "let" || strings.TrimSpace(runs[prev].text) == "var"):
				t.role = artRDecl
			case strings.HasPrefix(nextText, "("):
				t.role = artRFunction
			case strings.HasPrefix(nextText, "."):
				t.role = artRObject
			}
		case artRProperty:
			if strings.HasPrefix(nextText, "(") {
				t.role = artRFunction
			}
		case artRText:
			if word == "=" || word == "=>" || word == "+" || word == "-" {
				t.role = artROperator
			}
		}
	}
	if !importLine && !inImport {
		return false
	}
	return inImport
}

// artCodeLines is the highlighted view of v's content for this scheme,
// kept until either changes.
func (v *artFileView) codeLines(p *theme.Palette) [][]ui.Span {
	if v.content == nil {
		return nil
	}
	if v.linesOf == v.content && v.linesDark == p.Dark && v.linesGen == x2CodeGen(p.Dark) && v.lines != nil {
		return v.lines
	}
	pal := x2CodePal(p.Dark) // x2_codetheme.go: the base46 scheme's colours
	// fa3_filelang.go: detectLanguage's extensions only
	lines := artTokenize(fa3FileLang(v.path), v.content.Content)
	out := make([][]ui.Span, len(lines))
	maxCols := 0
	for i, runs := range lines {
		cols := 0
		spans := make([]ui.Span, 0, len(runs))
		for _, r := range runs {
			cols += len([]rune(r.text))
			spans = append(spans, ui.Span{Text: r.text, Color: pal[r.role], Italic: r.role == artRComment})
		}
		maxCols = max(maxCols, cols)
		out[i] = spans
	}
	v.lines, v.linesOf, v.linesDark = out, v.content, p.Dark
	v.linesGen = x2CodeGen(p.Dark)
	v.codeW = float32(maxCols) * artMonoAdvance()
	return out
}

var artMonoW float32

// artMonoAdvance is the code font's advance per character.
func artMonoAdvance() float32 {
	if artMonoW == 0 {
		l := ui.ShapeText(strings.Repeat("0", 100), ui.Font{Family: theme.FontMono, Size: artCodeSize, LineHeight: 1.5}, 0)
		w, _ := l.Size()
		artMonoW = w / 100
		if artMonoW <= 0 {
			artMonoW = artCodeSize * 0.6
		}
	}
	return artMonoW
}

// artCodeView is the source view of the open text file.
func (a *App) artCodeView(c *ui.Context, p *theme.Palette, s *artState) {
	st := &s.files
	v := &st.view
	lines := v.codeLines(p)
	bg := fa3CodeBg(p) // fa3_codebg.go
	numFg := p.MutedForeground.Alpha(0.4)
	n := len(lines)
	adv := artMonoAdvance()
	digits := len(strconv.Itoa(n))
	gutter := max(float32(artCodeGutter), 6.5+13+float32(digits)*adv)
	goTo := st.gotoLine > 0 && st.gotoPath == v.path && v.content != nil && !v.loading
	if goTo {
		st.flashLine, st.flashAt = min(st.gotoLine, n), c.Now()
		st.gotoPath, st.gotoLine = "", 0
	}
	if st.wrap {
		if goTo {
			st.wrapRow = 0 // the search's line, not where the file was left
			st.wrapList.ScrollTo(st.flashLine-1, ui.Center)
		}
		a.artCodeWrapped(c, p, s, lines, bg, numFg, gutter)
		return
	}
	sc := ui.ScrollBoth(c.Key("art-code")).Grow(1).FillWidth().MinHeight(0).Background(bg).TrackScroll(&st.codeScroll)
	vp := sc.Bounds()
	viewH := vp.H
	if viewH <= 0 {
		viewH = 900
	}
	if goTo {
		st.codeScroll.Y = max(0, float32(st.flashLine-1)*artCodeRow-viewH/3)
	}
	contentW := gutter + 6.5 + v.codeW + 13
	first := max(0, int(st.codeScroll.Y/artCodeRow)-4)
	last := min(n, int((st.codeScroll.Y+viewH)/artCodeRow)+5)
	sc.Children(func() {
		body := ui.Box(c.Key("art-code-body")).Width(max(contentW, vp.W)).Height(float32(n) * artCodeRow).Selectable() // one selection across lines, for the quote (tk_quote.go)
		a.tkQuoteArea("code", vp, body.ID())
		a.c1ArtCodeBody(body, v) // c1_art_view.go: Copy takes whole lines
		body.Children(func() {
			ux18Flash(c, p, st, float32(st.flashLine-1)*artCodeRow)
			for _, i := range a.c1ArtCodeRows(c, body.ID(), first, last, n) {
				lc := c.Key(i)
				top := float32(i) * artCodeRow
				a.tkQuoteLine(ui.RichText(lc, a.czTxSpans(v.path, i+1, lines[i])...).Font(theme.FontMono).FontSize(artCodeSize).LineHeight(1.5).
					NoWrap().Absolute().Top(top).Left(gutter+6.5), i+1)
				// sticky left-0: the number rides the horizontal scroll.
				ui.Text(lc, strconv.Itoa(i+1)).Font(theme.FontMono).FontSize(artCodeSize).LineHeight(1.5).
					TextColor(numFg).TextAlign(ui.End).Absolute().Top(top).Left(st.codeScroll.X).
					Width(gutter).Height(artCodeRow).Padding(0, 13, 0, 6.5).Background(bg).Unselectable()
			}
			a.c1ArtCodeCaret(c, p, v, gutter+6.5, n)
		})
	})
}

// artCodeWrapped is the word-wrapped view: rows grow with their lines.
func (a *App) artCodeWrapped(c *ui.Context, p *theme.Palette, s *artState, lines [][]ui.Span, bg, numFg ui.Color, gutter float32) {
	st := &s.files
	n := len(lines)
	if st.wrapRow > 0 && n > 0 {
		st.wrapList.ScrollTo(min(st.wrapRow-1, n-1), ui.Start)
		st.wrapRow = 0
	}
	wrap := ui.List(c.Key("art-code-wrap"), &st.wrapList, n, func(i int) {
		lc := c.Key(i)
		ui.Row(lc).FillWidth().AlignItems(ui.Start).Children(func() {
			ui.Text(lc, strconv.Itoa(i+1)).Font(theme.FontMono).FontSize(artCodeSize).LineHeight(artCodeRow/artCodeSize).
				TextColor(numFg).TextAlign(ui.End).Width(gutter).Shrink(0).Padding(0, 13, 0, 6.5).Unselectable()
			a.tkQuoteLine(ui.RichText(lc, a.czTxSpans(st.view.path, i+1, lines[i])...).Font(theme.FontMono).FontSize(artCodeSize).LineHeight(artCodeRow/artCodeSize).
				Grow(1).Shrink(1).MinWidth(0).MinHeight(artCodeRow).Padding(0, 13, 0, 6.5), i+1)
		})
	}).Grow(1).FillWidth().MinHeight(0).Background(bg).Selectable() // one selection across lines (tk_quote.go)
	a.tkQuoteArea("code", wrap.Bounds(), wrap.ID())
	a.c1ArtCodeBody(wrap, &st.view) // Copy takes whole lines, those scrolled away too
}
