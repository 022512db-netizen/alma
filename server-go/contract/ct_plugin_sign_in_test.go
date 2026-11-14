//go:build contract

package contract

import (
	"fmt"
	"net"
	"testing"
	"time"
)

// ctFreePort returns a loopback port that was free a moment ago.
func ctFreePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// ctStartOAuth runs the fixture's oauth command (startOAuthFlow on a free
// port) and returns the callback prompt the headless server offers.
func ctStartOAuth(t *testing.T, c *ctClient, pid string) (map[string]any, int) {
	t.Helper()
	port := ctFreePort(t)
	c.post("/api/plugins/execute-command", map[string]any{"commandId": pid + ".oauth", "args": []any{port}, "detach": true}).Want(200)
	var prompt map[string]any
	eventually(t, 10*time.Second, "sign-in prompt for "+pid, func() bool {
		prompt = ctFindPrompt(c, pid)
		return prompt != nil
	})
	return prompt, port
}

func ctFindPrompt(c *ctClient, pid string) map[string]any {
	ps, _ := c.get("/api/plugin-sign-in/prompts").Want(200).Obj()["prompts"].([]any)
	for _, x := range ps {
		if m, _ := x.(map[string]any); m["pluginId"] == pid {
			return m
		}
	}
	return nil
}

func TestCtPluginSignInComplete(t *testing.T) {
	c := newClient(t)
	pid := ctPluginID("ct-oauth")
	ctInstallPlugin(t, c, pid, nil, "")

	// route: GET /api/plugin-sign-in/prompts
	b := c.get("/api/plugin-sign-in/prompts").Want(200).Obj()
	assertShape(t, "prompts", b, obj{"prompts": "array"})

	prompt, port := ctStartOAuth(t, c, pid)
	cb := fmt.Sprintf("http://localhost:%d/auth/callback", port)
	assertShape(t, "callback prompt", prompt, obj{
		"id": "string", "pluginId": pid, "kind": "callback", "url": "https://auth.invalid/authorize?state=ctstate",
		"callbackUrl": cb, "createdAt": "number",
	})
	pr := "/api/plugin-sign-in/prompts/" + esc(str(prompt["id"]))

	// route: POST /api/plugin-sign-in/prompts/:id/complete
	fail := func(path string, body any, want string) {
		t.Helper()
		e := c.post(path, body).Want(400).Obj()
		assertShape(t, "complete error", e, obj{"ok": false, "error": want})
	}
	fail("/api/plugin-sign-in/prompts/ct-none/complete", map[string]any{"callbackUrl": cb + "?code=x"}, "This sign-in has already finished or timed out.")
	fail(pr+"/complete", map[string]any{}, "That address has no authorization code in it.")
	fail(pr+"/complete", map[string]any{"callbackUrl": 42}, "That address has no authorization code in it.")
	fail(pr+"/complete", map[string]any{"callbackUrl": cb + "?state=ctstate"}, "That address has no authorization code in it.")
	fail(pr+"/complete", map[string]any{"callbackUrl": cb + "?code=abc&state=other"}, "That address belongs to a different sign-in. Paste the one from this sign-in.")
	if ctFindPrompt(c, pid) == nil {
		t.Fatalf("a rejected paste removed the prompt")
	}
	// Just the query is accepted too.
	ok := c.post(pr+"/complete", map[string]any{"callbackUrl": "?code=abc&state=ctstate"}).Want(200).Obj()
	if len(ok) != 1 || ok["ok"] != true {
		t.Fatalf("complete: %v", ok)
	}
	ctWaitStatus(t, c, pid, `oauth:{"code":"abc","state":"ctstate"}`)
	if ctFindPrompt(c, pid) != nil {
		t.Fatalf("completed prompt still listed")
	}
	fail(pr+"/complete", map[string]any{"callbackUrl": cb + "?code=abc&state=ctstate"}, "This sign-in has already finished or timed out.")
}

func TestCtPluginSignInRefused(t *testing.T) {
	c := newClient(t)
	pid := ctPluginID("ct-oauth-deny")
	ctInstallPlugin(t, c, pid, nil, "")
	prompt, port := ctStartOAuth(t, c, pid)
	// route: POST /api/plugin-sign-in/prompts/:id/complete
	e := c.post("/api/plugin-sign-in/prompts/"+esc(str(prompt["id"]))+"/complete",
		map[string]any{"callbackUrl": fmt.Sprintf("http://localhost:%d/auth/callback?error=access_denied", port)}).Want(400).Obj()
	assertShape(t, "refused", e, obj{"ok": false, "error": "Sign-in was refused: access_denied"})
	// The refusal settles the flow with null and drops the prompt.
	ctWaitStatus(t, c, pid, "oauth:null")
	if ctFindPrompt(c, pid) != nil {
		t.Fatalf("refused prompt still listed")
	}
}

func TestCtPluginSignInCancel(t *testing.T) {
	c := newClient(t)
	pid := ctPluginID("ct-oauth-cancel")
	ctInstallPlugin(t, c, pid, nil, "")

	// route: POST /api/plugin-sign-in/prompts/:id/cancel
	if b := c.post("/api/plugin-sign-in/prompts/ct-none/cancel", nil).Want(200).Obj(); len(b) != 1 || b["ok"] != false {
		t.Fatalf("cancel unknown: %v", b)
	}
	prompt, _ := ctStartOAuth(t, c, pid)
	pr := "/api/plugin-sign-in/prompts/" + esc(str(prompt["id"]))
	if b := c.post(pr+"/cancel", nil).Want(200).Obj(); b["ok"] != true {
		t.Fatalf("cancel: %v", b)
	}
	ctWaitStatus(t, c, pid, "oauth:null")
	if ctFindPrompt(c, pid) != nil {
		t.Fatalf("cancelled prompt still listed")
	}
	if b := c.post(pr+"/cancel", nil).Want(200).Obj(); b["ok"] != false {
		t.Fatalf("second cancel: %v", b)
	}
}
