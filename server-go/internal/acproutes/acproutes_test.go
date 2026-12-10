package acproutes

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// The fixture of electron/agy-usage.test.ts.
const usageOut = "Gemini Models\tWeekly Limit Remaining\t95%\t2026-12-08T08:24:50Z\n" +
	"Gemini Models\tFive Hour Limit Remaining\t100%\t2026-12-05T14:40:07Z\r\n" +
	"Claude and GPT models\tWeekly Limit Remaining\t100%\t1970-01-01T00:00:00Z\n" +
	"Claude and GPT models\tFive Hour Limit Remaining\t12.5%\t1970-01-01T00:00:00Z\n" +
	"\nsome warning line\n"

const usageJSON = `[{"group":"Gemini Models","window":"weekly","remaining":95,"resetsAt":"2026-12-08T08:24:50.000Z"},` +
	`{"group":"Gemini Models","window":"fiveHour","remaining":100,"resetsAt":"2026-12-05T14:40:07.000Z"},` +
	`{"group":"Claude and GPT models","window":"weekly","remaining":100},` +
	`{"group":"Claude and GPT models","window":"fiveHour","remaining":12.5}]`

func objects(rows []Window) []any {
	out := make([]any, len(rows))
	for i, r := range rows {
		out[i] = r.Object()
	}
	return out
}

func TestG186ParseAgyUsage(t *testing.T) {
	rows, ok := ParseAgyUsage(usageOut)
	if !ok || jsonx.MarshalString(objects(rows)) != usageJSON {
		t.Fatalf("rows = %s", jsonx.MarshalString(objects(rows)))
	}
	if rows, ok := ParseAgyUsage("Error: not signed in\n"); !ok || len(rows) != 0 {
		t.Fatalf("no rows: %v", rows)
	}
	// Clamped, another label kept, a date-only reset read as UTC midnight.
	rows, _ = ParseAgyUsage("G\tMonthly\t150 %\t2026-12-01\nG\t5h\t-\n")
	if got := jsonx.MarshalString(objects(rows)); got != `[{"group":"G","window":"Monthly","remaining":100,"resetsAt":"2026-12-01T00:00:00.000Z"}]` {
		t.Fatal(got)
	}
	// A reset in a form Go does not read is Node's.
	if _, ok := ParseAgyUsage("G\tWeekly\t5%\tDec 8, 2026\n"); ok {
		t.Fatal("read an unknown time")
	}
}

func TestG186WithEnv(t *testing.T) {
	got := withEnv([]string{"A=1", "Path=x", "PATH=y"}, "PATH", "z", true)
	if !reflect.DeepEqual(got, []string{"A=1", "PATH=z"}) {
		t.Fatal(got)
	}
	got = withEnv([]string{"Path=x", "PATH=y"}, "PATH", "z", false)
	if !reflect.DeepEqual(got, []string{"Path=x", "PATH=z"}) {
		t.Fatal(got)
	}
}

func TestG186AgyUsageRoute(t *testing.T) {
	dir := t.TempDir()
	agy := filepath.Join(dir, "agy")
	if err := os.WriteFile(agy, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"AGY_BIN": agy, "PATH": dir}
	var gotBin string
	var gotArgs, gotEnv []string
	stdout, stderr, runErr := usageOut, "", error(nil)
	s := &Service{
		Host: acpsession.Host{GOOS: runtime.GOOS, Home: dir, Getenv: func(k string) string { return env[k] },
			Environ: func() []string { return []string{"KEEP=1", "PATH=" + dir} }},
		Run: func(_ context.Context, bin string, args, e []string) (string, string, error) {
			gotBin, gotArgs, gotEnv = bin, args, e
			return stdout, stderr, runErr
		},
	}
	r := router.New("")
	s.Register(r)
	get := func(status int) string {
		t.Helper()
		return jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/acp/agy-usage", "", status))
	}
	if got := get(200); got != `{"windows":`+usageJSON+`}` {
		t.Fatal(got)
	}
	if gotBin != agy || !reflect.DeepEqual(gotArgs, []string{"usage"}) || gotEnv[0] != "KEEP=1" || !strings.HasPrefix(gotEnv[len(gotEnv)-2], "PATH=") ||
		gotEnv[len(gotEnv)-1] != "AGY_CLI_DISABLE_AUTO_UPDATE=true" {
		t.Fatalf("ran %s %v %v", gotBin, gotArgs, gotEnv)
	}

	// Rows win over a failed exit; otherwise stderr's last line, then
	// execFile's message.
	runErr = &exec.ExitError{}
	if got := get(200); !strings.Contains(got, "Gemini Models") {
		t.Fatal(got)
	}
	stdout, stderr = "", "warn\nError: not signed in\n"
	if got := get(500); got != `{"error":"Error: not signed in"}` {
		t.Fatal(got)
	}
	stderr = ""
	if got := get(500); got != jsonx.MarshalString(map[string]any{"error": "Command failed: " + agy + " usage\n"}) {
		t.Fatal(got)
	}
	runErr = nil
	if got := get(500); got != `{"error":"no quota in agy usage"}` {
		t.Fatal(got)
	}
	stdout = "G\tWeekly\t5%\tDec 8, 2026\n"
	if _, err := routetest.Do(t, r, http.MethodGet, "/api/acp/agy-usage", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("unknown time: %v", err)
	}

	// No agy anywhere (the fixed extra PATH dirs are this machine's).
	for _, d := range []string{"/usr/local/bin", "/opt/homebrew/bin", "/opt/homebrew/sbin"} {
		if _, err := os.Stat(filepath.Join(d, "agy")); err == nil {
			t.Skip("agy is installed on this machine")
		}
	}
	env = map[string]string{}
	s.Host.Home = filepath.Join(dir, "nohome")
	s.Host.Environ = func() []string { return []string{"PATH=" + filepath.Join(dir, "none")} }
	if got := get(500); got != `{"error":"agy is not installed"}` {
		t.Fatal(got)
	}
}
