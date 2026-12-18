package herdr

import "testing"

func TestRpcErrText(t *testing.T) {
	for _, c := range []struct {
		e         any
		msg, code string
	}{
		{map[string]any{"code": "spawn_failed", "message": "cannot start zsh"}, "cannot start zsh", "spawn_failed"},
		{map[string]any{"code": "workspace_exists"}, "herdr error (workspace_exists) in workspace.create", "workspace_exists"},
		{map[string]any{"code": "error", "message": " "}, "herdr error in workspace.create", "error"},
		{map[string]any{}, "herdr error in workspace.create", ""},
		{"Internal Server Error", "Internal Server Error", ""},
		{true, "herdr error in workspace.create", ""},
	} {
		msg, code := rpcErrText(c.e, "workspace.create")
		if msg != c.msg || code != c.code {
			t.Errorf("%v: got %q %q, want %q %q", c.e, msg, code, c.msg, c.code)
		}
	}
}
