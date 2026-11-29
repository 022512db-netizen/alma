package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// sgSpacingCalls are the calls that space a settings page: their numbers
// come from the grid (settings_grid.go), never from the page.
var sgSpacingCalls = map[string]bool{"Padding": true, "Gap": true, "GapX": true, "GapY": true, "Margin": true}

// sgLiteralSpacing lists every spacing call in file whose arguments hold a
// number of their own: a literal other than 0 that is not a factor of a
// named step (2*sgEmptyPadY scales a name; 13 is a number of its own).
func sgLiteralSpacing(t *testing.T, file string) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !sgSpacingCalls[sel.Sel.Name] {
			return true
		}
		for _, arg := range call.Args {
			factors := map[ast.Node]bool{}
			ast.Inspect(arg, func(n ast.Node) bool {
				if b, ok := n.(*ast.BinaryExpr); ok && (b.Op == token.MUL || b.Op == token.QUO) {
					factors[b.X], factors[b.Y] = true, true
				}
				if _, ok := n.(*ast.CallExpr); ok {
					return false // a call's own arguments are its business
				}
				lit, ok := n.(*ast.BasicLit)
				if !ok || (lit.Kind != token.INT && lit.Kind != token.FLOAT) || factors[lit] {
					return true
				}
				if strings.Trim(lit.Value, "0.") == "" {
					return true // 0
				}
				out = append(out, fset.Position(lit.Pos()).String()+": "+sel.Sel.Name+"(… "+lit.Value+" …)")
				return true
			})
		}
		return true
	})
	return out
}

// No settings page spaces itself with a number of its own (user report
// 2026-11-30): every Padding, Gap and Margin on a settings page, its kits
// and its dialogs names a step of the settings grid.
func TestSettingsSpacingIsNamed(t *testing.T) {
	files, _ := filepath.Glob("settings*.go")
	files = append(files,
		// Settings pages drawn from files named for their feature.
		"d6_persona.go", "d6_settings.go", "gc1_tts_engines.go", "gd1_settings.go", "handoff_settings.go",
		"n1_mobilerelay.go", "n1_settings_workspace.go", "n1_skills.go", "n1_team.go", "n2_personal_notif.go",
		"y1_firewall.go", "br_oa_mcp.go", "ux25_cron.go")
	sort.Strings(files)
	var checked int
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "settings_grid.go" {
			continue
		}
		checked++
		for _, b := range sgLiteralSpacing(t, f) {
			t.Error(b)
		}
	}
	t.Logf("%d files checked", checked)
}
