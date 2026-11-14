package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestA1CanContinue(t *testing.T) {
	msg := func(role string) api.Message {
		m := api.Message{ID: role}
		m.Message.Role = role
		return m
	}
	ts := &threadState{data: &api.ThreadWithMessages{Messages: []api.Message{msg("user"), msg("assistant")}}}
	if !a1CanContinue(ts, false) {
		t.Error("a partial answer should offer Continue")
	}
	if a1CanContinue(ts, true) {
		t.Error("no Continue while generating")
	}
	ts.data.Messages = ts.data.Messages[:1]
	if a1CanContinue(ts, false) {
		t.Error("refused before any answer: nothing to continue")
	}
	if a1CanContinue(&threadState{}, false) {
		t.Error("no data")
	}
}
