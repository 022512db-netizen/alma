package sqlitevec

import (
	"encoding/binary"
	"errors"
	"math"

	"github.com/ncruces/go-sqlite3"
)

// CosineFunc is the SQL name of Cosine: CosineFunc(embedding, query) with
// both vectors as little-endian float32 blobs (what vec0 hands back for an
// embedding column, and what Blob builds), answering what sqlite-vec's
// vec_distance_cosine does.
//
// Why not vec_distance_cosine itself: ./vec is sqlite-vec compiled to Wasm,
// and Wasm has no fused multiply-add. The npm build Node loads on Apple
// silicon is compiled by clang with contraction on, which fuses the odd
// last element's products into an FMA, so the Wasm scores can drift from
// Node's in the last bit — enough to reorder near ties and move a threshold
// edge. Cosine runs the loop natively the way the npm build does on each
// architecture (cosine_fused.go, cosine_plain.go), so the Go server's memory
// search returns Node's scores bit for bit (TestCosineMatchesNode).
const CosineFunc = "alma_vec_distance_cosine"

// Cosine is sqlite-vec v0.1.7-alpha.2's distance_cosine_float:
//
//	f32 dot = 0, aMag = 0, bMag = 0;
//	for (i < qty) { dot += a*b; aMag += a*a; bMag += b*b; }
//	return 1 - (dot / (sqrt(aMag) * sqrt(bMag)));   // double, returned as f32
//
// The caller (vec_distance_cosine) passes the f32 to sqlite3_result_double.
// A zero vector gives NaN, which SQLite stores as NULL.
func Cosine(a, b []float32) float32 {
	dot, aMag, bMag := sums(a, b)
	return float32(1 - float64(dot)/(math.Sqrt(float64(aMag))*math.Sqrt(float64(bMag))))
}

// Blob is v as the little-endian float32 blob vec0 stores.
func Blob(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return b
}

var errCosineArgs = errors.New(CosineFunc + ": two float32 blobs of the same, non-zero length")

func decodeBlobInto(b []byte, dst []float32) []float32 {
	n := len(b) / 4
	if cap(dst) < n {
		dst = make([]float32, n)
	} else {
		dst = dst[:n]
	}
	for i := range n {
		dst[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return dst
}

func cosineSQL(ctx sqlite3.Context, arg ...sqlite3.Value) {
	if len(arg) != 2 || arg[0].Type() != sqlite3.BLOB || arg[1].Type() != sqlite3.BLOB {
		ctx.ResultError(errCosineArgs)
		return
	}
	a, b := arg[0].RawBlob(), arg[1].RawBlob()
	if len(a) == 0 || len(a) != len(b) || len(a)%4 != 0 {
		ctx.ResultError(errCosineArgs)
		return
	}
	var sa, sb [1536]float32
	d := Cosine(decodeBlobInto(a, sa[:0]), decodeBlobInto(b, sb[:0]))
	if d != d {
		ctx.ResultNull()
		return
	}
	ctx.ResultFloat(float64(d))
}
