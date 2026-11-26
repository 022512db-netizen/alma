package activity

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func g23Obj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		t.Fatalf("not an object: %s", s)
	}
	return o
}

// mergeActivityRecorderSettings: partial spread over the section, string
// sensitive apps upgraded, nothing written for a change that changes
// nothing (or an empty partial with no section).
func TestMergeRecorderSettings(t *testing.T) {
	cases := []struct{ settings, partial, want string }{
		{`{"theme":"x"}`, `{}`, ``},
		{`{"theme":"x"}`, `{"jpegQuality":70}`, `{"theme":"x","activityRecorder":{"jpegQuality":70}}`},
		{`{"activityRecorder":{"jpegQuality":70}}`, `{"jpegQuality":70}`, ``},
		{`{"activityRecorder":{"jpegQuality":70}}`, `{}`, ``},
		{`{"activityRecorder":null}`, `{}`, ``},
		{`{"activityRecorder":{"a":1}}`, `{"sensitiveApps":["org.bitwarden.desktop",7,"x"]}`,
			`{"activityRecorder":{"a":1,"sensitiveApps":["com.bitwarden.desktop","x"]}}`},
	}
	for _, c := range cases {
		st := g23Obj(t, c.settings)
		changed := MergeRecorderSettings(st, g23Obj(t, c.partial))
		got := string(jsonx.Marshal(st))
		if c.want == "" {
			if changed || got != string(jsonx.Marshal(g23Obj(t, c.settings))) {
				t.Errorf("%s + %s: wrote %s", c.settings, c.partial, got)
			}
			continue
		}
		if !changed || got != c.want {
			t.Errorf("%s + %s: %t %s, want %s", c.settings, c.partial, changed, got, c.want)
		}
	}
}

// The recorder a Node constructed now holds: defaults, the section spread
// over them, normalized; a section that is not an object is Node's.
func TestRecorderConfigIdle(t *testing.T) {
	cfg, ok := RecorderConfig("/h", g23Obj(t, `{"snapshotDebounceMs":10,"outputDir":"/o"}`))
	if !ok || string(jsonx.Marshal(cfg.Val("snapshotDebounceMs"))) != "3000" || cfg.Val("outputDir") != "/o" {
		t.Fatalf("got %t %s", ok, jsonx.Marshal(cfg))
	}
	st := FreshRecorderStatus(cfg)
	if st.Val("running") != false || st.Val("outputDir") != "/o" {
		t.Fatalf("status %s", jsonx.Marshal(st))
	}
	if _, ok := RecorderConfig("/h", "x"); ok {
		t.Fatal("a string section was spread")
	}
}

func TestFollowConfigKeepsDroppedKeys(t *testing.T) {
	cur, ok := RecorderConfig("/h", g23Obj(t, `{"jpegQuality":70,"ocrEveryN":5,"ctKeep":"a"}`))
	if !ok {
		t.Fatal("RecorderConfig")
	}
	next, idem, ok := FollowConfig(cur, g23Obj(t, `{"jpegQuality":80,"snapshotDebounceMs":10}`))
	if !ok || !idem {
		t.Fatalf("FollowConfig ok %v idempotent %v", ok, idem)
	}
	for k, want := range map[string]any{"jpegQuality": 80.0, "ocrEveryN": 5.0, "ctKeep": "a", "snapshotDebounceMs": 3000.0} {
		if got := next.Val(k); got != want {
			t.Errorf("%s = %v, want %v", k, got, want)
		}
	}
	// The order of the keys is the recorder's: new ones after the old.
	if ks := next.Keys(); ks[len(ks)-1] != "ctKeep" {
		t.Errorf("keys %v: ctKeep is not last", ks)
	}
	for _, sec := range []string{`{"snapshotDebounceMs":"abc"}`, `{"7":1}`, `["x"]`} {
		v, _ := jsonx.Parse([]byte(sec))
		if _, _, ok := FollowConfig(cur, v); ok {
			t.Errorf("FollowConfig(%s) computed in Go", sec)
		}
	}
}

func TestHasIndexKey(t *testing.T) {
	for s, want := range map[string]bool{
		`{"0":1}`: true, `{"a":1,"17":2}`: true, `{"4294967294":1}`: true,
		`{"4294967295":1}`: false, `{"01":1}`: false, `{"-1":1}`: false, `{"1.5":1}`: false, `{"a":1}`: false,
	} {
		if got := HasIndexKey(g23Obj(t, s)); got != want {
			t.Errorf("HasIndexKey(%s) = %v, want %v", s, got, want)
		}
	}
}
