package memories

import (
	"database/sql"
	"encoding/binary"
	"math"
	"os"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/yetone/alma/server-go/internal/sqlitevec"
)

// memoryEmbedCache holds a contiguous flat []float32 copy of memory_embeddings
// per *sql.DB so vector searches skip vec0 WASM virtual-table scans and
// cross-WASM UDF callbacks while still calling sqlitevec.Cosine for bit-exact
// parity with Node's native sqlite-vec.
//
// Coherency: validated on every search against:
//   - in-process atomic writeGen (bumped by every Go memory_embeddings mutation),
//   - SQLite PRAGMA data_version (bumped whenever any other connection writes, e.g. Node),
//   - (COUNT(*), COALESCE(MAX(rowid), 0)) inside tx (catches uncommitted writes).
//
// Rollback: ALMA_NO_MEMORY_EMBED_CACHE=1.
type embedSnapshot struct {
	dataVersion int64
	writeGen    uint64
	count       int64
	maxRowid    int64
	dim         int
	ids         []string
	vecs        []float32 // flat: len == len(ids) * dim
}

var (
	embedWriteGen atomic.Uint64
	embedCacheMu  sync.RWMutex
	embedCaches   = map[*sql.DB]*embedSnapshot{}
)

// invalidateEmbedCache bumps the generation counter after any Go mutation of
// memory_embeddings (insert, update, delete, drop/rebuild).
func invalidateEmbedCache() {
	embedWriteGen.Add(1)
}

func useEmbedCache() bool {
	return os.Getenv("ALMA_NO_MEMORY_EMBED_CACHE") != "1"
}

func queryEmbedWatermark(tx *sql.Tx) (dataVersion, count, maxRowid int64, ok bool) {
	if err := tx.QueryRow(`PRAGMA data_version`).Scan(&dataVersion); err != nil {
		return 0, 0, 0, false
	}
	if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(MAX(rowid), 0) FROM memory_embeddings`).Scan(&count, &maxRowid); err != nil {
		return 0, 0, 0, false
	}
	return dataVersion, count, maxRowid, true
}

func loadEmbedSnapshot(tx *sql.Tx, dataVersion int64, writeGen uint64, count, maxRowid int64, dim int) (*embedSnapshot, bool) {
	rows, err := tx.Query(`SELECT memory_id, embedding FROM memory_embeddings ORDER BY rowid`)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	capRows := int(max(0, count))
	ids := make([]string, 0, capRows)
	vecs := make([]float32, 0, capRows*dim)
	wantBytes := dim * 4
	for rows.Next() {
		var id string
		var blob []byte
		if err := rows.Scan(&id, &blob); err != nil {
			return nil, false
		}
		if len(blob) != wantBytes {
			return nil, false
		}
		ids = append(ids, id)
		base := len(vecs)
		vecs = vecs[:base+dim]
		for i := range dim {
			vecs[base+i] = math.Float32frombits(binary.LittleEndian.Uint32(blob[4*i:]))
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false
	}
	return &embedSnapshot{
		dataVersion: dataVersion,
		writeGen:    writeGen,
		count:       int64(len(ids)),
		maxRowid:    maxRowid,
		dim:         dim,
		ids:         ids,
		vecs:        vecs,
	}, true
}

// searchCachedEmbeddings returns the top-K scored hits matching SQLite's
// `1 - alma_vec_distance_cosine(embedding, ?) >= threshold ORDER BY score DESC LIMIT limit`,
// or (nil, false) to fall back to the SQL query.
func searchCachedEmbeddings(db *sql.DB, tx *sql.Tx, query []float32, threshold float64, limit int64) ([]scored, bool) {
	if db == nil || !useEmbedCache() || len(query) == 0 || limit < 0 {
		return nil, false
	}
	gen := embedWriteGen.Load()
	dv, cnt, maxRowid, ok := queryEmbedWatermark(tx)
	if !ok {
		return nil, false
	}
	if cnt == 0 || limit == 0 {
		return nil, true
	}
	dim := len(query)
	embedCacheMu.RLock()
	snap := embedCaches[db]
	embedCacheMu.RUnlock()
	if snap == nil || snap.dim != dim || snap.dataVersion != dv || snap.writeGen != gen || snap.count != cnt || snap.maxRowid != maxRowid {
		loaded, ok := loadEmbedSnapshot(tx, dv, gen, cnt, maxRowid, dim)
		if !ok {
			return nil, false
		}
		embedCacheMu.Lock()
		// Bound distinct *sql.DB entries (tests spin up many temporary DBs).
		if len(embedCaches) >= 16 {
			clear(embedCaches)
		}
		embedCaches[db] = loaded
		embedCacheMu.Unlock()
		snap = loaded
	}
	var hits []scored
	vecs := snap.vecs
	for i, id := range snap.ids {
		d := sqlitevec.Cosine(vecs[i*dim:(i+1)*dim], query)
		if d != d {
			continue // zero vector -> SQL NULL -> excluded by WHERE score >= ?
		}
		// Match SQLite: `1 - float64(d)` (sqlite3_result_double(float32(d))).
		score := 1 - float64(d)
		if score >= threshold {
			hits = append(hits, scored{id: id, score: score})
		}
	}
	// Preserve rowid order on exact ties, matching SQLite's scan + ORDER BY score DESC.
	slices.SortStableFunc(hits, func(a, b scored) int {
		switch {
		case b.score > a.score:
			return 1
		case b.score < a.score:
			return -1
		}
		return 0
	})
	if int64(len(hits)) > limit {
		hits = hits[:int(limit)]
	}
	return hits, true
}
