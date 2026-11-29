package app

// A guard for the artifacts dock's handlers. A herdr chat has no Alma
// thread (a.current is ""), so a handler that answers "no Alma thread" with
// a bare return makes its control do nothing in a herdr chat: the bug
// family where the dock drew every control and half of them were dead.
// Such a return must say why (a toast, a disabled state) or route the
// herdr chat first (art_conv.go, hd_art.go). Where a bare return is the
// explicit degradation, a "dock:" comment on the if, or just above it,
// says why.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// dockFiles are the dock's own files and those of its actions.
var dockFiles = regexp.MustCompile(`^(art_|artifacts|out_|w1_|ap_|x3_|e1_|c1_|c4_|br_|bp_|bz_|hd_art|hd_quote|ux17_dock|ux19_focus|ux51_copy_pr|pol_mermaid)`)

func TestDockNoSilentAlmaThreadReturn(t *testing.T) {
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var bad []string
	checked := 0
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") || !dockFiles.MatchString(name) {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		bad = append(bad, dockSilentReturns(fset, f)...)
	}
	if checked < 20 {
		t.Fatalf("only %d dock files matched: the pattern no longer finds the dock", checked)
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Errorf("%s: a bare return when there is no Alma thread (a.current == \"\"): a herdr chat gets a dead control. Route the herdr chat first (artConv), show why (showError / artUnsupported), or mark the explicit degradation with a \"dock:\" comment", b)
	}
}

// TestDockSilentReturnCatches keeps the guard honest: it finds the shapes
// the dead controls had, and lets the marked and the loud ones through.
func TestDockSilentReturnCatches(t *testing.T) {
	src := `package app
func (a *App) direct() {
	if a.current == "" {
		return
	}
}
func (a *App) viaVar(s *artState) {
	key := s.threadID
	if key == "" {
		key = a.current
	}
	if key == "" || a.client == nil {
		return
	}
}
func (a *App) marked() {
	// dock: nothing to float without a chat of either kind.
	if a.current == "" {
		return
	}
}
func (a *App) loud() {
	if a.current == "" {
		a.showError("no chat")
		return
	}
}
func (a *App) answers() bool {
	if a.current == "" {
		return false
	}
	return true
}
func (a *App) other(x string) {
	if x == "" {
		return
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "probe.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	got := dockSilentReturns(fset, f)
	want := []string{"probe.go:3 direct", "probe.go:12 viaVar"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("found %v, want %v", got, want)
	}
}

// dockSilentReturns lists "file:line func" for each if whose body is only a
// bare return and whose condition tests a.current (or a variable set from
// it) against "", without a "dock:" comment on or just above the if.
func dockSilentReturns(fset *token.FileSet, f *ast.File) []string {
	marked := map[int]bool{}
	for _, g := range f.Comments {
		for _, c := range g.List {
			if strings.Contains(c.Text, "dock:") {
				marked[fset.Position(c.End()).Line] = true
			}
		}
	}
	isCurrent := func(e ast.Expr) bool {
		s, ok := e.(*ast.SelectorExpr)
		if !ok || s.Sel.Name != "current" {
			return false
		}
		x, ok := s.X.(*ast.Ident)
		return ok && x.Name == "a"
	}
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		fromCurrent := map[string]bool{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if as, ok := n.(*ast.AssignStmt); ok && len(as.Lhs) == len(as.Rhs) {
				for i, r := range as.Rhs {
					if id, ok := as.Lhs[i].(*ast.Ident); ok && isCurrent(r) {
						fromCurrent[id.Name] = true
					}
				}
			}
			return true
		})
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			is, ok := n.(*ast.IfStmt)
			if !ok || len(is.Body.List) != 1 {
				return true
			}
			if r, ok := is.Body.List[0].(*ast.ReturnStmt); !ok || len(r.Results) > 0 {
				return true
			}
			tests := false
			ast.Inspect(is.Cond, func(n ast.Node) bool {
				b, ok := n.(*ast.BinaryExpr)
				if !ok || b.Op != token.EQL {
					return true
				}
				for _, p := range [][2]ast.Expr{{b.X, b.Y}, {b.Y, b.X}} {
					lit, ok := p[1].(*ast.BasicLit)
					if !ok || lit.Value != `""` {
						continue
					}
					if isCurrent(p[0]) {
						tests = true
					}
					if id, ok := p[0].(*ast.Ident); ok && fromCurrent[id.Name] {
						tests = true
					}
				}
				return true
			})
			line := fset.Position(is.Pos()).Line
			if tests && !marked[line] && !marked[line-1] {
				out = append(out, fset.Position(is.Pos()).Filename+":"+strconv.Itoa(line)+" "+fn.Name.Name)
			}
			return true
		})
	}
	return out
}
