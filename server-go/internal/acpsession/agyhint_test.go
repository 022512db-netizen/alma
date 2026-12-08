package acpsession

import (
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/acp"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

// X: @involvements — agy-acp on Windows: node-pty's ConPTY could not find a
// bare "agy" and the turn ended in a bare "Internal error: File not found: ".
func TestAgyAcpMissingCliHint(t *testing.T) {
	raw := &acp.RequestError{Code: -32603, Message: "Internal error", Data: jsjson.Obj("details", "File not found: ")}
	got := WithAgyAcpHint(raw, "agy-acp")
	var re *acp.RequestError
	if !errors.As(got, &re) || re.Code != -32603 {
		t.Fatal("keeps the JSON-RPC error:", got)
	}
	lines := strings.Split(re.Detail(), "\n")
	if lines[0] != "Internal error: File not found:" || !strings.Contains(lines[1], "could not find the Antigravity CLI (agy.exe)") || !strings.Contains(lines[1], "AGY_BIN") {
		t.Fatalf("%q", re.Detail())
	}
	if h := AgyAcpMissingCliHint(`C:\Users\me\AppData\Roaming\npm\agy-acp.cmd`, `Internal error: File not found: C:\tools\agy.exe`); !strings.Contains(h, `at "C:\tools\agy.exe"`) {
		t.Fatal(h)
	}
	if got := WithAgyAcpHint(raw, "agy"); got != raw {
		t.Fatal("native agy acp untouched:", got)
	}
	if got := WithAgyAcpHint(raw, ""); got.(*acp.RequestError).Detail() != "Internal error: File not found: " {
		t.Fatal(got)
	}
	if AgyAcpMissingCliHint("agy-acp", "Internal error: rate limited") != "" {
		t.Fatal("unrelated message")
	}
	plain := errors.New("spawn failed: File not found: ")
	if got := WithAgyAcpHint(plain, "agy-acp"); !errors.Is(got, plain) || !strings.HasPrefix(got.Error(), "spawn failed: File not found:\nThe agy-acp adapter") {
		t.Fatal(got)
	}
}
