package herdr

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The screens in testdata/agy-screens are agy's (see its README); every
// client reads them the same way.

func agyScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "agy-screens", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// X: @Orz_C, 2026-12-08: idle agy's answer ended in "1. … 2. …", herdr
// called the pane blocked, and the phone showed the two items as choices to
// pick.
func TestParsePromptAgyIdleNumberedList(t *testing.T) {
	for _, name := range []string{"report-2026-12-08-idle-list.txt", "idle-list.txt"} {
		s := agyScreen(t, name)
		if p := ParsePrompt(s); p != nil {
			t.Errorf("%s: read a prompt %q %+v, want none", name, derefStr(p.Question), p.Options)
		}
		if !InputBoxShows(s) {
			t.Errorf("%s: input box not seen", name)
		}
		if ScreenDialog(s) {
			t.Errorf("%s: read as a dialog", name)
		}
	}
}

func TestParsePromptAgyApprovalAndQuestion(t *testing.T) {
	p := ParsePrompt(agyScreen(t, "approval.txt"))
	if p == nil || derefStr(p.Question) != "Run this command?" || len(p.Options) != 4 || p.Cursor != 0 || p.Options[3].Label != "No, cancel" {
		t.Fatalf("approval: %+v", p)
	}
	q := ParsePrompt(agyScreen(t, "question.txt"))
	if q == nil || derefStr(q.Question) != "Question 1/1: Do you prefer red or blue?" || len(q.Options) != 3 || q.Cursor != 0 || q.Options[2].Label != "Write-in..." {
		t.Fatalf("question: %+v", q)
	}
	for _, name := range []string{"approval.txt", "question.txt"} {
		if InputBoxShows(agyScreen(t, name)) {
			t.Errorf("%s: input box seen in the dialog's place", name)
		}
	}
}

func TestParsePromptListAboveInputBox(t *testing.T) {
	// A message sent as a list sits under a rule with a ">" before it, like a cursor.
	sent := "> 1. fix the build\n  2. ship it\n\n● Done.\n\n────────────────────\n> \n────────────────────\n? for shortcuts\n"
	if p := ParsePrompt(sent); p != nil {
		t.Errorf("sent list read as a prompt: %+v", p.Options)
	}
	prose := "Steps:\n1. Build\n2. Test\n\nBoth pass on CI.\n› Write tests for @filename\n  ⏎ send\n"
	if p := ParsePrompt(prose); p != nil {
		t.Errorf("prose list read as a prompt: %+v", p.Options)
	}
	// At the bottom of the screen, where the input box was, it stands.
	if p := ParsePrompt("Pick one:\n1. Build\n2. Test\n"); p == nil || len(p.Options) != 2 {
		t.Errorf("bottom list: %+v", p)
	}
	if p := ParsePrompt("Pick one:\n1. Build\n2. Test\n\nNote.\nEnter to select · Esc to cancel\n"); p == nil || len(p.Options) != 2 {
		t.Errorf("keyed list: %+v", p)
	}
}

func derefStr(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

// Discord: BigXiaXia, 2026-12-10: agy's multiple choice ticks a box with
// Space; Enter answers the question. A pick sent Enter, so the question went
// by with nothing ticked.
func TestParsePromptAgyMultipleChoice(t *testing.T) {
	p := ParsePrompt(agyScreen(t, "multi-question.txt"))
	if p == nil || derefStr(p.Question) != "Question 1/2: Which fruits do you like?" || len(p.Options) != 4 || p.Cursor != 0 {
		t.Fatalf("multi-question: %+v", p)
	}
	if p.Options[0].Checked == nil || *p.Options[0].Checked || p.Options[3].Checked != nil {
		t.Errorf("boxes: %+v", p.Options)
	}
	if !p.SpaceToggles || p.ToggleKey() != "space" || !p.SubmitsByEnter() {
		t.Errorf("keys: space toggles %v, submits by Enter %v", p.SpaceToggles, p.SubmitsByEnter())
	}
	if derefStr(p.Hints) != "↑/↓ Navigate · → Next · space Toggle · enter Submit · esc Skip" {
		t.Errorf("hints %q", derefStr(p.Hints))
	}
	q := ParsePrompt(agyScreen(t, "question.txt"))
	if q == nil || q.SpaceToggles || q.ToggleKey() != "enter" || q.SubmitsByEnter() {
		t.Errorf("single choice: %+v", q)
	}
}

// X: @_Orion0o, 2026-12-10: a subagent's call waits on agy's approval panel
// over the input box. The box under it read as no question up, so the chat
// showed the turn finished, and a message sent met herdr-core's "is blocked
// (permission)".
func TestParsePromptAgySubagentApproval(t *testing.T) {
	s := agyScreen(t, "subagent-approval.txt")
	if InputBoxShows(s) {
		t.Error("input box taken for no question up")
	}
	if !ScreenDialog(s) {
		t.Error("approval panel not read as a dialog")
	}
	p := ParsePrompt(s)
	if p == nil || derefStr(p.Question) != "self needs approval for Bash" || len(p.Options) != 2 || p.Cursor != -1 {
		t.Fatalf("approval: %+v", p)
	}
	if p.Context == nil || p.Context.Title != "Bash" || derefStr(p.Context.Command) != "touch s5.txt" {
		t.Errorf("context: %+v", p.Context)
	}
	yes, no := p.OptionKeys("1"), p.OptionKeys("2")
	if len(yes) != 1 || yes[0][0] != "ctrl+k" || len(no) != 3 || no[0][0] != "alt+j" || no[1][0] != "2" || no[2][0] != "esc" {
		t.Errorf("keys: yes %v, no %v", yes, no)
	}
	// Without the subagents' list under the input box, too.
	bare := strings.Replace(s, "  ● Agent(self: S5 Shell Runner)  Blocked · Bash · 6s\n", "", 1)
	if InputBoxShows(bare) || ParsePrompt(bare) == nil {
		t.Error("panel over a bare input box not read")
	}
	// The panel's words in a reply, not over the input box, ask nothing.
	quoted := "┃ ctrl+k approve · alt+j manage\nthat is what it said.\n────────────────────\n> \n────────────────────\n? for shortcuts\n"
	if p := ParsePrompt(quoted); p != nil {
		t.Errorf("quoted panel read as a prompt: %+v", p)
	}
	if !InputBoxShows(quoted) {
		t.Error("quoted panel hid the input box")
	}
}

func TestParsePromptAgyFilePermission(t *testing.T) {
	s := agyScreen(t, "file-permission.txt")
	p := ParsePrompt(s)
	if p == nil || derefStr(p.Question) != "Allow creation of this file?" || len(p.Options) != 3 || p.Cursor != 0 || p.Options[2].Label != "No, deny creation" || p.Options[0].Keys != nil {
		t.Fatalf("file permission: %+v", p)
	}
	if InputBoxShows(s) {
		t.Error("input box seen in the dialog's place")
	}
}

func TestAgentBlocked(t *testing.T) {
	for _, err := range []error{
		&ChatAgentError{Msg: "t13 is blocked (permission)", Code: "agent_blocked"},
		&ChatAgentError{Msg: "The agent is waiting on a choice: answer the question on screen first.", Code: "agent_blocked"},
		&ChatAgentError{Msg: "t13 is blocked (permission)"},
		fmt.Errorf("send: %w", &ChatAgentError{Msg: "w1:t2 is blocked (auth)", Code: "blocked"}),
	} {
		if !AgentBlocked(err) {
			t.Errorf("%v: not read as blocked", err)
		}
	}
	for _, err := range []error{nil, errors.New("t13 is blocked (permission)"), &ChatAgentError{Msg: "The computer answered with HTTP 500."}} {
		if AgentBlocked(err) {
			t.Errorf("%v: read as blocked", err)
		}
	}
}
