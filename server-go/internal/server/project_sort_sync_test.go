package server

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestProjectSortUIChanged(t *testing.T) {
	parse := func(s string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o
	}

	if projectSortUIChanged(parse(`{"ui":{"fontSize":13}}`), parse(`{"ui":{"fontSize":14}}`)) {
		t.Fatal("unrelated ui key change should not trigger settings_changed")
	}
	if !projectSortUIChanged(parse(`{"ui":{}}`), parse(`{"ui":{"projectThreadSort":"manual"}}`)) {
		t.Fatal("projectThreadSort change should trigger settings_changed")
	}
	if !projectSortUIChanged(parse(`{"ui":{"projectThreadOrder":{"p":["a","b"]}}}`), parse(`{"ui":{"projectThreadOrder":{"p":["b","a"]}}}`)) {
		t.Fatal("projectThreadOrder change should trigger settings_changed")
	}
	if !projectSortUIChanged(parse(`{"ui":{"projectSidebarOrder":["p1"]}}`), parse(`{"ui":{"projectSidebarOrder":["p2","p1"]}}`)) {
		t.Fatal("projectSidebarOrder change should trigger settings_changed")
	}
	if !projectSortUIChanged(parse(`{"ui":{}}`), parse(`{"ui":{"showLeadChildrenInUnread":true}}`)) {
		t.Fatal("showLeadChildrenInUnread change should trigger settings_changed")
	}
	if projectSortUIChanged(parse(`{"ui":{"showLeadChildrenInUnread":false}}`), parse(`{"ui":{"showLeadChildrenInUnread":false}}`)) {
		t.Fatal("unchanged showLeadChildrenInUnread should not trigger settings_changed")
	}
	if !projectSortUIChanged(parse(`{"ui":{}}`), parse(`{"ui":{"muteLeadChildNotifications":false}}`)) ||
		!projectSortUIChanged(parse(`{"ui":{}}`), parse(`{"ui":{"notifyLeadChildNeedsYou":false}}`)) {
		t.Fatal("a Lead child notification setting change should trigger settings_changed")
	}
	if projectSortUIChanged(parse(`{"ui":{"projectThreadSort":"recent"}}`), parse(`{"ui":{"projectThreadSort":"recent"}}`)) {
		t.Fatal("unchanged projectThreadSort should not trigger settings_changed")
	}
}
