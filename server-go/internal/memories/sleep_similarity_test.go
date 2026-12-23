package memories

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type simEnv struct {
	db      *sql.DB
	s       *Sleep
	prompts [][]string // the memory ids of every merge asked for
	answer  func(ids []string) string
}

var promptID = regexp.MustCompile(`- id: "([^"]+)"`)

func newSimEnv(t *testing.T) *simEnv {
	e := &simEnv{db: routetest.DB(t, schema+`
CREATE TABLE memory_embeddings (memory_id TEXT PRIMARY KEY, embedding BLOB NOT NULL);
CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL);
INSERT INTO app_settings VALUES ('default', '{"memory":{"toolModel":"p:mem"}}');`)}
	e.s = &Sleep{
		svc: &Service{DB: func() *sql.DB { return e.db }},
		NodeMerge: func(_ context.Context, _, _, prompt string) (*nodebridge.MemorySleepMergeResult, error) {
			var ids []string
			for _, m := range promptID.FindAllStringSubmatch(prompt, -1) {
				ids = append(ids, m[1])
			}
			e.prompts = append(e.prompts, ids)
			text := `{"delete":[],"synthesize":[]}`
			if e.answer != nil {
				text = e.answer(ids)
			}
			return &nodebridge.MemorySleepMergeResult{Text: text}, nil
		},
	}
	return e
}

func (e *simEnv) add(t *testing.T, id, meta string, vec ...float64) {
	t.Helper()
	exec(t, e.db, `INSERT INTO memories (id, content, metadata, created_at, updated_at) VALUES (?, ?, ?, '2026-05-01T00:00:00.000Z', '2026-05-01T00:00:00.000Z')`, id, "content "+id, meta)
	b := make([]byte, 0, len(vec)*4)
	for _, v := range vec {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(v)))
	}
	exec(t, e.db, `INSERT INTO memory_embeddings VALUES (?, ?)`, id, b)
}

func (e *simEnv) run(t *testing.T, set map[string]any) (examined, sim, llm float64) {
	t.Helper()
	settings := defaultSleepSettings()
	for k, v := range set {
		settings.Set(k, v)
	}
	examined, sim, llm, err := e.s.similarity(context.Background(), "run", "", settings)
	if err != nil {
		t.Fatal(err)
	}
	return examined, sim, llm
}

// archived is "id>into:reason" of every archived memory, by id.
func (e *simEnv) archived(t *testing.T) string {
	t.Helper()
	rows, err := e.db.Query(`SELECT original_id || '>' || coalesce(merged_into, '') || ':' || archived_reason FROM memory_archive ORDER BY original_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// at is the unit vector at an angle whose cosine to at(1) is cos.
func at(cos float64) []float64 { return []float64{cos, math.Sqrt(1 - cos*cos)} }

const (
	metaTop  = `{"source":"manual","importance":1}`
	metaLow  = `{"source":"manual","importance":0.1}`
	metaTemp = `{"source":"manual","importance":0.1,"durability":"temporary"}`
)

// A cluster is joined at the LLM's low bound; one near-identical pair in it
// must not archive the members that only share its subject.
func TestSleepMergesOnlyNearDuplicates(t *testing.T) {
	e := newSimEnv(t)
	e.add(t, "keep", metaTop, at(1)...)
	e.add(t, "dup", metaLow, at(0.99)...)
	e.add(t, "related", metaLow, at(0.8)...)
	examined, sim, llm := e.run(t, nil)
	if examined != 3 || sim != 1 || llm != 0 {
		t.Fatalf("examined %v, similarity %v, llm %v", examined, sim, llm)
	}
	if got := e.archived(t); got != "dup>keep:similarity_merge" {
		t.Fatalf("archived %q", got)
	}
	if len(e.prompts) != 1 || len(e.prompts[0]) != 2 {
		t.Fatalf("the model was asked about %v, want keep and related", e.prompts)
	}
}

// All of a cluster near-identical to its best: merged without the model.
func TestSleepMergesWholeDuplicateCluster(t *testing.T) {
	e := newSimEnv(t)
	e.add(t, "a", metaLow, at(0.999)...)
	e.add(t, "b", metaTop, at(1)...)
	e.add(t, "c", metaLow, at(0.998)...)
	if _, sim, _ := e.run(t, nil); sim != 2 {
		t.Fatalf("similarity %v, want 2", sim)
	}
	if got := e.archived(t); got != "a>b:similarity_merge c>b:similarity_merge" || len(e.prompts) != 0 {
		t.Fatalf("archived %q, prompts %v", got, e.prompts)
	}
}

// Memories tied to a moment are the model's to judge, however close.
func TestSleepLeavesTemporaryDuplicatesToTheModel(t *testing.T) {
	e := newSimEnv(t)
	e.add(t, "a", metaTop, at(1)...)
	e.add(t, "b", metaTemp, at(0.99)...)
	if _, sim, _ := e.run(t, nil); sim != 0 || len(e.prompts) != 1 || len(e.prompts[0]) != 2 {
		t.Fatalf("similarity %v, prompts %v", sim, e.prompts)
	}
}

func TestSleepDryRunProposesNearDuplicates(t *testing.T) {
	e := newSimEnv(t)
	e.s.dry = &dryReport{}
	e.add(t, "keep", metaTop, at(1)...)
	e.add(t, "dup", metaLow, at(0.99)...)
	e.add(t, "related", metaLow, at(0.8)...)
	if _, sim, _ := e.run(t, map[string]any{"llmEnabled": false}); sim != 1 {
		t.Fatalf("similarity %v", sim)
	}
	if got := e.archived(t); got != "" {
		t.Fatalf("a dry run archived %q", got)
	}
	if len(e.s.dry.archive) != 1 || e.s.dry.archive[0].(*jsonx.Object).Val("id") != "dup" {
		t.Fatalf("proposed %s", jsonx.MarshalString(e.s.dry.archive))
	}
}

// addFlat adds n memories the way multilingual-e5-small scores a Chinese
// store: any two are 0.88 alike, and each of the first `pairs` pairs 0.98.
func (e *simEnv) addFlat(t *testing.T, n, pairs int) {
	t.Helper()
	a, b := math.Sqrt(0.88), math.Sqrt(0.12)
	c := (0.98 - 0.88) / 0.12
	for i := 0; i < n; i++ {
		vec := make([]float64, n+1)
		vec[0] = a
		if i%2 == 1 && i/2 < pairs {
			vec[i], vec[i+1] = b*c, b*math.Sqrt(1-c*c)
		} else {
			vec[i+1] = b
		}
		e.add(t, fmt.Sprintf("m%03d", i), metaLow, vec...)
	}
}

// A store that is one big cluster used to be skipped whole, every night.
// Now its closest groups go to the model, none larger than the cap, and
// nothing is archived by similarity alone.
func TestSleepSplitsAnOversizedCluster(t *testing.T) {
	e := newSimEnv(t)
	e.addFlat(t, 120, 8)
	e.answer = func(ids []string) string { return `{"delete":["` + ids[0] + `"],"synthesize":[]}` }
	examined, sim, llm := e.run(t, nil)
	if examined != 120 || sim != 0 || llm == 0 || llm != float64(len(e.prompts)) {
		t.Fatalf("examined %v, similarity %v, llm %v of %d merges", examined, sim, llm, len(e.prompts))
	}
	for _, ids := range e.prompts {
		if len(ids) > 20 {
			t.Fatalf("a merge of %d memories", len(ids))
		}
	}
	if got := e.archived(t); strings.Contains(got, "similarity_merge") {
		t.Fatalf("archived %q", got)
	}

	e = newSimEnv(t)
	e.addFlat(t, 120, 8)
	if _, sim, llm := e.run(t, map[string]any{"llmEnabled": false}); sim != 0 || llm != 0 || len(e.prompts) != 0 {
		t.Fatalf("without the model: similarity %v, llm %v, prompts %v", sim, llm, e.prompts)
	}
}

func TestSplitCluster(t *testing.T) {
	groups, bound := splitCluster([]simPair{
		{a: "a", b: "b", sim: 0.90}, {a: "b", b: "c", sim: 0.97}, {a: "d", b: "e", sim: 0.96},
		{a: "c", b: "d", sim: 0.89}, {a: "a", b: "c", sim: 0.91}, {a: "e", b: "f", sim: 0.80},
	}, 3)
	if fmt.Sprint(groups) != "[[b c a] [d e]]" || bound != 0.90 {
		t.Fatalf("groups %v at %v", groups, bound)
	}
	if groups, _ := splitCluster([]simPair{{a: "a", b: "b", sim: 1}}, 1); len(groups) != 0 {
		t.Fatalf("groups %v", groups)
	}
}
