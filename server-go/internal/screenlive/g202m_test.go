package screenlive

import (
	"context"
	"testing"
)

// G202m: the portal asks at the desk before it shares the screen; the
// phone is told to approve it there.
func TestG202mAskingAtTheDesk(t *testing.T) {
	f := &fakeOwn{}
	r := linuxRig(t, f)
	r.hub.d.OpenOwn = func(ctx context.Context) (*OwnScreen, string) {
		AskingFrom(ctx)()
		return nil, "The request to share the screen was declined"
	}
	r.hub.Open(r.conn, Options{})
	settle(t, "asked", func() bool {
		for _, st := range r.conn.sent("status") {
			if st.Val("error") == askingMessage && st.Val("bound") == false {
				return true
			}
		}
		return false
	})
	AskingFrom(context.Background())() // outside a session: nothing
}
