//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// b57FakeSSH comes first on PATH while TestCtRemoteSSHB57 runs: a ct-b57-ok
// target runs the remote command locally, the others play a failure; any
// other target is the real ssh.
const b57FakeSSH = `#!/bin/sh
tgt=; prev=
for a; do tgt=$prev; prev=$a; done
case "$tgt" in
ct-b57-ok*) exec /bin/sh -c "$prev" ;;
ct-b57-down*) echo "ssh: connect to host down port 22: Connection refused" >&2; exit 255 ;;
ct-b57-deny*) echo "u@deny: Permission denied (publickey)." >&2; exit 255 ;;
ct-b57-bare*) exit 255 ;;
ct-b57-motd*) echo "  welcome  " >&2; exit 0 ;;
ct-b57-exit3*) echo " boom " >&2; exit 3 ;;
esac
exec /usr/bin/ssh "$@"
`

// TestCtRemoteSSHB57 runs POST /api/remote-hosts/:id/test and GET
// /api/remote-hosts/:id/browse (B57) over a fake ssh: the answers, the
// remote_host_status broadcasts (one per state change) and the status the
// list reads back. Node, Go, go-proxy and TURNS share one golden.
func TestCtRemoteSSHB57(t *testing.T) {
	c := newClient(t)
	sandbox := b33Sandbox(t)
	b33WriteExec(t, filepath.Join(sandbox, "ghbin", "ssh"), b57FakeSSH)
	home := sandbox
	os.MkdirAll(filepath.Join(home, "ct-b57", "sub dir"), 0o755)
	os.WriteFile(filepath.Join(home, "ct-b57", "a.txt"), nil, 0o644)
	os.WriteFile(filepath.Join(home, "ct-b57", ".hidden"), nil, 0o644)
	t.Cleanup(func() { os.RemoveAll(filepath.Join(home, "ct-b57")) })

	ws := wsDial(t, "/ws/threads")
	n := newB22Norm()
	n.sub(home, "<home>")
	hn, _ := os.Hostname()
	var lines []string
	ids := map[string]string{}
	for _, k := range []string{"ok", "down", "deny", "bare", "motd", "exit3"} {
		h := c.post("/api/remote-hosts", map[string]any{"sshTarget": uniq("ct-b57-" + k), "name": "B57 " + k, "port": 2222}).Want(201).Obj()
		id := str(h["id"])
		ids[k] = id
		n.add(id, "<"+k+">")
		t.Cleanup(func() { c.del("/api/remote-hosts/" + esc(id)) })
	}
	lat := regexp.MustCompile(`"(latencyMs)":\d+`)
	at := regexp.MustCompile(`"checkedAt":"[^"]+"`)
	osName := regexp.MustCompile(`"platform":"(Darwin|Linux)"`)
	clean := func(b []byte) string {
		s := n.str(string(b))
		s = lat.ReplaceAllString(s, `"$1":<n>`)
		s = at.ReplaceAllString(s, `"checkedAt":<t>`)
		// The fake ssh runs uname -s here: Darwin on mac1/mac2, Linux on WSL.
		s = osName.ReplaceAllString(s, `"platform":<os>`)
		if hn != "" {
			s = strings.ReplaceAll(s, `"hostname":"`+hn+`"`, `"hostname":<host>`)
			s = strings.ReplaceAll(s, `"hostname":"`+strings.SplitN(hn, ".", 2)[0]+`"`, `"hostname":<host>`)
		}
		return s
	}
	statusOf := func(id string) string {
		for _, x := range c.get("/api/remote-hosts").Want(200).Arr() {
			if dig(x, "id") == id {
				b, _ := json.Marshal(dig(x, "status"))
				return clean(b)
			}
		}
		return "missing"
	}
	broadcasts := func(mark int, id string, want int) {
		t.Helper()
		var got []string
		ws.waitFor(mark, 20*time.Second, "remote_host_status", func(m map[string]any) bool {
			if m["type"] == "remote_host_status" && dig(m, "data", "hostId") == id {
				b, _ := json.Marshal(m["data"])
				got = append(got, clean(b))
			}
			return len(got) >= want
		})
		for _, g := range got {
			lines = append(lines, "  ws "+g)
		}
	}
	step := func(name, k, method, path string, want int) {
		t.Helper()
		id := ids[k]
		mark := ws.mark()
		var r *ctResp
		if method == "POST" {
			// route: POST /api/remote-hosts/:id/test
			r = c.post("/api/remote-hosts/"+esc(id)+path, nil)
		} else {
			// route: GET /api/remote-hosts/:id/browse
			r = c.get("/api/remote-hosts/" + esc(id) + path)
		}
		body := clean(r.Body)
		if strings.HasPrefix(name, "browse home") {
			// The sandbox's own listing changes with the other tests.
			body = "path " + n.str(str(r.Obj()["path"]))
		}
		lines = append(lines, name+" "+itoa(r.Status)+" "+body)
		if want > 0 {
			broadcasts(mark, id, want)
		}
		lines = append(lines, "  status "+statusOf(id))
	}

	step("test ok", "ok", "POST", "/test", 1)
	step("test ok again", "ok", "POST", "/test", 0)
	step("browse proj", "ok", "GET", "/browse?path=~/ct-b57", 0)
	step("browse home (two paths)", "ok", "GET", "/browse?path=~/ct-b57&path=x", 0)
	step("browse missing", "ok", "GET", "/browse?path=~/ct-b57/nope", 0)
	step("browse abs", "ok", "GET", "/browse?path="+esc(filepath.Join(home, "ct-b57", "sub dir")), 0)
	step("test down", "down", "POST", "/test", 1)
	step("browse down", "down", "GET", "/browse?path=/x", 0)
	step("test deny", "deny", "POST", "/test", 1)
	step("test bare", "bare", "POST", "/test", 1)
	step("test motd", "motd", "POST", "/test", 1)
	step("browse exit3", "exit3", "GET", "/browse", 0)
	step("test exit3", "exit3", "POST", "/test", 1)
	step("test ok after", "ok", "POST", "/test", 0)
	wantErr(t, c.get("/api/remote-hosts/ct-b57-nope/browse?path=/"), 404, "Remote host not found")
	goldenCompare(t, "remote_ssh_b57.golden", lines)
}
