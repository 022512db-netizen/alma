package jsonx

import (
	"encoding/json"
	"testing"
)

// An *Object inside a map or a struct goes through encoding/json; it must
// keep its fields and key order, not turn into {}.
func TestObjectThroughEncodingJSON(t *testing.T) {
	v, err := Parse([]byte(`{"id":"c1","name":"Morning <brief>","enabled":true,"n":2,"payload":{"botId":"fin"}}`))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := AsObject(v)
	var nilObj *Object
	got := string(Marshal(map[string]any{"routines": []any{o}, "none": nilObj}))
	want := `{"none":null,"routines":[{"id":"c1","name":"Morning <brief>","enabled":true,"n":2,"payload":{"botId":"fin"}}]}`
	if got != want {
		t.Fatalf("Marshal(map):\n got %s\nwant %s", got, want)
	}
	b, err := json.Marshal(struct {
		Job *Object `json:"job"`
	}{o})
	if err != nil {
		t.Fatal(err)
	}
	var back struct {
		Job struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		} `json:"job"`
	}
	if err := json.Unmarshal(b, &back); err != nil || back.Job.ID != "c1" || back.Job.Name != "Morning <brief>" || !back.Job.Enabled {
		t.Fatalf("json.Marshal(struct): %s (%v)", b, err)
	}
}
