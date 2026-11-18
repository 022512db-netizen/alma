package tasks

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The expected text is JSON.stringify([a], null, 2) from node.
func TestStorePersistText(t *testing.T) {
	m := &Mirror{}
	post(t, m, "{\"snapshot\":true,\"records\":[{\"id\":\"a\",\"text\":\"{\\\"id\\\":\\\"a\\\",\\\"description\\\":\\\"d é\\\",\\\"prompt\\\":\\\"p\\\",\\\"subagentType\\\":\\\"general-purpose\\\",\\\"status\\\":\\\"completed\\\",\\\"result\\\":{\\\"success\\\":true,\\\"result\\\":\\\"ok\\\\n\\\\\\\"q\\\\\\\"\\\"},\\\"createdAt\\\":\\\"2026-11-18T01:44:54.971Z\\\",\\\"updatedAt\\\":\\\"2026-11-18T01:44:54.971Z\\\",\\\"messages\\\":[],\\\"meta\\\":{}}\",\"listText\":\"{}\"},{\"id\":\"b\",\"text\":\"{\\\"id\\\":\\\"b\\\",\\\"updatedAt\\\":\\\"2020-01-01T00:00:00.000Z\\\"}\",\"listText\":\"{}\"},{\"id\":\"c\",\"text\":\"{\\\"id\\\":\\\"c\\\",\\\"updatedAt\\\":\\\"garbage\\\"}\",\"listText\":\"{}\"}]}")
	at, _ := time.Parse(time.RFC3339Nano, "2026-11-18T01:44:54.971Z")
	got, err := m.persistText(at.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if want := "[\n  {\n    \"id\": \"a\",\n    \"description\": \"d é\",\n    \"prompt\": \"p\",\n    \"subagentType\": \"general-purpose\",\n    \"status\": \"completed\",\n    \"result\": {\n      \"success\": true,\n      \"result\": \"ok\\n\\\"q\\\"\"\n    },\n    \"createdAt\": \"2026-11-18T01:44:54.971Z\",\n    \"updatedAt\": \"2026-11-18T01:44:54.971Z\",\n    \"messages\": [],\n    \"meta\": {}\n  }\n]"; string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	// Nothing recent: "[]".
	if got, _ := m.persistText(at.Add(8 * 24 * time.Hour)); string(got) != "[]" {
		t.Fatalf("%s", got)
	}
}

func TestStoreWrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tasks")
	m := &Mirror{Dir: dir}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	post(t, m, `{"snapshot":true,"records":[]}`)
	post(t, m, `{"records":[{"id":"t1","text":"{\"id\":\"t1\",\"updatedAt\":\"`+now+`\"}","listText":"{}"}],"persist":true,"logs":[{"id":"t1","line":"{\"role\":\"system\"}\n"},{"id":"t1","line":"{\"role\":\"tool\"}\n"}]}`)
	post(t, m, `{"records":[],"logs":[{"id":"t1","line":"{\"role\":\"assistant\"}\n"}]}`)
	b, err := os.ReadFile(filepath.Join(dir, "tasks.json"))
	if err != nil || string(b) != "[\n  {\n    \"id\": \"t1\",\n    \"updatedAt\": \""+now+"\"\n  }\n]" {
		t.Fatalf("tasks.json %q %v", b, err)
	}
	b, err = os.ReadFile(filepath.Join(dir, "logs", "t1.jsonl"))
	if err != nil || string(b) != "{\"role\":\"system\"}\n{\"role\":\"tool\"}\n{\"role\":\"assistant\"}\n" {
		t.Fatalf("log %q %v", b, err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "tasks.json")); fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", fi.Mode())
	}
	// A path in the id is refused, so Node writes the push itself.
	w := httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest(http.MethodPost, MirrorPath, strings.NewReader(`{"logs":[{"id":"../x","line":"y"}]}`)))
	if w.Code != 500 {
		t.Fatalf("bad id: %d", w.Code)
	}
	// Without Dir nothing is written.
	m2 := &Mirror{}
	post(t, m2, `{"snapshot":true,"records":[],"persist":true,"logs":[{"id":"t2","line":"x\n"}]}`)
}
