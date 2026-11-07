package app

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

func c3PutVar(b []byte, v uint64) []byte { return binary.AppendUvarint(b, v) }

func c3PutVarBytes(b, s []byte) []byte { return append(c3PutVar(b, uint64(len(s))), s...) }

// c3TestLog is a .log with one batch per record (all "full" fragments).
func c3TestLog(batches ...[]byte) []byte {
	var out []byte
	for _, b := range batches {
		h := make([]byte, 7)
		binary.LittleEndian.PutUint16(h[4:], uint16(len(b)))
		h[6] = 1
		out = append(append(out, h...), b...)
	}
	return out
}

type c3TestOp struct {
	key, val []byte
	del      bool
}

func c3TestBatch(seq uint64, ops ...c3TestOp) []byte {
	b := binary.LittleEndian.AppendUint64(nil, seq)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(ops)))
	for _, op := range ops {
		if op.del {
			b = c3PutVarBytes(append(b, 0), op.key)
			continue
		}
		b = c3PutVarBytes(c3PutVarBytes(append(b, 1), op.key), op.val)
	}
	return b
}

// c3TestBlock is a block of entries with no shared prefixes.
func c3TestBlock(kv ...[]byte) []byte {
	var b []byte
	for i := 0; i+1 < len(kv); i += 2 {
		b = c3PutVar(b, 0)
		b = c3PutVar(b, uint64(len(kv[i])))
		b = c3PutVar(b, uint64(len(kv[i+1])))
		b = append(append(b, kv[i]...), kv[i+1]...)
	}
	b = binary.LittleEndian.AppendUint32(b, 0) // restart 0
	return binary.LittleEndian.AppendUint32(b, 1)
}

// c3TestTable is a table with one Snappy (literal-only) data block.
func c3TestTable(kv ...[]byte) []byte {
	data := c3TestBlock(kv...)
	snap := c3PutVar(nil, uint64(len(data)))
	for rest := data; len(rest) > 0; {
		n := min(len(rest), 60)
		snap = append(append(snap, byte((n-1)<<2)), rest[:n]...)
		rest = rest[n:]
	}
	var out []byte
	out = append(out, snap...)
	out = append(out, 1, 0, 0, 0, 0) // snappy + crc
	handle := c3PutVar(c3PutVar(nil, 0), uint64(len(snap)))
	index := c3TestBlock([]byte("zzzz"), handle)
	io := len(out)
	out = append(out, index...)
	out = append(out, 0, 0, 0, 0, 0)
	foot := c3PutVar(c3PutVar(nil, 0), 0)
	foot = c3PutVar(c3PutVar(foot, uint64(io)), uint64(len(index)))
	foot = append(foot, make([]byte, 40-len(foot))...)
	return binary.LittleEndian.AppendUint64(append(out, foot...), 0xdb4775248b80fb57)
}

func c3TableKey(user string, seq uint64, typ byte) []byte {
	return binary.LittleEndian.AppendUint64([]byte(user), seq<<8|uint64(typ))
}

func TestC3MineImport(t *testing.T) {
	const times = `{"beginner":{"seconds":12,"name":"Ann"},"intermediate":{"seconds":99,"name":"Bo"},"expert":{"seconds":999,"name":"Anonymous"}}`
	latin1 := append([]byte{1}, times...)
	u := utf16.Encode([]rune(`{"beginner":{"seconds":40,"name":"Dev"}}`))
	utf := []byte{0}
	for _, c := range u {
		utf = binary.LittleEndian.AppendUint16(utf, c)
	}
	fileKey := "_file://\x00\x01" + c3MineLSKey
	devKey := "_http://localhost:5173\x00\x01" + c3MineLSKey

	dir := t.TempDir()
	// An older version in a table, the current one in the log; a dev
	// origin too, which file:// beats.
	c3Must(t, os.WriteFile(filepath.Join(dir, "000005.ldb"), c3TestTable(
		c3TableKey(fileKey, 3, 1), append([]byte{1}, `{"beginner":{"seconds":50,"name":"Old"}}`...),
		c3TableKey(devKey, 4, 1), utf,
	), 0o644))
	c3Must(t, os.WriteFile(filepath.Join(dir, "000007.log"), c3TestLog(
		c3TestBatch(10, c3TestOp{key: []byte("_file://\x00\x01other"), val: []byte{1, 'x'}}, c3TestOp{key: []byte(fileKey), val: latin1}),
	), 0o644))
	v, ok := c3LSRead(dir, c3MineLSKey)
	if !ok || v != times {
		t.Fatalf("read %q %v", v, ok)
	}

	// Writes the native file; the game reads it.
	out := filepath.Join(t.TempDir(), "ud", "minesweeper-best-times.json")
	if raw := c3MineImportFrom(dir, out); string(raw) != times {
		t.Fatalf("import %q", raw)
	}
	saved := gwmScoresFile
	t.Cleanup(func() { gwmScoresFile = saved })
	gwmScoresFile = func() string { return out }
	if got := gwmLoadTimes(); got["beginner"] != (gwmBestTime{12, "Ann"}) || got["intermediate"] != (gwmBestTime{99, "Bo"}) {
		t.Fatalf("loaded %+v", got)
	}
	// An existing native file is never overwritten.
	if raw := c3MineImportFrom(dir, out); raw != nil {
		t.Fatal("imported over an existing file")
	}

	// Only the dev origin (UTF-16), from the table.
	dev := t.TempDir()
	c3Must(t, os.WriteFile(filepath.Join(dev, "000005.ldb"), c3TestTable(c3TableKey(devKey, 4, 1), utf), 0o644))
	if v, ok := c3LSRead(dev, c3MineLSKey); !ok || v != `{"beginner":{"seconds":40,"name":"Dev"}}` {
		t.Fatalf("utf-16 %q %v", v, ok)
	}
	// A later deletion (localStorage.removeItem) leaves nothing.
	c3Must(t, os.WriteFile(filepath.Join(dev, "000009.log"), c3TestLog(c3TestBatch(20, c3TestOp{key: []byte(devKey), del: true})), 0o644))
	if v, ok := c3LSRead(dev, c3MineLSKey); ok {
		t.Fatalf("deleted key read as %q", v)
	}
	// Nothing there: nothing imported.
	if raw := c3MineImportFrom(t.TempDir(), filepath.Join(t.TempDir(), "x.json")); raw != nil {
		t.Fatalf("imported %q from nothing", raw)
	}
}

func TestC3Snappy(t *testing.T) {
	// "abc" literal, then a 1-byte-offset copy of 6 (overlapping).
	got, ok := c3Snappy([]byte{9, 2 << 2, 'a', 'b', 'c', 1 | 2<<2, 3})
	if !ok || string(got) != "abcabcabc" {
		t.Fatalf("%q %v", got, ok)
	}
	if _, ok := c3Snappy([]byte{9, 2 << 2, 'a', 'b', 'c', 1 | 2<<2, 9}); ok {
		t.Fatal("bad offset accepted")
	}
}

func c3Must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
