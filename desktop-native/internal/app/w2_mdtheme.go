package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// w2MdScheme remembers which base46 scheme the shared Markdown theme was
// built for, so picking another theme rebuilds the code-block colors.
var w2MdScheme = map[*App]string{}

// w2MdPal is the (theme-mapped) palette the Markdown was last drawn
// with; the code block's chrome takes its colours (mapping.ts's card
// for --code-block background) instead of the built-in palette.
var w2MdPal = map[*App]*theme.Palette{}

// w2CodeBlockPal is the palette for codeBlock: the drawn one when it is
// of the Markdown's mode, else def.
func (a *App) w2CodeBlockPal(def *theme.Palette) *theme.Palette {
	if wp := w2MdPal[a]; wp != nil && wp.Dark == def.Dark {
		return wp
	}
	return def
}

// w2B16Dark / w2B16Light are shiki-theme.ts's complete
// DEFAULT_DARK_BASE16 / DEFAULT_LIGHT_BASE16 (getCompleteBase16).
var w2B16Dark = map[string]string{
	"base00": "#282c34", "base01": "#353b45", "base02": "#3e4451", "base03": "#7f848e",
	"base04": "#565c64", "base05": "#abb2bf", "base06": "#b6bdca", "base07": "#c8ccd4",
	"base08": "#e06c75", "base09": "#d19a66", "base0A": "#e5c07b", "base0B": "#98c379",
	"base0C": "#56b6c2", "base0D": "#61afef", "base0E": "#c678dd", "base0F": "#be5046",
}

var w2B16Light = map[string]string{
	"base00": "#fafafa", "base01": "#f0f0f1", "base02": "#e5e5e6", "base03": "#a0a1a7",
	"base04": "#696c77", "base05": "#383a42", "base06": "#202227", "base07": "#090a0b",
	"base08": "#e45649", "base09": "#986801", "base0A": "#c18401", "base0B": "#50a14f",
	"base0C": "#0184bc", "base0D": "#4078f2", "base0E": "#a626a4", "base0F": "#ca1243",
}

// w2MdSchemeStale reports (and records) a change of the active base46
// scheme for p's mode since the Markdown theme was last built; the
// message-row derivations copied from it are dropped too.
func (a *App) w2MdSchemeStale(p *theme.Palette) bool {
	w2MdPal[a] = p
	_, _, name := a.e1TermScheme(p.Dark)
	if p.Dark {
		// Dark and Soft Dark are both dark: the background tells them apart.
		name = fmt.Sprintf("d:%02x%02x%02x:", p.Background.R, p.Background.G, p.Background.B) + name
	} else {
		name = "l:" + name
	}
	if old, ok := w2MdScheme[a]; ok && old == name {
		return false
	}
	w2MdScheme[a] = name
	a.msgUI.mdReady = false
	return true
}

// w2MdSchemeTokens is applyBase46ThemeForMode → generateShikiTheme: when
// a base46 (built-in or custom) scheme is picked for this mode, the
// code-block token colors come from its base16; otherwise the default
// one-dark-pro / one-light colors set by applyMarkdownTheme stay.
func (a *App) w2MdSchemeTokens(p *theme.Palette, ct *editor.Theme) {
	b16, typ, _ := a.e1TermScheme(p.Dark)
	if b16 == nil {
		return
	}
	isDark := typ == "dark"
	def := w2B16Light
	if isDark {
		def = w2B16Dark
	}
	get := func(k string) ui.Color {
		if v := b16[k]; v != "" {
			return ui.Hex(v)
		}
		return ui.Hex(def[k])
	}
	tok := func(k editor.TokenKind, c ui.Color, italic bool) {
		ct.Tokens[k] = editor.TokenStyle{Color: c, Italic: italic}
	}
	fg := get("base05")
	ct.Text = fg
	tok(editor.TokenText, fg, false)
	tok(editor.TokenComment, e1TermCommentContrast(get("base03"), get("base00"), isDark), true)
	tok(editor.TokenVariable, get("base08"), false)
	tok(editor.TokenConstant, get("base09"), false)
	tok(editor.TokenNumber, get("base09"), false)
	tok(editor.TokenString, get("base0B"), false)
	tok(editor.TokenEscape, get("base0C"), false)
	tok(editor.TokenRegexp, get("base0C"), false)
	tok(editor.TokenFunction, get("base0D"), false)
	tok(editor.TokenKeyword, get("base0E"), false)
	tok(editor.TokenType, get("base0A"), false)
	tok(editor.TokenTag, get("base08"), false)
	tok(editor.TokenAttribute, get("base09"), false)
	tok(editor.TokenOperator, fg, false)
	tok(editor.TokenPunctuation, fg, false)
	tok(editor.TokenProperty, get("base08"), false)
	tok(editor.TokenMeta, get("base0D"), false)
}
