//go:build race

package turns

// raceEnabled: the race detector multiplies the per-chunk cost of a stream
// (TestRunLongOneWordStreamFinishes takes 20–40 s under -race against 2–7 s
// without), so the stream-time bounds are not checked under it.
const raceEnabled = true
