package memories

import (
	"database/sql"
	"math"
	"testing"

	"github.com/yetone/alma/server-go/internal/sqlitevec"
	"github.com/yetone/alma/server-go/internal/store"
)

func TestEmbedCacheMatchesSQLBitExactAndInvalidates(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE memory_embeddings (memory_id TEXT PRIMARY KEY, embedding BLOB NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		id  string
		vec []float32
	}{
		{"m1", []float32{1, 0, 0, 0}},
		{"m2", []float32{0.7, 0.7, 0, 0}},
		{"m3", []float32{0, 0, 0, 0}}, // zero vector -> NaN/NULL -> excluded
		{"m4", []float32{0.7, 0.7, 0, 0}}, // tie with m2 -> preserve rowid order
		{"m5", []float32{-1, 0, 0, 0}},
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO memory_embeddings (memory_id, embedding) VALUES (?, ?)`, r.id, sqlitevec.Blob(r.vec)); err != nil {
			t.Fatal(err)
		}
	}
	query := []float32{0.9, 0.2, 0.1, 0}

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	got1, ok := searchCachedEmbeddings(db, tx, query, 0.1, 10)
	if !ok {
		t.Fatal("expected cache search to succeed")
	}
	// Second call hits warm snapshot.
	got2, ok := searchCachedEmbeddings(db, tx, query, 0.1, 10)
	if !ok || len(got1) != len(got2) {
		t.Fatalf("warm hit mismatch: %v vs %v", got1, got2)
	}
	sqlRows, err := tx.Query(`SELECT memory_id, 1 - `+sqlitevec.CosineFunc+`(embedding, ?) AS score FROM memory_embeddings WHERE score >= ? ORDER BY score DESC LIMIT ?`, sqlitevec.Blob(query), 0.1, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlRows.Close()
	var want []scored
	for sqlRows.Next() {
		var s scored
		if err := sqlRows.Scan(&s.id, &s.score); err != nil {
			t.Fatal(err)
		}
		want = append(want, s)
	}
	if len(got1) != len(want) {
		t.Fatalf("len got=%d want=%d (%v vs %v)", len(got1), len(want), got1, want)
	}
	for i := range want {
		if got1[i].id != want[i].id || math.Float64bits(got1[i].score) != math.Float64bits(want[i].score) {
			t.Fatalf("row[%d] got=%+v want=%+v (not bit-exact)", i, got1[i], want[i])
		}
	}
	// Update in place + invalidateEmbedCache must pick up new vector.
	if _, err := tx.Exec(`UPDATE memory_embeddings SET embedding = ? WHERE memory_id = 'm5'`, sqlitevec.Blob(query)); err != nil {
		t.Fatal(err)
	}
	invalidateEmbedCache()
	got3, ok := searchCachedEmbeddings(db, tx, query, 0.99, 1)
	if !ok || len(got3) != 1 || got3[0].id != "m5" {
		t.Fatalf("expected invalidated cache to surface updated m5 first, got %v (ok=%v)", got3, ok)
	}

	// Rollback env disables cache cleanly.
	t.Setenv("ALMA_NO_MEMORY_EMBED_CACHE", "1")
	if _, ok := searchCachedEmbeddings(db, tx, query, 0.1, 10); ok {
		t.Fatal("expected ALMA_NO_MEMORY_EMBED_CACHE=1 to disable cache")
	}
	_ = sql.ErrNoRows
}

func BenchmarkMemoryEmbeddingsSearch(b *testing.B) {
	db, err := store.Open(":memory:")
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE memory_embeddings (memory_id TEXT PRIMARY KEY, embedding BLOB NOT NULL)`); err != nil {
		b.Fatal(err)
	}
	const rows, dim = 500, 384
	vec := make([]float32, dim)
	for r := range rows {
		for i := range dim {
			vec[i] = float32(((r*31 + i*17) % 97) - 48)
		}
		if _, err := db.Exec(`INSERT INTO memory_embeddings (memory_id, embedding) VALUES (?, ?)`,
			"m"+string(rune('0'+r%10))+"_"+string(rune('a'+r/26))+string(rune('a'+r%26)), sqlitevec.Blob(vec)); err != nil {
			b.Fatal(err)
		}
	}
	query := make([]float32, dim)
	for i := range dim {
		query[i] = float32((i%19)-9) + 0.5
	}
	qBlob := sqlitevec.Blob(query)
	tx, err := db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	defer tx.Rollback()

	b.Run("SQL_CosineUDF", func(b *testing.B) {
		for b.Loop() {
			rs, err := tx.Query(`SELECT memory_id, 1 - `+sqlitevec.CosineFunc+`(embedding, ?) AS score FROM memory_embeddings WHERE score >= 0.0 ORDER BY score DESC LIMIT 10`, qBlob)
			if err != nil {
				b.Fatal(err)
			}
			for rs.Next() {
				var id string
				var sc float64
				_ = rs.Scan(&id, &sc)
			}
			rs.Close()
		}
	})
	// Warm cache snapshot
	if _, ok := searchCachedEmbeddings(db, tx, query, 0.0, 10); !ok {
		b.Fatal("cache warm failed")
	}
	b.Run("FlatCache_BitExact", func(b *testing.B) {
		for b.Loop() {
			if _, ok := searchCachedEmbeddings(db, tx, query, 0.0, 10); !ok {
				b.Fatal("cache miss")
			}
		}
	})
}
