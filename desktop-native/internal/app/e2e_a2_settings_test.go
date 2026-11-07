//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EA2Settings checks the a2 feature fixes against a real server:
// the theme tile saves at once, a person's unknown frontmatter keys
// survive a native save, and the Team / Prompts pages refetch on re-entry.
func TestE2EA2Settings(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	a2NoAlert = true
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.SettingsView, 980, 740)
	a.Connect(base)
	defer a.Close()
	p.until(t, "settings", 20*time.Second, tt, func() bool { return a.settingsTree != nil })
	step := func() {
		select {
		case fn := <-p.ch:
			fn()
		default:
		}
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
		time.Sleep(2 * time.Millisecond)
	}
	settle := func(d time.Duration) {
		end := time.Now().Add(d)
		for i := time.Duration(0); i < d || time.Now().Before(end); i += 8 * time.Millisecond {
			step()
		}
	}
	tab := func(id string) {
		a.sw.tab = id
		settle(800 * time.Millisecond)
	}
	serverTheme := func() string {
		resp, err := http.Get(base + "/api/settings")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var s struct {
			General struct {
				Theme string `json:"theme"`
			} `json:"general"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&s)
		return s.General.Theme
	}

	// 1. ThemeSettings' setTheme persists without the Save bar.
	tab("ui")
	r, ok := tt.Find("Dark")
	if !ok {
		t.Fatal("no Dark tile")
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	settle(800 * time.Millisecond)
	if got := serverTheme(); got != "dark" {
		t.Errorf("server theme after the tile = %q, want dark", got)
	}

	// 2. People: a native save keeps frontmatter keys it does not model.
	put := func(body string) {
		req, _ := http.NewRequest("PUT", base+"/api/people/Bob", bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	put(`{"content":"hi","frontmatter":{"telegram_id":"t1","nickname":"Bobby"}}`)
	ctx := context.Background()
	ps, err := a.client.People(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var bob *api.PersonProfile
	for i := range ps {
		if ps[i].Name == "Bob" {
			bob = &ps[i]
		}
	}
	if bob == nil {
		t.Fatalf("no Bob in %v", ps)
	}
	fm := bob.Frontmatter
	fm.DiscordID = "d1"
	if err := a.client.SavePerson(ctx, "Bob", bob.Content, fm); err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(base + "/api/people")
	if err != nil {
		t.Fatal(err)
	}
	var raw []struct {
		Name        string         `json:"name"`
		Frontmatter map[string]any `json:"frontmatter"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&raw)
	resp.Body.Close()
	for _, x := range raw {
		if x.Name == "Bob" && (x.Frontmatter["nickname"] != "Bobby" || x.Frontmatter["discord_id"] != "d1" || x.Frontmatter["telegram_id"] != "t1") {
			t.Errorf("Bob's frontmatter after a native save = %v", x.Frontmatter)
		}
	}

	// 3. Team: the SWR-backed sections revalidate on re-entry (a solo
	// profile neither hosts nor joins, so only the flags are checked) and
	// the forms start over.
	tab("team")
	st := pageState[teamState](&a.sw, "team")
	st.peopleLoaded, st.policyLoaded, st.channelsSet = true, true, true
	st.inviteName, st.port = "draft", "1234"
	tab("general")
	tab("team")
	if st.peopleLoaded || st.policyLoaded || st.channelsSet {
		t.Errorf("team loaders not re-armed: people=%v policy=%v channels=%v", st.peopleLoaded, st.policyLoaded, st.channelsSet)
	}
	if st.inviteName != "" || st.port != "" {
		t.Errorf("team drafts kept across re-entry: %q %q", st.inviteName, st.port)
	}

	// 4. Agents: the model list is asked again on re-entry.
	tab("agents")
	ag := pageState[agState](&a.sw, "agents")
	settle(400 * time.Millisecond)
	if !ag.modelsAsked {
		t.Fatal("agents never asked for models")
	}
	ag.models = []chModelOpt{{}, {}, {}} // a sentinel the refetch replaces
	tab("general")
	tab("agents")
	if !ag.modelsAsked || len(ag.models) == 3 {
		t.Error("agents did not refetch models on re-entry")
	}
}
