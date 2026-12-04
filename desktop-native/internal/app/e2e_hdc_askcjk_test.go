//go:build e2e

package app

// The 2026-12-04 report ("还是这个重大bug不弹出选项卡"): Claude Code waits on
// an AskUserQuestion whose question is long CJK text, and the banner over
// the composer said only "Waiting for you", with no choices to pick.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const hdcAskCJKQuestion = "是哪台手机卡？“开始卡、后来变好”是哪种：每次打开 App 的前几秒/几十秒卡，还是装完或更新后的头几个小时到一天都卡？"

func hdcAskCJKPending(fx *hdcFixture) {
	opt := func(l, d string) any { return map[string]any{"label": l, "description": d} }
	items := []any{
		map[string]any{"id": "u1", "kind": "user", "text": "为什么 Alma 的手机端卡卡的呀？刚开始会很卡，然后慢慢地会变好。为啥呢？", "time": "2026-12-04T08:10:00Z"},
		map[string]any{"id": "a1", "kind": "assistant", "text": "先看了 Android。", "time": "2026-12-04T08:11:00Z"},
		map[string]any{"id": "t1", "kind": "tool", "time": "2026-12-04T08:12:00Z", "tool": map[string]any{
			"id": "t1", "name": "AskUserQuestion", "summary": "", "done": false, "hasResult": false,
			"input": map[string]any{"questions": []any{map[string]any{
				"question": hdcAskCJKQuestion, "header": "现象", "multiSelect": false,
				"options": []any{
					opt("Android，更新后卡一阵", "装完或更新后头几小时到一天都卡，之后才顺。我查到的原因基本就是这个"),
					opt("Android，每次打开前几秒卡", "每次冷启动后刚开始卡，几秒到几十秒后变顺"),
					opt("iPhone/iPad，每次打开前几秒卡", "iOS 冷启动后刚开始卡，之后变顺"),
					opt("两端都这样", "iOS 和 Android 都是开始卡、后来顺"),
				}}}}}},
	}
	var chat map[string]any
	json.Unmarshal(fx.Chats["p2"], &chat)
	chat["page"] = map[string]any{"start": 0, "end": len(items), "items": items}
	fx.Chats["p2"], _ = json.Marshal(chat)
}

func TestE2EHdcAskCJK(t *testing.T) {
	for _, name := range []string{"cjk-56x47.ansi", "cjk-200x120.ansi", "cjk-56x47-core.ansi"} {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("..", "herdr", "testdata", "ask-screens", name))
			if err != nil {
				t.Fatal(err)
			}
			e := hdcPromptSetupWith(t, string(b), hdcAskCJKPending)
			tt := e.tt
			e.until(t, "the transcript", func() bool { return tt.HasText("先看了 Android。") })
			e.until(t, "the banner's choices", func() bool {
				return tt.HasText("iPhone/iPad，每次打开前几秒卡") && tt.HasText("Chat about this")
			})
			shot(t, tt, "hdc-askcjk-"+name)
		})
	}
}

// hdcPromptSetupWith is hdcPromptSetup with more of the fixture changed.
func hdcPromptSetupWith(t *testing.T, screen string, more func(*hdcFixture)) *hdcE2E {
	t.Helper()
	hdcE2EFixture = func(fx *hdcFixture) {
		fx.Screens["p2"] = screen
		for i := range fx.Snapshot.Panes {
			if fx.Snapshot.Panes[i].PaneID == "p2" {
				fx.Snapshot.Panes[i].Status = "blocked"
			}
		}
		more(fx)
	}
	hdcE2ESnapshot = func(s string) string {
		s = strings.ReplaceAll(s, `"agent_status": "idle"`, `"agent_status": "blocked"`)
		return strings.ReplaceAll(s, `"agent_status":"idle"`, `"agent_status":"blocked"`)
	}
	t.Cleanup(func() { hdcE2EFixture, hdcE2ESnapshot = nil, nil })
	e := hdcE2ESetup(t, true)
	e.cur = "p2"
	e.tt.Frame()
	return e
}

// The screen can't be read (a read that hangs, or a screen with no
// question on it yet): the choices come from the transcript's call.
func TestE2EHdcAskFromCall(t *testing.T) {
	for _, mode := range []string{"stalled", "blank"} {
		t.Run(mode, func(t *testing.T) {
			release := make(chan struct{})
			if mode == "stalled" {
				hdcE2ERPC = func(method string, params map[string]any) {
					if method == "pane.read" {
						// Past the banner's 4 s bound, and not for ever:
						// the fake server waits on its handlers to close.
						select {
						case <-release:
						case <-time.After(6 * time.Second):
						}
					}
				}
			}
			t.Cleanup(func() { close(release); hdcE2ERPC = nil })
			e := hdcPromptSetupWith(t, "$ claude\n\n", hdcAskCJKPending)
			tt := e.tt
			e.until(t, "the transcript", func() bool { return tt.HasText("先看了 Android。") })
			e.until(t, "the banner's choices", func() bool {
				return tt.HasText("iPhone/iPad，每次打开前几秒卡") && tt.HasText("两端都这样")
			})
			shot(t, tt, "hdc-askfromcall-"+mode)
		})
	}
}
