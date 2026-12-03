package acp

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

func resumeModel(t *testing.T, a *fakeAgent) *Model {
	t.Helper()
	return NewModel("", "", Settings{Command: "fake", Spawn: a.spawn(t), PersistSession: true, ResumeSessionID: "old"})
}

func TestResumeSessionPrefersResume(t *testing.T) {
	a := newFakeAgent()
	a.initResult = jsjson.Obj("protocolVersion", 1, "agentCapabilities", jsjson.Obj("loadSession", true,
		"sessionCapabilities", jsjson.Obj("resume", jsjson.NewObject())))
	m := resumeModel(t, a)
	defer m.ForceCleanup()
	if _, err := m.InitSession(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(a.methods(), ","); got != "initialize,session/resume" {
		t.Fatalf("methods %s", got)
	}
	if m.SessionID() != "old" || m.IsFreshSession() || !m.Resumed() {
		t.Fatalf("session %q fresh=%v resumed=%v", m.SessionID(), m.IsFreshSession(), m.Resumed())
	}
}

func TestResumeSessionLoadDropsReplay(t *testing.T) {
	a := newFakeAgent()
	a.onLoad = func(a *fakeAgent, method string, p *jsjson.Object) (any, error) {
		a.update("old", jsjson.Obj("sessionUpdate", "user_message_chunk", "content", jsjson.Obj("type", "text", "text", "hi")))
		a.update("old", jsjson.Obj("sessionUpdate", "agent_message_chunk", "content", jsjson.Obj("type", "text", "text", "hello")))
		a.update("old", jsjson.Obj("sessionUpdate", "tool_call", "toolCallId", "t1"))
		a.update("old", jsjson.Obj("sessionUpdate", "available_commands_update", "availableCommands", []any{}))
		return jsjson.Obj("models", jsjson.Obj("currentModelId", "opus")), nil
	}
	m := resumeModel(t, a)
	defer m.ForceCleanup()
	var mu sync.Mutex
	var seen []string
	m.SetSessionUpdateObserver(func(n *jsjson.Object) *jsjson.Object {
		u, _ := mustGet(n, "update").(*jsjson.Object)
		mu.Lock()
		seen = append(seen, u.GetString("sessionUpdate"))
		mu.Unlock()
		return n
	})
	if _, err := m.InitSession(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(a.methods(), ","); got != "initialize,session/load" {
		t.Fatalf("methods %s", got)
	}
	if m.SessionID() != "old" || m.IsFreshSession() || m.CurrentModelID() != "opus" {
		t.Fatalf("session %q fresh=%v model=%q", m.SessionID(), m.IsFreshSession(), m.CurrentModelID())
	}
	if p := a.params(MethodSessionLoad); p.GetString("sessionId") != "old" {
		t.Fatalf("load params %s", jsjson.MarshalString(p))
	}
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(seen, ","); got != "available_commands_update" {
		t.Fatalf("observer saw %s", got)
	}
}

func TestResumeSessionFallsBackToNew(t *testing.T) {
	t.Run("agent cannot load", func(t *testing.T) {
		a := newFakeAgent()
		a.initResult = jsjson.Obj("protocolVersion", 1, "agentCapabilities", jsjson.NewObject())
		m := resumeModel(t, a)
		defer m.ForceCleanup()
		if _, err := m.InitSession(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(a.methods(), ","); got != "initialize,session/new" {
			t.Fatalf("methods %s", got)
		}
		if m.SessionID() != "sess-1" || !m.IsFreshSession() || m.Resumed() {
			t.Fatal("not a fresh session")
		}
	})
	t.Run("load refused", func(t *testing.T) {
		a := newFakeAgent()
		a.onLoad = func(*fakeAgent, string, *jsjson.Object) (any, error) { return nil, errors.New("Session not found") }
		m := resumeModel(t, a)
		defer m.ForceCleanup()
		if _, err := m.InitSession(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(a.methods(), ","); got != "initialize,session/load,session/new" {
			t.Fatalf("methods %s", got)
		}
		if m.SessionID() != "sess-1" || !m.IsFreshSession() {
			t.Fatal("not a fresh session")
		}
	})
}
