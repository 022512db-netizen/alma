package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// G18d: the launch marker for Node and early serving follow the startup
// steps' outcome and the kill switch.
func TestMarkStartupDone(t *testing.T) {
	for _, tc := range []struct {
		name    string
		allDone bool
		env     string
		early   bool
	}{
		{"all done", true, "", true},
		{"a step left to Node", false, "", false},
		{"ready kill switch", true, "ALMA_NODE_GEN_READY", false},
		{"owner kill switch", true, "ALMA_NODE_GEN_OWNER", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.env != "" {
				t.Setenv(tc.env, "1")
			}
			dir := t.TempDir()
			marker := filepath.Join(dir, goStartupDoneFile)
			if err := os.WriteFile(marker, []byte("stale"), 0o600); err != nil {
				t.Fatal(err)
			}
			s := &Server{cfg: Config{DataDir: dir}}
			s.markStartupDone(tc.allDone)
			if s.early.Load() != tc.early {
				t.Fatalf("early = %v, want %v", s.early.Load(), tc.early)
			}
			_, err := os.Stat(marker)
			if (err == nil) != tc.early {
				t.Fatalf("marker present = %v, want %v", err == nil, tc.early)
			}
			if tc.early {
				ctx, cancel := context.WithCancel(context.Background())
				cancel() // goReady must not wait at all
				if err := s.goReady(ctx); err != nil {
					t.Fatalf("goReady = %v", err)
				}
			}
		})
	}
}

// Regression test (Discord: kenton): a request (such as GET /api/settings or
// POST /api/update/native-host) that enters goReady before markStartupDone
// sets s.early must unblock as soon as markStartupDone runs, rather than
// staying stuck inside lazy Child.WaitReady until the 30s 503 timeout.
func TestGoReadyUnblocksWhenEarlyTurnsOn(t *testing.T) {
	dir := t.TempDir()
	s := &Server{
		cfg:   Config{DataDir: dir},
		Child: nodechild.New(nodechild.Config{Lazy: true}),
	}
	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		done <- s.goReady(ctx)
	}()
	time.Sleep(40 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("goReady returned before markStartupDone: %v", err)
	default:
	}
	s.markStartupDone(true)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("goReady after markStartupDone = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("goReady remained deadlocked after markStartupDone")
	}
	if !s.Child.Idle() {
		t.Fatal("goReady woke the lazy Node child")
	}
}

// Regression test (Discord: kenton): GET /api/health must not advertise 200 OK
// between s.openDB() and markStartupDone(true) while startup steps are still
// running, and an in-flight GET /api/settings arriving in that window must
// complete with 200 OK as soon as early serving activates instead of 503.
func TestHealthAndSettingsDuringStartupSteps(t *testing.T) {
	for _, k := range []string{"ALMA_NODE_GEN_HEALTH", "ALMA_NODE_GEN_READY", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Setenv(k, "")
	}
	dir := t.TempDir()
	if _, err := schema.Migrate(context.Background(), filepath.Join(dir, store.DBFile)); err != nil {
		t.Fatalf("schema.Migrate: %v", err)
	}
	s := New(Config{
		DataDir: dir,
		Child:   nodechild.Config{Lazy: true},
	})
	t.Cleanup(func() {
		if db := s.DB(); db != nil {
			_ = db.Close()
		}
	})

	// Simulate the window after s.openDB() while runStartupSteps is still running.
	s.openDB()
	if s.DB() == nil {
		t.Fatal("expected DB to be open")
	}

	hw := httptest.NewRecorder()
	s.ServeHTTP(hw, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/health", nil))
	if hw.Code != http.StatusServiceUnavailable {
		t.Fatalf("/api/health before markStartupDone = %d %s, want 503", hw.Code, hw.Body.String())
	}

	// A GET /api/settings arriving during this window must wait briefly and
	// succeed with 200 as soon as markStartupDone enables early serving.
	settingsDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rw := httptest.NewRecorder()
		s.ServeHTTP(rw, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/settings", nil))
		settingsDone <- rw
	}()
	time.Sleep(40 * time.Millisecond)
	select {
	case rw := <-settingsDone:
		t.Fatalf("GET /api/settings returned before markStartupDone: %d %s", rw.Code, rw.Body.String())
	default:
	}

	s.markStartupDone(true)

	select {
	case rw := <-settingsDone:
		if rw.Code != http.StatusOK {
			t.Fatalf("GET /api/settings after markStartupDone = %d %s, want 200", rw.Code, rw.Body.String())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("GET /api/settings stayed blocked after markStartupDone")
	}

	hw2 := httptest.NewRecorder()
	s.ServeHTTP(hw2, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/health", nil))
	if hw2.Code != http.StatusOK {
		t.Fatalf("/api/health after markStartupDone = %d %s, want 200", hw2.Code, hw2.Body.String())
	}
	if !s.Child.Idle() {
		t.Fatal("settings/health woke the lazy Node child")
	}
}

// G18 continuity: if early serving stays off (e.g. a startup step left to Node),
// /api/health waits until Node has come up at least once, and then stays 200
// across a subsequent Node restart while the DB remains open.
func TestHealthStaysReadyAcrossNodeRestartAfterInitialBoot(t *testing.T) {
	for _, k := range []string{"ALMA_NODE_GEN_HEALTH", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Setenv(k, "")
	}
	dir := t.TempDir()
	if _, err := schema.Migrate(context.Background(), filepath.Join(dir, store.DBFile)); err != nil {
		t.Fatalf("schema.Migrate: %v", err)
	}
	s := New(Config{
		DataDir: dir,
		Child:   nodechild.Config{Lazy: true},
	})
	t.Cleanup(func() {
		if db := s.DB(); db != nil {
			_ = db.Close()
		}
	})
	s.openDB()
	// Before Node has ever come up (and early is false): still starting.
	hw := httptest.NewRecorder()
	s.ServeHTTP(hw, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/health", nil))
	if hw.Code != http.StatusServiceUnavailable {
		t.Fatalf("/api/health before initial Node ready = %d, want 503", hw.Code)
	}
	// Once Node has become ready at least once, a later restart (Child.Ready()==false)
	// still reports 200 OK while the DB is open.
	s.nodeReadyOnce.Store(true)
	hw2 := httptest.NewRecorder()
	s.ServeHTTP(hw2, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/health", nil))
	if hw2.Code != http.StatusOK {
		t.Fatalf("/api/health during Node restart after initial ready = %d, want 200", hw2.Code)
	}
}
