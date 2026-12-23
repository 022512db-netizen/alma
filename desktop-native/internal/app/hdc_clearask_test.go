package app

import "testing"

// "… is waiting for you to confirm an action" goes once the agent has its
// answer; it stayed in red over the box until the next send (Discord:
// xiaoyumuxi).
func TestHdcClearAsk(t *testing.T) {
	const said = "Claude is waiting for you"
	for _, c := range []struct {
		name     string
		at       string   // the pane's status when herdr refused the message
		then     []string // and what it reads as afterwards
		err      string   // what the box says by then ("" = said)
		wantLeft bool
	}{
		{"still blocked", "blocked", []string{"blocked", "blocked"}, "", true},
		{"answered", "blocked", []string{"blocked", "working"}, "", false},
		{"the status lags behind the refusal", "working", []string{"working", "blocked", "blocked"}, "", true},
		{"and then it is answered", "working", []string{"working", "blocked", "working"}, "", false},
		{"never read as blocked", "working", []string{"idle"}, "", false},
		{"another error took its place", "blocked", []string{"working"}, "Upload failed", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := &hdcDraft{err: said, askErr: said, askStatus: c.at}
			if c.err != "" {
				d.err = c.err
			}
			for _, s := range c.then {
				d.clearAsk(s)
			}
			if left := d.err != ""; left != c.wantLeft {
				t.Fatalf("the line reads %q, want it left: %v", d.err, c.wantLeft)
			}
		})
	}
}
