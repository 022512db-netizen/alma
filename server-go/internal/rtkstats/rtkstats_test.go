package rtkstats

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/store"
)

func TestRTKStats(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", "")
	t.Setenv("XDG_DATA_HOME", "")
	reg := router.New("")
	Register(reg)

	emptyBody := `{"available":false,"summary":{"totalCommands":0,"totalInputTokens":0,"totalOutputTokens":0,"totalSavedTokens":0,"avgSavingsPct":0,"totalTimeMs":0,"avgTimeMs":0},"daily":[],"byCommand":[],"recent":[]}`
	body := func() string {
		t.Helper()
		w, err := routetest.Do(t, reg, "GET", "/api/rtk/stats", "")
		if err != nil || w.Code != 200 {
			t.Fatalf("%v %d %s", err, w.Code, w.Body)
		}
		return w.Body.String()
	}
	if got := body(); got != emptyBody {
		t.Fatalf("no database: %s", got)
	}

	p, _ := dbPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE other (x)`); err != nil {
		t.Fatal(err)
	}
	if got := body(); got != emptyBody {
		t.Fatalf("no commands table: %s", got)
	}

	d0 := time.Now().UTC().Format("2006-01-02")
	if _, err := db.Exec(`CREATE TABLE commands (id INTEGER PRIMARY KEY, timestamp TEXT NOT NULL, original_cmd TEXT NOT NULL,
		rtk_cmd TEXT NOT NULL, input_tokens INTEGER NOT NULL, output_tokens INTEGER NOT NULL, saved_tokens INTEGER NOT NULL,
		savings_pct REAL NOT NULL, exec_time_ms INTEGER DEFAULT 0, project_path TEXT DEFAULT '');
		INSERT INTO commands (timestamp, original_cmd, rtk_cmd, input_tokens, output_tokens, saved_tokens, savings_pct, exec_time_ms)
		VALUES ('` + d0 + `T01:00:00+00:00', 'git diff', 'rtk git diff', 3, 1, 2, 66.66, 5),
		       ('` + d0 + `T02:00:00+00:00', 'git', 'rtk git', 0, 0, 0, 0.0, 6)`); err != nil {
		t.Fatal(err)
	}
	got := body()
	for _, part := range []string{
		`{"available":true,"summary":{"totalCommands":2,"totalInputTokens":3,"totalOutputTokens":1,"totalSavedTokens":2,"avgSavingsPct":66.66666666666666,"totalTimeMs":11,"avgTimeMs":6},`,
		`"byCommand":[{"command":"git","count":2,"savedTokens":2,"avgSavingsPct":33.33,"avgTimeMs":6}]`,
		`"recent":[{"timestamp":"` + d0 + `T02:00:00+00:00","originalCmd":"git","rtkCmd":"rtk git","inputTokens":0,`,
	} {
		if !strings.Contains(got, part) {
			t.Fatalf("missing %s in %s", part, got)
		}
	}

	// A BLOB is a Buffer to Node: not reproduced.
	if _, err := db.Exec(`UPDATE commands SET rtk_cmd = x'00'`); err != nil {
		t.Fatal(err)
	}
	if _, err := routetest.Do(t, reg, "GET", "/api/rtk/stats", ""); err == nil {
		t.Fatal("blob column: want defer")
	}
}

func TestJSRound(t *testing.T) {
	for in, want := range map[float64]float64{0.5: 1, 1.5: 2, 2.5: 3, -0.5: 0, -1.5: -1, 9.5: 10, 255.75: 256, 0.49999999999999994: 0} {
		if got := jsRound(in); got != want {
			t.Errorf("jsRound(%v) = %v, want %v", in, got, want)
		}
	}
}
