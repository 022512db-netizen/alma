package remoteacp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchQuota(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/quota" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"groups": [
				{
					"name": "Gemini Models",
					"buckets": [
						{"window": "5h", "remaining_pct": 87.5, "reset_time": "2026-12-25T15:00:00Z"},
						{"window": "weekly", "remaining_pct": 120, "reset_time": "2026-12-31T00:00:00Z"}
					]
				},
				{
					"name": "Claude and GPT models",
					"buckets": [
						{"window": "5h", "remaining_pct": -5, "reset_time": ""}
					]
				}
			]
		}`))
	}))
	defer srv.Close()

	windows, err := FetchQuota(context.Background(), srv.URL+"/", "test-token")
	if err != nil {
		t.Fatalf("FetchQuota error: %v", err)
	}
	if len(windows) != 3 {
		t.Fatalf("len(windows) = %d, want 3", len(windows))
	}
	if windows[0] != (QuotaWindow{Group: "Gemini Models", Window: "fiveHour", Remaining: 87.5, ResetsAt: "2026-12-25T15:00:00Z"}) {
		t.Fatalf("unexpected window[0]: %+v", windows[0])
	}
	if windows[1] != (QuotaWindow{Group: "Gemini Models", Window: "weekly", Remaining: 100, ResetsAt: "2026-12-31T00:00:00Z"}) {
		t.Fatalf("unexpected window[1]: %+v", windows[1])
	}
	if windows[2] != (QuotaWindow{Group: "Claude and GPT models", Window: "fiveHour", Remaining: 0, ResetsAt: ""}) {
		t.Fatalf("unexpected window[2]: %+v", windows[2])
	}

	if _, err := FetchQuota(context.Background(), srv.URL, "wrong-token"); err == nil {
		t.Fatal("expected HTTP 401 error")
	}
}
