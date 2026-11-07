//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EBpGenUI shoots the generative UI tool parts (pieChart, barChart,
// widgetRenderer) as the scratchpad's bpg/ref.mjs shoots Electron.
func TestE2EBpGenUI(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	req := func(method, path string, body any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		r, err := http.NewRequest(method, base+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	req("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})
	at := func(sec int) string {
		return time.Date(2026, 10, 30, 10, 0, 0, 0, time.UTC).Add(time.Duration(sec) * time.Second).Format("2006-01-02T15:04:05.000Z")
	}
	d := func(l string, v any) map[string]any { return map[string]any{"label": l, "value": v} }
	pie := map[string]any{"title": "Browser share", "description": "Desktop market share, 2026", "data": []any{
		d("Chrome", 65), d("Safari", 18), d("Edge", 9), d("Firefox", 6), d("Other", 2)}}
	bar := map[string]any{"title": "Monthly signups", "description": "New accounts per month", "data": []any{
		d("January", 120), d("February", 180), d("March", 150), d("April", 240), d("May", 210), d("Infrastructure", 300)}}
	const widgetHTML = `<style>.row{display:flex;gap:8px;align-items:center;margin-top:12px}.big{font-size:22px;font-weight:600}</style>
<div class="card"><h3>Counter</h3><p class="text-muted">Click the buttons to change the value.</p>
<div class="row"><button class="primary" id="inc">Increment</button><button id="rst">Reset</button><span class="badge">live</span><span class="big" id="v">0</span></div></div>
<svg width="320" height="60" viewBox="0 0 320 60" style="margin-top:12px"><g class="c-blue"><rect x="1" y="1" width="150" height="56" rx="8"/><text x="76" y="34" text-anchor="middle">Blue box</text></g><g class="c-teal"><rect x="168" y="1" width="150" height="56" rx="8"/><text x="243" y="34" text-anchor="middle">Teal box</text></g></svg>
<script>var n=0,v=document.getElementById('v');document.getElementById('inc').onclick=function(){v.textContent=++n};document.getElementById('rst').onclick=function(){n=0;v.textContent=n};</script>`
	widget := map[string]any{"title": "Counter widget", "description": "A tiny interactive counter rendered in a sandbox.", "html": widgetHTML}
	partialBar := map[string]any{"title": "Monthly signups", "description": "Still streaming", "data": []any{
		d("January", 120), d("February", 180), map[string]any{"label": "March"}}}
	tool := func(name, id string, input any, state string) map[string]any {
		p := map[string]any{"type": "tool-" + name, "toolCallId": id, "state": state, "input": input}
		if state == "output-available" {
			p["output"] = map[string]any{"success": true}
		}
		return p
	}
	thread := func(id, title, prompt string, parts ...any) map[string]any {
		ps := append(append([]any{map[string]any{"type": "step-start"}}, parts...), map[string]any{"type": "text", "text": "Here you go.", "state": "done"})
		return map[string]any{"id": id, "title": title, "model": "fake:fake-1", "metadata": map[string]any{"activePath": []any{id + "-1", id + "-2"}},
			"createdAt": at(0), "updatedAt": at(20), "messages": []any{
				map[string]any{"id": id + "-1", "role": "user", "parts": []any{map[string]any{"type": "text", "text": prompt}},
					"_parentId": nil, "_depth": 0, "_metadata": map[string]any{}, "_createdAt": at(10)},
				map[string]any{"id": id + "-2", "role": "assistant", "parts": ps,
					"_parentId": id + "-1", "_depth": 1, "_metadata": map[string]any{"model": "fake:fake-1"}, "_createdAt": at(20)},
			}}
	}
	const done = "output-available"
	req("POST", "/api/data/import", map[string]any{"data": map[string]any{"threads": []any{
		thread("bpg-pie", "Pie chart", "Show browser share as a pie", tool("pieChart", "call-pie", pie, done)),
		thread("bpg-bar", "Bar chart", "Plot monthly signups", tool("barChart", "call-bar", bar, done)),
		thread("bpg-widget", "Widget", "Make a counter", tool("widgetRenderer", "call-widget", widget, done)),
		thread("bpg-empty", "Empty charts", "Charts with no data",
			tool("pieChart", "call-pie-empty", map[string]any{"title": "Nothing yet", "description": "No rows", "data": []any{}}, done),
			tool("barChart", "call-bar-partial", partialBar, "input-streaming")),
	}}})

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect + models", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	settle := func(d time.Duration) {
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	enter := func(id string) {
		a.navigate(id)
		p.until(t, id, 10*time.Second, tt, func() bool {
			ts := a.states[id]
			return a.current == id && ts != nil && ts.data != nil
		})
		tt.Move(10, 400)
		settle(1500 * time.Millisecond)
	}

	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		name := func(s string) string { return scheme + "-" + s }
		a.sidebarShown = true

		enter("bpg-pie")
		if !tt.HasText("Browser share") || !tt.HasText("Chrome") {
			t.Fatal("the pie chart did not render")
		}
		shot(t, tt, name("g1-pie"))

		enter("bpg-bar")
		if !tt.HasText("Infrastru…") {
			t.Fatal("the bar chart's long label is not truncated")
		}
		shot(t, tt, name("g2-bar"))
		// The 4th bar (April, 240 of 300: 144 tall), above its label.
		if r, ok := tt.Find("April"); ok {
			tt.Move(r.X+r.W/2, r.Y-5-72)
			settle(300 * time.Millisecond)
			if !tt.HasText("240") {
				t.Error("hovering a bar shows no value tooltip")
			}
			shot(t, tt, name("g2b-bar-hover"))
			tt.Move(10, 400)
		} else {
			t.Error("no April label")
		}

		enter("bpg-widget")
		if !tt.HasText("Counter widget") {
			t.Fatal("the widget header did not render")
		}
		shot(t, tt, name("g3a-widget-loading"))
		settle(4500 * time.Millisecond) // past FORCE_SHOW_MS: no web view headless
		shot(t, tt, name("g3-widget"))

		enter("bpg-empty")
		if !tt.HasText("No data available") {
			t.Fatal("the empty chart state did not render")
		}
		shot(t, tt, name("g4-empty"))
		a.navigate("")
		settle(300 * time.Millisecond)
	}
}
