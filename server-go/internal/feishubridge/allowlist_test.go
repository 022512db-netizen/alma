package feishubridge

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The allowlist (Discord: closedai777): with allowlistOnly on, only a
// direct message from a listed user and a group message in a listed group
// get through; with it off, everyone does.
func TestAllowlistAllows(t *testing.T) {
	on := parseObj(t, `{"allowlistOnly":true,"allowedUserIds":["ou_a"],"allowedChatIds":["oc_g"]}`)
	off := parseObj(t, `{"allowlistOnly":false,"allowedUserIds":[],"allowedChatIds":[]}`)
	for _, c := range []struct {
		brand      any
		group      bool
		chat, user string
		want       bool
	}{
		{nil, false, "oc_dm", "ou_x", true},
		{off, true, "oc_x", "ou_x", true},
		{on, false, "oc_dm", "ou_a", true},
		{on, false, "oc_dm", "ou_x", false},
		{on, false, "oc_g", "ou_x", false}, // a DM is gated by its user, not its chat
		{on, true, "oc_g", "ou_x", true},
		{on, true, "oc_x", "ou_a", false}, // a group is gated by its chat, not who writes
	} {
		if got := allowlistAllows(c.brand, c.group, c.chat, c.user); got != c.want {
			t.Errorf("allowlistAllows(group=%v chat=%s user=%s) = %v", c.group, c.chat, c.user, got)
		}
	}
}

// A turned-away message goes no further (nothing to Node) and its sender or group shows in the status, latest
// first, once each.
func TestAllowlistTurnsAway(t *testing.T) {
	f := &fakeRT{settings: `{"feishu":{"allowlistOnly":true,"allowedUserIds":["ou_a"],"allowedChatIds":["oc_g"]}}`}
	b := newTestBot(t, f)
	b.tr = newTransport(b)
	msg := func(id, chatType, chat, user, text string) *event {
		return &event{senderType: "user", openID: user, messageID: id, chatID: chat, chatType: chatType, hasChatType: true,
			messageType: "text", hasType: true, content: `{"text":"` + text + `"}`}
	}
	b.tr.handleMessageEvent(msg("om_1", "p2p", "oc_dm", "ou_x", "hello"))
	b.tr.handleMessageEvent(msg("om_2", "group", "oc_x", "ou_a", "@_user_1 hi all"))
	b.tr.handleMessageEvent(msg("om_3", "p2p", "oc_dm", "ou_x", "again"))
	if c := f.take(); len(c) != 0 {
		t.Errorf("calls for turned-away messages: %v", c)
	}
	bl, _ := b.tr.status().Val("blocked").([]any)
	var got []string
	for _, v := range bl {
		o, _ := jsonx.AsObject(v)
		got = append(got, str(o.Val("kind"))+" "+str(o.Val("id"))+" "+str(o.Val("preview")))
	}
	want := []string{"user ou_x again", "group oc_x hi all"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("blocked %q, want %q", got, want)
	}
}

// A group in noMentionChatIds is answered without an @ (Discord: immaculate_moose_46947).
func TestAnswersUnaddressed(t *testing.T) {
	brand := parseObj(t, `{"noMentionChatIds":["oc_free"]}`)
	if !answersUnaddressed(brand, "oc_free") || answersUnaddressed(brand, "oc_g") || answersUnaddressed(nil, "oc_free") {
		t.Fatal("noMentionChatIds")
	}
}
