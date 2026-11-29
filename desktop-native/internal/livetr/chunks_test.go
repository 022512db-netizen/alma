package livetr

import (
	"encoding/json"
	"os"
	"testing"
)

func TestGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/live-translate-chunks.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name      string `json:"name"`
		Streaming bool   `json:"streaming"`
		Source    string `json:"source"`
		Blocks    []struct {
			Text      string `json:"text"`
			Done      bool   `json:"done"`
			Translate bool   `json:"translate"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range cases {
		got := Blocks(c.Source, c.Streaming)
		if len(got) != len(c.Blocks) {
			t.Errorf("%s: %d blocks, want %d: %+v", c.Name, len(got), len(c.Blocks), got)
			continue
		}
		for i, w := range c.Blocks {
			g := got[i]
			if g.Text != w.Text || g.Done != w.Done || g.Translate != w.Translate {
				t.Errorf("%s[%d]: got %+v, want %+v", c.Name, i, g, w)
			}
		}
	}
}

func TestRule(t *testing.T) {
	for s, want := range map[string]bool{"---": true, " * * *": true, "___ ": true, "-- ": false, "-*-": false, "    ---": false, "- item": false} {
		if isRule(s) != want {
			t.Errorf("isRule(%q) = %v", s, !want)
		}
	}
}
