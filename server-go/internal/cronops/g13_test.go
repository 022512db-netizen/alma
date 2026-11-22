package cronops

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G13a: deliver with platform discord goes to Ops.Discord with the target
// and text as given; Node answers what Go cannot (no sender, a target or
// text that is not a string, the sender's defer), and Node's errors come
// back as they are.
func TestDeliverDiscord(t *testing.T) {
	deferErr := errors.New("defer here")
	var got []string
	o := &Ops{DiscordDefer: deferErr}
	o.Discord = func(_ context.Context, ch, text string) error {
		got = append(got, ch+"|"+text)
		switch ch {
		case "799":
			return fmt.Errorf("sendMessage returned null for channel %s", ch)
		case "proxy":
			return fmt.Errorf("wrapped: %w", deferErr)
		}
		return nil
	}
	run := func(body string) (string, bool, error) {
		out, handled, err := o.Handle("deliver", parse(t, body).(*jsonx.Object))
		if out == nil {
			return "", handled, err
		}
		return jsonx.MarshalString(out), handled, err
	}
	if out, handled, err := run(`{"platform":"discord","target":"700","text":"hi"}`); !handled || err != nil || out != `{}` {
		t.Fatalf("ok: %q %v %v", out, handled, err)
	}
	if _, handled, err := run(`{"platform":"discord","target":"799","text":"hi"}`); !handled || err == nil || err.Error() != "sendMessage returned null for channel 799" {
		t.Fatalf("null: %v %v", handled, err)
	}
	for _, body := range []string{
		`{"platform":"discord","target":700,"text":"hi"}`,
		`{"platform":"discord","target":"700","text":null}`,
		`{"platform":"discord","target":"proxy","text":"hi"}`,
		`{"platform":"weixin","target":"u","text":"hi"}`,
	} {
		if _, handled, err := run(body); handled || err != nil {
			t.Fatalf("%s: handled=%v err=%v, want Node's", body, handled, err)
		}
	}
	if want := "700|hi 799|hi proxy|hi"; fmt.Sprint(got) != "["+want+"]" {
		t.Fatalf("sends %v, want [%s]", got, want)
	}
	o.Discord = nil
	if _, handled, _ := run(`{"platform":"discord","target":"700","text":"hi"}`); handled {
		t.Fatal("no sender: Go answered")
	}
}
