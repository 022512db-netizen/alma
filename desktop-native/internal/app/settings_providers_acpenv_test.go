package app

import (
	"reflect"
	"testing"
)

func TestProvParseEnv(t *testing.T) {
	got := provParseEnv("# work account\nCLAUDE_CONFIG_DIR=~/.claude-work\n\nexport CLAUDE_CODE_EXECUTABLE=\"/usr/local/bin/claude233\"\nBAD-NAME=x\n1X=y\nnoequals\nEMPTY=\n")
	want := map[string]string{"CLAUDE_CONFIG_DIR": "~/.claude-work", "CLAUDE_CODE_EXECUTABLE": "/usr/local/bin/claude233", "EMPTY": ""}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if s := provEnvText(want); s != "CLAUDE_CODE_EXECUTABLE=/usr/local/bin/claude233\nCLAUDE_CONFIG_DIR=~/.claude-work\nEMPTY=" {
		t.Fatalf("text %q", s)
	}
}
