package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestG205IabRTCPage(t *testing.T) {
	r := router.New("")
	registerIabRTCPage(r)
	for _, target := range []string{"/iab-rtc-bridge", "/iab-rtc-bridge?token=abc", "/IAB-RTC-BRIDGE/?token="} {
		w, err := routetest.Do(t, r, "GET", target, "")
		if err != nil || w.Code != 403 || w.Body.Len() != 0 ||
			w.Header().Get("Content-Length") != "0" || w.Header().Get("X-Powered-By") != "Express" || w.Header().Get("Content-Type") != "" {
			t.Fatalf("%s: %v %d %q %v", target, err, w.Code, w.Body, w.Header())
		}
	}
	t.Setenv("ALMA_NODE_IAB_RTC_PAGE", "1")
	off := router.New("")
	registerIabRTCPage(off)
	if off.Lookup(httptest.NewRequest("GET", "/iab-rtc-bridge", nil)) != nil {
		t.Fatal("kill switch kept the route")
	}
	s := &Server{}
	if s.iabRTCSocket(httptest.NewRecorder(), httptest.NewRequest("GET", "/ws/iab-rtc-bridge", nil)) {
		t.Fatal("kill switch kept the socket")
	}
}

func TestG205IabRTCSocketRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(refuseIabRTCSocket))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/iab-rtc-bridge?token=x", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = conn.Read(ctx)
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != 4403 || ce.Reason != "bad bridge token" {
		t.Fatalf("read: %v", err)
	}
}

func TestG205IabRTCSocketOtherPaths(t *testing.T) {
	s := &Server{}
	for _, p := range []string{"/ws/iab-rtc-bridgex", "/ws/iab-native-host", "/iab-rtc-bridge"} {
		if s.iabRTCSocket(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil)) {
			t.Fatalf("%s taken", p)
		}
	}
}
