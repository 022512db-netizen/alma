package herdrtranscript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// doneTools is what a set-gathering caller takes from items: each
// finished call's id with its result and error flag.
func doneTools(into map[string]string, items []*Item) {
	for _, it := range items {
		if it.Tool != nil && it.Tool.Done() {
			b, _ := json.Marshal(it.Tool.JS())
			into[it.Tool.ID()] = string(b)
		}
	}
}

// ReadFromEach, a stretch at a time, finds the same finished calls as one
// ReadFrom: results in a later stretch than their call, lines longer than
// a stretch, a last line not yet whole, and a read that goes on from its
// offset.
func TestReadFromEachMatchesReadFrom(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "s.jsonl")
	var sb strings.Builder
	line := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	for i := range 300 {
		id := "toolu_" + strconv.Itoa(i)
		line(map[string]any{"type": "assistant", "uuid": "c-" + id, "timestamp": "2026-12-21T01:00:00.000Z",
			"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": "echo " + id}}}}})
		if i%7 == 3 {
			continue // never answered
		}
		out := strings.Repeat("x", 100+(i*997)%5000)
		if i%50 == 10 {
			out = strings.Repeat("y", 200<<10) // longer than a stretch
		}
		line(map[string]any{"type": "user", "uuid": "r-" + id, "timestamp": "2026-12-21T01:00:01.000Z",
			"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": out, "is_error": i%11 == 0}}}})
	}
	whole := sb.String()
	half := strings.LastIndexByte(whole[:len(whole)/2], '\n') + 1
	for _, c := range []struct {
		name string
		data string
	}{
		{"whole", whole},
		{"unfinished last line", whole + `{"type":"user","message":`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := os.WriteFile(file, []byte(c.data), 0o644); err != nil {
				t.Fatal(err)
			}
			tr := &Transcript{Path: file, Format: Claude}
			for _, from := range []int64{0, int64(half)} {
				want := map[string]string{}
				items, wantNext, err := tr.ReadFrom(from, map[string]*Item{})
				if err != nil {
					t.Fatal(err)
				}
				doneTools(want, items)
				for _, chunk := range []int64{1, 64 << 10, 300 << 10, 1 << 30} {
					got := map[string]string{}
					tools := map[string]*Item{}
					next, err := tr.ReadFromEach(from, tools, chunk, func(items []*Item) { doneTools(got, items) })
					if err != nil {
						t.Fatal(err)
					}
					if next != wantNext {
						t.Fatalf("from %d chunk %d: next %d, want %d", from, chunk, next, wantNext)
					}
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("from %d chunk %d: %d finished calls, want %d", from, chunk, len(got), len(want))
					}
				}
			}
		})
	}
	// Nothing new, and a file that shrank under the offset.
	tr := &Transcript{Path: file, Format: Claude}
	os.WriteFile(file, []byte(whole), 0o644)
	if next, err := tr.ReadFromEach(int64(len(whole)), map[string]*Item{}, 1<<20, func([]*Item) { t.Fatal("folded nothing new") }); err != nil || next != int64(len(whole)) {
		t.Fatalf("at end: %d %v", next, err)
	}
	_, wantNext, _ := tr.ReadFrom(int64(len(whole))+5, map[string]*Item{})
	if next, err := tr.ReadFromEach(int64(len(whole))+5, map[string]*Item{}, 1<<20, func([]*Item) {}); err != nil || next != wantNext {
		t.Fatalf("shrank: %d %v, want %d", next, err, wantNext)
	}
}
