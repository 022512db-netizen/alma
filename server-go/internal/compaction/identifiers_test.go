package compaction

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// TestIdentifierCases runs the cases electron/compaction-identifiers.test.ts
// runs.
func TestIdentifierCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/identifier_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name      string       `json:"name"`
		Text      string       `json:"text"`
		Max       int          `json:"max"`
		Want      []Identifier `json:"want"`
		Checklist *string      `json:"checklist"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		max := c.Max
		if max == 0 {
			max = MaxIdentifiers
		}
		got := ExtractIdentifiers(c.Text, max)
		if len(got) == 0 && len(c.Want) == 0 {
			got = c.Want
		}
		if !reflect.DeepEqual(got, c.Want) {
			t.Errorf("%s:\n got %#v\nwant %#v", c.Name, got, c.Want)
		}
		if c.Checklist != nil && IdentifierChecklist(c.Text) != *c.Checklist {
			t.Errorf("%s: checklist\n got %q\nwant %q", c.Name, IdentifierChecklist(c.Text), *c.Checklist)
		}
	}
}

// TestRequestEndsWithIdentifiers: both requests end with the checklist of
// the transcript they carry.
func TestRequestEndsWithIdentifiers(t *testing.T) {
	transcript := "ASSISTANT:\nworktree `~/dev/wt/alma-x`"
	want := IdentifierChecklist(transcript)
	if want == "" {
		t.Fatal("no checklist")
	}
	for _, prev := range []string{"", "## Active work\nNone"} {
		r, ok := SummarizationRequest(transcript, prev)
		if !ok || !strings.HasSuffix(r.Prompt, want) || strings.Contains(r.Prompt, identifiersSlot) {
			t.Errorf("previous %q: prompt does not end with the checklist:\n%s", prev, r.Prompt)
		}
	}
	if r, _ := SummarizationRequest("USER:\nhi", ""); strings.Contains(r.Prompt, "<identifiers>") {
		t.Errorf("checklist without identifiers:\n%s", r.Prompt)
	}
}
