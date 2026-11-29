//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtCrystalPassivePipeline drives 结晶's turn-end extractor end to end
// (B21): real turns on a thread, the tool model (the mock) answering the
// 称呼抽取器 prompt, a slotted seed picked up lexically, and a term that
// crosses the contour and nucleus gates on its second turn. Node, Go
// (ALMA_GO_CRYSTAL_URL: Go's extractor asks Node for the turns and the
// small text) and go-proxy share one golden.
func TestCtCrystalPassivePipeline(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	mcToolModel(t, c, model)

	// route: GET /api/crystal/config
	orig := c.get("/api/crystal/config").Want(200).Obj()["config"]
	t.Cleanup(func() { c.put("/api/crystal/config", orig) })
	gate := map[string]any{"count": 2, "turns": 2, "spread": 1}
	// route: PUT /api/crystal/config
	c.put("/api/crystal/config", map[string]any{"passiveEnabled": true, "semanticScanEnabled": false, "contour": gate, "nucleus": gate}).Want(200)

	// Keep a slot free for the seed.
	for _, s := range ctCrystalActive(t, c) {
		if len(ctCrystalActive(t, c)) < 3 {
			break
		}
		// route: POST /api/crystal/:id/slot
		c.post("/api/crystal/"+esc(str(dig(s, "id")))+"/slot", map[string]any{"slot": nil}).Want(200)
	}
	term := mcToken("ctterm")
	seedName := uniq("ct seed")
	// route: POST /api/crystal/seeds
	seed := ctCrystalSeed(t, c, map[string]any{"name": seedName})
	seedID := str(seed["id"])

	isClerk := mcBodyHas("称呼抽取器", term)
	llm.On(isClerk, mockllm.Reply{Text: "```json\n[\"" + strings.ToUpper(term[:1]) + term[1:] + "\", \"这个\", 3]\n```"})
	clerk := func() []string {
		var out []string
		for _, r := range llm.Requests() {
			if isClerk(&r) {
				out = append(out, string(r.Body))
			}
		}
		return out
	}

	th := ctThread(t, c, map[string]any{"model": model})
	tid := str(th["id"])
	ws := wsDial(t, "/ws/threads")
	var lines []string
	event := func(m map[string]any) string {
		d, _ := m["data"].(map[string]any)
		keep := map[string]any{}
		for k, v := range d {
			switch k {
			case "id":
				if v == seedID {
					v = "<seed>"
				} else {
					v = "<nucleus>"
				}
			case "name":
				if v == term {
					v = "<term>"
				}
			case "contourCount":
				v = "<n>" // other tests' contours count too
			}
			keep[k] = v
		}
		b, _ := json.Marshal(keep)
		return str(m["type"]) + " " + string(b)
	}

	// Turn 1: the seed's name (any case) attaches the turn to it; the term
	// is counted once, still latent.
	mark := generate(t, ws, tid, model, "talk about "+term+" and "+strings.ToUpper(seedName)+"\n```\n"+term+" in code\n```")
	turnEvents(t, ws, mark, tid)
	ev := ws.waitFor(mark, 15*time.Second, "crystal_material_added", func(m map[string]any) bool {
		return m["type"] == "crystal_material_added" && dig(m, "data", "id") == seedID
	})
	lines = append(lines, "turn 1: "+event(ev))
	eventually(t, 15*time.Second, "the clerk read turn 1", func() bool { return len(clerk()) == 1 })

	// Turn 2: the second sighting crosses both gates at once.
	mark = generate(t, ws, tid, model, "more on "+term+" please")
	turnEvents(t, ws, mark, tid)
	formed := ws.waitFor(mark, 15*time.Second, "crystal_nucleus_formed", func(m map[string]any) bool {
		return m["type"] == "crystal_nucleus_formed" && dig(m, "data", "name") == term
	})
	for _, m := range ws.since(mark) {
		switch m["type"] {
		case "crystal_contour_changed", "crystal_material_added", "crystal_nucleus_formed", "crystal_woken":
			if m["type"] == "crystal_contour_changed" || dig(m, "data", "id") == seedID || dig(m, "data", "name") == term || dig(m, "data", "id") == dig(formed, "data", "id") {
				lines = append(lines, "turn 2: "+event(m))
			}
		}
	}
	prompts := clerk()
	if len(prompts) != 2 {
		t.Fatalf("the clerk was asked %d times for this thread, want 2", len(prompts))
	}
	for _, p := range prompts {
		if strings.Contains(p, "in code") {
			t.Fatalf("the clerk saw fenced code: %q", p)
		}
	}

	// route: GET /api/crystal/:id
	nid := str(dig(formed, "data", "id"))
	got := c.get("/api/crystal/" + esc(nid)).Want(200).Obj()
	assertShape(t, "nucleus", got, obj{"origin": "nucleus", "stage": "candidate", "name": term, "term_id": "string", "slot": nil})
	raw, _ := json.MarshalIndent(got, "", "  ")
	s := string(raw)
	s = strings.ReplaceAll(s, nid, "<nucleus>")
	s = strings.ReplaceAll(s, seedID, "<seed>")
	s = strings.ReplaceAll(s, seedName, "<seed name>")
	s = strings.ReplaceAll(s, strings.ToUpper(seedName), "<SEED NAME>") // a material's preview quotes the turn
	s = strings.ReplaceAll(s, tid, "<thread>")
	s = strings.ReplaceAll(s, term, "<term>")
	s = strings.ReplaceAll(s, str(got["term_id"]), "<term_id>")
	s = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z`).ReplaceAllString(s, "<ts>")
	s = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`).ReplaceAllString(s, "<day>")
	s = regexp.MustCompile(`"id": \d+`).ReplaceAllString(s, `"id": <n>`)
	anchors := map[string]string{}
	s = regexp.MustCompile(`"anchorId": "[^"]+"`).ReplaceAllStringFunc(s, func(m string) string {
		if _, ok := anchors[m]; !ok {
			anchors[m] = `"anchorId": "<anchor` + string(rune('1'+len(anchors))) + `>"`
		}
		return anchors[m]
	})
	s = regexp.MustCompile(`\\"anchorId\\":\\"[^\\"]+\\"`).ReplaceAllString(s, `\"anchorId\":\"<anchor>\"`)
	lines = append(lines, "GET nucleus: "+s)

	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "crystal-b21.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", out)
		return
	}
	want, _ := os.ReadFile(golden)
	if out != string(want) {
		t.Fatalf("differs from %s; got:\n%s\nwant:\n%s", golden, out, want)
	}
}
