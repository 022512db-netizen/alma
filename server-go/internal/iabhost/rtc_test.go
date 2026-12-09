package iabhost

import (
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G199: Go's own WebRTC sessions on the native app's bridge.
func TestG199RTCBridge(t *testing.T) {
	r := newRig(t, jsonx.NewObject(), false)
	if r.hub.RTCAvailable() {
		t.Fatal("available with no host")
	}
	if _, err := r.hub.CreateRTC(RTCOptions{}, RTCHandlers{}); err != errNoBridge {
		t.Fatal(err)
	}
	host := r.dial(HostPath, false)
	want(t, read(t, host), `{"type":"welcome","version":1,"engine":"E"}`)
	write(t, host, `{"type":"rtc_bridge","m":{"t":"ready","codecs":["h264",3],"motion":true}}`)
	eventually(t, r.hub.RTCAvailable)
	if c := r.hub.RTCCodecs(); len(c) != 1 || c[0] != "h264" || !r.hub.RTCMotion() {
		t.Fatal(c)
	}
	// Ready still goes up to Node, whose sessions share the bridge.
	eventually(t, func() bool { return len(r.node.frames()) == 1 })
	want(t, r.node.frames()[0], `{"type":"rtc_bridge","m":{"t":"ready","codecs":["h264",3],"motion":true}}`)

	var mu sync.Mutex
	var got []string
	note := func(s string) {
		mu.Lock()
		got = append(got, s)
		mu.Unlock()
	}
	ice := jsonx.NewObject()
	ice.Set("urls", "stun:example.invalid")
	sess, err := r.hub.CreateRTC(RTCOptions{IceServers: []any{ice}, Width: 390, Height: 844, MaxBitrate: 8, StartBitrate: 3, MinBitrate: 1}, RTCHandlers{
		Offer: func(sdp string) { note("offer " + sdp) },
		Ice:   func(c any) { note("ice " + jsonx.MarshalString(c)) },
		State: func(s string) { note("state " + s) },
		Input: func(m string) { note("input " + m) },
		Stats: func(l *jsonx.Object) { note("stats " + jsonx.MarshalString(l)) },
	})
	if err != nil {
		t.Fatal(err)
	}
	id := sess.ID()
	want(t, read(t, host), `{"type":"rtc_bridge","m":{"t":"create","id":"`+id+`","iceServers":[{"urls":"stun:example.invalid"}],"relayOnly":false,"width":390,"height":844,"audio":false,"maxBitrate":8,"startBitrate":3,"minBitrate":1}}`)

	sess.SendFrame("AAAA", 390, 844)
	want(t, read(t, host), `{"type":"rtc_bridge","m":{"t":"frame","id":"`+id+`","data":"AAAA","width":390,"height":844}}`)
	sess.Answer("v=0")
	want(t, read(t, host), `{"type":"rtc_bridge","m":{"t":"answer","id":"`+id+`","sdp":"v=0"}}`)
	cand := jsonx.NewObject()
	cand.Set("candidate", "c")
	sess.AddIce(cand)
	want(t, read(t, host), `{"type":"rtc_bridge","m":{"t":"ice","id":"`+id+`","candidate":{"candidate":"c"}}}`)

	// What the bridge says about Go's session stays in Go.
	for _, m := range []string{
		`{"t":"offer","id":"ID","sdp":"o"}`,
		`{"t":"ice","id":"ID","candidate":{"c":1}}`,
		`{"t":"input","id":"ID","msg":"{\"type\":\"touch\"}"}`,
		`{"t":"stats","id":"ID","live":{"fps":30}}`,
		`{"t":"state","id":"ID","state":"connected"}`,
	} {
		write(t, host, `{"type":"rtc_bridge","m":`+strings.ReplaceAll(m, "ID", id)+`}`)
	}
	// One about another id is Node's.
	write(t, host, `{"type":"rtc_bridge","m":{"t":"offer","id":"node1","sdp":"n"}}`)
	eventually(t, func() bool { return len(r.node.frames()) == 2 })
	want(t, r.node.frames()[1], `{"type":"rtc_bridge","m":{"t":"offer","id":"node1","sdp":"n"}}`)
	mu.Lock()
	want(t, strings.Join(got, "|"), `offer o|ice {"c":1}|input {"type":"touch"}|stats {"fps":30}|state connected`)
	got = nil
	mu.Unlock()

	sess.Close()
	want(t, read(t, host), `{"type":"rtc_bridge","m":{"t":"close","id":"`+id+`"}}`)
	sess.Close() // once
	sess.SendFrame("BBBB", 1, 1)

	// The host going fails the sessions still open.
	sess2, err := r.hub.CreateRTC(RTCOptions{RelayOnly: true}, RTCHandlers{State: func(s string) { note("state2 " + s) }})
	if err != nil {
		t.Fatal(err)
	}
	want(t, read(t, host), `{"type":"rtc_bridge","m":{"t":"create","id":"`+sess2.ID()+`","iceServers":[],"relayOnly":true,"audio":false}}`)
	_ = host.Close(websocket.StatusNormalClosure, "")
	eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(got, "|") == "state2 failed"
	})
	eventually(t, func() bool { return !r.hub.RTCAvailable() })
	if _, err := r.hub.CreateRTC(RTCOptions{}, RTCHandlers{}); err != errNoBridge {
		t.Fatal(err)
	}
}
