// Package sqlitevec registers sqlite-vec (https://github.com/asg017/sqlite-vec)
// with github.com/ncruces/go-sqlite3, so the Go server reads and writes the
// vec0 virtual tables Node's memory service keeps in the shared database
// (memory_embeddings, electron/memory-service.ts).
//
// ./vec is sqlite-vec's amalgamation compiled to Wasm and translated to Go
// by wasm2go (build/gen.sh), the same version Node loads from npm
// "sqlite-vec": both processes write the same vec0 shadow-table format.
package sqlitevec

import (
	"github.com/ncruces/go-sqlite3"

	"github.com/yetone/alma/server-go/internal/sqlitevec/vec"
)

// Version is the sqlite-vec release in ./vec (build/gen.sh VEC_MOD) and in
// Node's package.json.
const Version = "v0.1.7-alpha.2"

// The module's imports are all SQLite API calls the host exports.
var _ vec.Xenv = (*sqlite3.ExtEnv)(nil)

// Register loads sqlite-vec into c: vec0, vec_each, vec_f32,
// vec_distance_cosine, ..., and CosineFunc. For every connection, pass it to
// sqlite3.AutoExtension.
func Register(c *sqlite3.Conn) error {
	if err := sqlite3.ExtensionInit(c, vec.New, vec.DylinkInfo); err != nil {
		return err
	}
	return c.CreateFunction(CosineFunc, 2, sqlite3.DETERMINISTIC|sqlite3.INNOCUOUS, cosineSQL)
}
