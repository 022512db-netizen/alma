package support

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/rearview"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestExports(t *testing.T) {
	dir := t.TempDir()
	enabled := true
	reg := router.New("")
	rv := &rearview.Service{Sync: func(context.Context) (rearview.State, error) {
		return rearview.State{Enabled: enabled, Dir: dir}, nil
	}}
	(&Service{Rearview: rv}).Register(reg)
	get := func(kind string, code int) string {
		t.Helper()
		return string(jsonx.Marshal(routetest.Want(t, reg, "GET", "/api/support/exports/"+kind, "", code)))
	}
	deferred := func(kind string) {
		t.Helper()
		w, err := routetest.Do(t, reg, "GET", "/api/support/exports/"+kind, "")
		if !errors.Is(err, httpx.ErrDefer) || w.Body.Len() != 0 {
			t.Fatal(kind, err, w.Code)
		}
	}
	if got := get("nope", 400); got != `{"error":"unknown export kind"}` {
		t.Fatal(got)
	}
	if got := get("Errors", 400); got != `{"error":"unknown export kind"}` {
		t.Fatal(got)
	}
	deferred("version")
	deferred("tasks")
	if got := get("errors", 200); got != `{"title":"错误摘要（异常足迹）","text":"（最近 500 条足迹中没有异常 — 问题可能不在已覆盖的系统边界上）"}` {
		t.Fatal(got)
	}
	if got := get("rearview", 200); got != `{"title":"倒后镜片段（最近 30 条）","text":"（倒后镜为空）"}` {
		t.Fatal(got)
	}
	lines := []string{
		`{"t":"T1","c":"a>b","m":"✓"}`,
		`{"t":"T2","c":"a>c","m":"!"}`,
		`{"c":"a>d"}`,
		`{"t":3,"c":"a>e","m":null}`,
	}
	if err := os.WriteFile(filepath.Join(dir, "ledger.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := get("errors", 200); got != `{"title":"错误摘要（异常足迹）","text":"3 a>e null\nundefined a>d undefined\nT2 a>c !"}` {
		t.Fatal(got)
	}
	if got := get("rearview", 200); got != `{"title":"倒后镜片段（最近 30 条）","text":"3 a>e null\nundefined a>d undefined\nT2 a>c !\nT1 a>b ✓"}` {
		t.Fatal(got)
	}
	var many []string
	for i := 0; i < 40; i++ {
		many = append(many, `{"t":"x","c":"c","m":"!"}`)
	}
	if err := os.WriteFile(filepath.Join(dir, "ledger.jsonl"), []byte(strings.Join(many, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := get("errors", 200); strings.Count(got, "x c !") != 20 {
		t.Fatal(got)
	}
	if got := get("rearview", 200); strings.Count(got, "x c !") != 30 {
		t.Fatal(got)
	}
	if err := os.WriteFile(filepath.Join(dir, "ledger.jsonl"), []byte(`{"t":{},"c":"c","m":"!"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	deferred("errors")
	enabled = false
	deferred("rearview")
	if got := get("other", 400); got != `{"error":"unknown export kind"}` {
		t.Fatal(got)
	}
}
