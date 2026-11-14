package sqlitevec_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/sqlitevec"
	"github.com/yetone/alma/server-go/internal/store"
)

type scored struct {
	MemoryID string   `json:"memory_id"`
	Score    *float64 `json:"score"`
}

func goScores(t *testing.T, db *sql.DB, fn string, q []float32) []scored {
	t.Helper()
	arg := any(jsonVec(q))
	if fn == sqlitevec.CosineFunc {
		arg = sqlitevec.Blob(q)
	}
	rows, err := db.Query(`SELECT memory_id, 1 - `+fn+`(embedding, ?) as score FROM memory_embeddings ORDER BY memory_id`, arg)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []scored
	for rows.Next() {
		var s scored
		var f sql.NullFloat64
		if err := rows.Scan(&s.MemoryID, &f); err != nil {
			t.Fatal(err)
		}
		if f.Valid {
			s.Score = &f.Float64
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func show(p *float64) string {
	if p == nil {
		return "null"
	}
	return fmt.Sprint(math.Float64bits(*p))
}

func TestCosineBasics(t *testing.T) {
	if d := sqlitevec.Cosine([]float32{1, 0}, []float32{1, 0}); d != 0 {
		t.Fatal(d)
	}
	if d := sqlitevec.Cosine([]float32{1, 0}, []float32{-1, 0}); d != 2 {
		t.Fatal(d)
	}
	if d := sqlitevec.Cosine([]float32{0, 0}, []float32{1, 0}); d == d {
		t.Fatal("zero vector should give NaN", d)
	}
	db := open(t, filepath.Join(t.TempDir(), store.DBFile))
	createNodeSchema(t, db, 2)
	insertGo(t, db, "a", []float32{3, 4})
	insertGo(t, db, "z", []float32{0, 0})
	got := goScores(t, db, sqlitevec.CosineFunc, []float32{3, 4})
	if len(got) != 2 || got[0].Score == nil || *got[0].Score != 1 || got[1].Score != nil {
		t.Fatalf("%+v", got)
	}
	for _, bad := range []any{"[3,4]", sqlitevec.Blob([]float32{1, 2, 3}), []byte{}} {
		if _, err := db.Exec(`SELECT `+sqlitevec.CosineFunc+`(embedding, ?) FROM memory_embeddings`, bad); err == nil {
			t.Fatalf("%v: no error", bad)
		}
	}
}

// TestCosineMatchesNode: for random embeddings of the sizes the providers
// return, Cosine's scores are the bits Node's sqlite-vec gives, on this
// machine's architecture.
func TestCosineMatchesNode(t *testing.T) {
	modules := os.Getenv("ALMA_TEST_NODE_MODULES")
	if modules == "" {
		t.Skip("ALMA_TEST_NODE_MODULES not set")
	}
	script, err := filepath.Abs(filepath.Join("testdata", "node_vec.cjs"))
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(7, 11))
	for _, dims := range []int{1, 2, 3, 5, 768, 1536} {
		t.Run(fmt.Sprint(dims), func(t *testing.T) {
			n := nodeRunner{t, modules, script, filepath.Join(t.TempDir(), store.DBFile)}
			n.run("create", fmt.Sprint(dims))
			db := open(t, n.db)
			randVec := func() []float32 {
				v := make([]float32, dims)
				for i := range v {
					v[i] = float32(rng.NormFloat64() * 0.05)
					if dims <= 5 {
						v[i] = float32(math.Abs(rng.NormFloat64()) * 0.05)
					}
				}
				return v
			}
			for i := range 60 {
				insertGo(t, db, fmt.Sprintf("m%d", i), randVec())
			}
			insertGo(t, db, "zero", make([]float32, dims))
			drift := 0
			for range 5 {
				q := randVec()
				var node []scored
				if err := json.Unmarshal([]byte(n.run("scores", jsonVec(q))), &node); err != nil {
					t.Fatal(err)
				}
				goS := goScores(t, db, sqlitevec.CosineFunc, q)
				wasm := goScores(t, db, "vec_distance_cosine", q)
				if len(node) != len(goS) {
					t.Fatalf("node %d rows, go %d", len(node), len(goS))
				}
				for i := range node {
					if node[i].MemoryID != goS[i].MemoryID || show(node[i].Score) != show(goS[i].Score) {
						t.Fatalf("%s: node %s, go %s", node[i].MemoryID, show(node[i].Score), show(goS[i].Score))
					}
					if show(node[i].Score) != show(wasm[i].Score) {
						drift++
					}
				}
			}
			t.Logf("dims %d: the Wasm vec_distance_cosine differs from Node on %d of %d scores", dims, drift, 5*61)
		})
	}
}
