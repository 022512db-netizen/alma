package remotehosts

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// fakeSSH runs the remote command locally for a *-ok target, and plays a
// failure for the others; it logs its argv.
const fakeSSH = `#!/bin/sh
printf "%s\n" "$*" >> "$FAKE_SSH_LOG"
tgt=; prev=
for a; do tgt=$prev; prev=$a; done
case "$tgt" in
*-ok) exec /bin/sh -c "$prev" ;;
*-down) echo "ssh: connect to host down port 22: Connection refused" >&2; exit 255 ;;
*-deny) echo "u@deny: Permission denied (publickey)." >&2; exit 255 ;;
*-bare255) exit 255 ;;
*-motd) echo "  welcome  " >&2; exit 0 ;;
*-exit3) echo " boom " >&2; exit 3 ;;
esac
exit 1
`

const sshSchema = `
CREATE TABLE remote_hosts (id TEXT PRIMARY KEY, name TEXT NOT NULL, ssh_target TEXT NOT NULL, port INTEGER, identity_file TEXT, source TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE workspaces (id TEXT PRIMARY KEY, remote_host_id TEXT);
`

func TestB57SSH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh fake")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "ssh")
	os.WriteFile(bin, []byte(fakeSSH), 0o755)
	logf := filepath.Join(dir, "log")
	t.Setenv("ALMA_SSH_BIN", bin)
	t.Setenv("FAKE_SSH_LOG", logf)
	t.Setenv("ALMA_USER_DATA_DIR", filepath.Join(dir, "ud"))
	home := filepath.Join(dir, "home")
	os.MkdirAll(filepath.Join(home, "proj", "sub dir"), 0o755)
	os.WriteFile(filepath.Join(home, "proj", "a.txt"), nil, 0o644)
	os.WriteFile(filepath.Join(home, "proj", ".hidden"), nil, 0o644)
	t.Setenv("HOME", home)

	db := routetest.DB(t, sshSchema)
	for _, h := range [][]any{{"ok", "h-ok", 2222, "/k/id"}, {"down", "h-down", nil, nil}, {"deny", "h-deny", nil, nil},
		{"bare", "h-bare255", nil, nil}, {"motd", "h-motd", nil, nil}, {"x3", "h-exit3", nil, nil}} {
		if _, err := db.Exec(`INSERT INTO remote_hosts VALUES (?, ?, ?, ?, ?, 'manual', 'x', 'x')`, h[0], "N"+h[0].(string), h[1], h[2], h[3]); err != nil {
			t.Fatal(err)
		}
	}
	var reports []string
	reg := router.New("")
	svc := &Service{DB: func() *sql.DB { return db }, Report: func(_ context.Context, id string, marks []any, info any) error {
		reports = append(reports, id+" "+jsonx.MarshalString(marks)+" "+jsonx.MarshalString(info))
		return nil
	}}
	svc.register(reg)
	norm := func(s string) string {
		s = strings.ReplaceAll(s, home, "<home>")
		return s
	}
	do := func(method, target string) string {
		t.Helper()
		rec, err := routetest.Do(t, reg, method, target, "")
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		return norm(rec.Body.String())
	}
	take := func() string { s := norm(strings.Join(reports, "\n")); reports = nil; return s }

	got := do("POST", "/api/remote-hosts/ok/test")
	if !strings.HasPrefix(got, `{"ok":true,"latencyMs":`) || !strings.Contains(got, `"info":{"home":"<home>","platform":"`+map[string]string{"darwin": "Darwin", "linux": "Linux"}[runtime.GOOS]+`"`) {
		t.Fatalf("ok %s", got)
	}
	if r := take(); !strings.HasPrefix(r, `ok [{"state":"connected","latencyMs":`) || !strings.Contains(r, `{"home":"<home>"`) {
		t.Fatalf("ok report %s", r)
	}
	b, _ := os.ReadFile(logf)
	if want := "-o ConnectTimeout=10 -o ServerAliveInterval=15 -o ServerAliveCountMax=4 -o StrictHostKeyChecking=accept-new -o BatchMode=yes -o ControlMaster=auto -o ControlPath=" +
		filepath.Join(dir, "ud", "ssh-cm", "%C") + " -o ControlPersist=600 -p 2222 -i /k/id h-ok sh -c 'printf %s\\\\n "; !strings.HasPrefix(string(b), want) {
		t.Fatalf("argv %s", b)
	}
	if st, err := os.Stat(filepath.Join(dir, "ud", "ssh-cm")); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("cm dir %v", err)
	}

	for _, c := range []struct{ id, body, report string }{
		{"down", `"error":"SSH connection to Ndown failed: ssh: connect to host down port 22: Connection refused — the host is unreachable (network down, VPN off, or sshd not running)."}`,
			`down [{"state":"error","error":"ssh: connect to host down port 22: Connection refused"},{"state":"error","error":"SSH connection to Ndown failed: ssh: connect to host down port 22: Connection refused — the host is unreachable (network down, VPN off, or sshd not running)."}] null`},
		{"deny", `"error":"SSH connection to Ndeny failed: u@deny: Permission denied (publickey). — authentication failed.`, ""},
		{"bare", `"error":"SSH connection to Nbare failed: SSH connection failed"}`, ""},
		{"motd", `"error":"welcome"}`, `motd [{"state":"error","error":"welcome"}] null`},
	} {
		got := do("POST", "/api/remote-hosts/"+c.id+"/test")
		if !strings.HasPrefix(got, `{"ok":false,"latencyMs":`) || !strings.Contains(got, c.body) {
			t.Fatalf("%s: %s", c.id, got)
		}
		if r := take(); c.report != "" && r != c.report {
			t.Fatalf("%s report %s", c.id, r)
		}
	}
	if got := do("POST", "/api/remote-hosts/nope/test"); got != `{"error":"Remote host not found"}` {
		t.Fatal(got)
	}

	// Browse.
	if got, want := do("GET", "/api/remote-hosts/ok/browse?path=~/proj"), `{"path":"<home>/proj","parent":"<home>","entries":[{"name":".hidden","isDirectory":false},{"name":"a.txt","isDirectory":false},{"name":"sub dir","isDirectory":true}]}`; got != want {
		t.Fatalf("browse %s", got)
	}
	if r := take(); r != `ok [{"state":"connected"}] null` {
		t.Fatalf("browse report %s", r)
	}
	if got := do("GET", "/api/remote-hosts/ok/browse?path=a&path=b"); !strings.HasPrefix(got, `{"path":"<home>","parent":"`) {
		t.Fatalf("two paths: home %s", got)
	}
	if got := do("GET", "/api/remote-hosts/ok/browse?path=/"); !strings.HasPrefix(got, `{"path":"/","parent":null,`) {
		t.Fatalf("root %s", got)
	}
	take()
	if got := do("GET", "/api/remote-hosts/ok/browse?path=~/nope"); got != `{"error":"Directory not found on remote host: ~/nope"}` {
		t.Fatalf("missing %s", got)
	}
	if r := take(); r != "" {
		t.Fatalf("missing marks nothing: %s", r)
	}
	if got := do("GET", "/api/remote-hosts/x3/browse"); got != `{"error":"boom"}` {
		t.Fatalf("exit3 %s", got)
	}
	if got := do("GET", "/api/remote-hosts/down/browse?path=/x"); !strings.HasPrefix(got, `{"error":"SSH connection to Ndown failed: `) {
		t.Fatalf("down browse %s", got)
	}
	if r := take(); r != `down [{"state":"error","error":"ssh: connect to host down port 22: Connection refused"}] null` {
		t.Fatalf("down browse report %s", r)
	}
	if _, err := routetest.Do(t, reg, "GET", "/api/remote-hosts/ok/browse?path[a]=1", ""); err == nil {
		t.Fatal("qs object should defer")
	}

	t.Setenv("ALMA_SSH_BIN", filepath.Join(dir, "missing"))
	if got := do("POST", "/api/remote-hosts/ok/test"); !strings.Contains(got, `"error":"The `+"`ssh`"+` binary was not found on this machine. Install OpenSSH client to use remote projects."}`) {
		t.Fatalf("enoent %s", got)
	}
}

func TestB57Helpers(t *testing.T) {
	for in, want := range map[string]string{"/a/b": "/a", "/a": "/", "/": "/", "a": ".", "a/b/": "a", "//a": "//", "": ".", "/a//b": "/a/", "a/b//": "a"} {
		if got := posixDirname(in); got != want {
			t.Errorf("dirname(%q) = %q want %q", in, got, want)
		}
	}
	if got := remoteCdExpr("~/it's"); got != `cd "$HOME"/'it'\''s'` {
		t.Fatal(got)
	}
	if got := classifySshError("Could not resolve hostname x"); !strings.HasSuffix(got, "check the host name / your network.") {
		t.Fatal(got)
	}
	if got := classifySshError("Host key verification failed."); !strings.HasSuffix(got, "update ~/.ssh/known_hosts.") {
		t.Fatal(got)
	}
}
