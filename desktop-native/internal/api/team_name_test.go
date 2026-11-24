package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The team's own name (Discord: Lifesign): enable sends it only when the
// form has one to say, and a hosting team is renamed with its own call.
func TestTeamNameRequests(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(b))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := NewClient(srv.URL)
	ctx := context.Background()
	if err := c.TeamEnableHost(ctx, 0, "Org", "", nil); err != nil {
		t.Fatal(err)
	}
	team := "Night Shift"
	if err := c.TeamEnableHost(ctx, 4000, "Org", "", &team); err != nil {
		t.Fatal(err)
	}
	if err := c.TeamSetName(ctx, ""); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`POST /api/team/host/enable {"email":"","name":"Org"}`,
		`POST /api/team/host/enable {"email":"","name":"Org","port":4000,"teamName":"Night Shift"}`,
		`PUT /api/team/host/team-name {"teamName":""}`,
	}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		var a, b any
		_ = json.Unmarshal([]byte(got[i][indexBody(got[i]):]), &a)
		_ = json.Unmarshal([]byte(want[i][indexBody(want[i]):]), &b)
		ga, _ := json.Marshal(a)
		gb, _ := json.Marshal(b)
		if got[i][:indexBody(got[i])] != want[i][:indexBody(want[i])] || string(ga) != string(gb) {
			t.Errorf("request %d: %s, want %s", i, got[i], want[i])
		}
	}
	var s TeamStatus
	if err := json.Unmarshal([]byte(`{"mode":"host","host":{"name":"Org","teamName":"Crew"}}`), &s); err != nil || s.Host.TeamName != "Crew" {
		t.Fatalf("%+v %v", s.Host, err)
	}
}

func indexBody(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] == '{' {
			return i
		}
	}
	return len(s)
}
