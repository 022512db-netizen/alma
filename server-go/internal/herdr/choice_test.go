package herdr

import (
	"fmt"
	"testing"
)

func TestReadChoice(t *testing.T) {
	if c := ReadChoice("$ ls\nREADME.md"); c != nil {
		t.Fatalf("a shell asks: %+v", c)
	}
	c := ReadChoice(" ☐ Features\nWhich features should ship?\n❯ 1. [ ] Search\n  2. [✔] Sync\n  3. [ ] Type something\n  Submit")
	if c == nil || !c.Multi || c.Question != "Which features should ship?" {
		t.Fatalf("%+v", c)
	}
	want := "[{1 Search true false false} {2 Sync true true false} {3 Type something true false true}]"
	if got := fmt.Sprint(c.Options); got != want {
		t.Fatalf("options %s, want %s", got, want)
	}
	c = ReadChoice("Bash command\n\n  rm -rf build\n  Remove the build output\n\nDo you want to proceed?\n❯ 1. Yes\n  2. No, and tell Claude what to do differently (esc)")
	if c == nil || c.Multi || c.Question != "Do you want to proceed?" || len(c.Options) != 2 || c.Options[0].Label != "Yes" {
		t.Fatalf("%+v", c)
	}
	t.Logf("title %q detail %q code %q options %+v", c.Title, c.Detail, c.Code, c.Options)
}
