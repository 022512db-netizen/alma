package app

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"sync"
	"unsafe"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A part's top-level fields, found once per Raw. The chat list asks a few
// small fields of every part as it draws (parentToolCallId for each Task
// card's children, reasoningDurationMs for each phase); decoding the whole
// Raw for each ask decoded every tool's output, and a chat of 1962 calls
// with 6.5 MB of Read output kept a core busy while idle (Sloan,
// 2026-11-21: 100%+ CPU, jsonwire.ConsumeStringResumable hot).
//
// The index holds offsets into Raw, keyed by the Raw slice itself; an
// entry keeps its Raw alive, so a key's backing array can't be reused by
// another part while the entry exists.
type icRawIndex struct {
	raw    json.RawMessage
	fields map[string]json.RawMessage // subslices of raw
}

var (
	icRawMu    sync.Mutex
	icRawCache = map[icRawKey]*icRawIndex{}
)

type icRawKey struct {
	p *byte
	n int
}

// icRawCap bounds the index; past it, it starts over.
const icRawCap = 16384

// icRawFields returns raw's top-level fields (nil when raw is not an
// object). The values alias raw: callers must not modify them.
func icRawFields(raw json.RawMessage) map[string]json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	k := icRawKey{unsafe.SliceData(raw), len(raw)}
	icRawMu.Lock()
	defer icRawMu.Unlock()
	if e := icRawCache[k]; e != nil {
		return e.fields
	}
	fields := icScanFields(raw)
	if len(icRawCache) >= icRawCap {
		clear(icRawCache)
	}
	icRawCache[k] = &icRawIndex{raw: raw, fields: fields}
	return fields
}

// icScanFields walks raw's top level once, recording each value's bytes.
func icScanFields(raw json.RawMessage) map[string]json.RawMessage {
	dec := jsontext.NewDecoder(bytes.NewReader(raw), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	if t, err := dec.ReadToken(); err != nil || t.Kind() != '{' {
		return nil
	}
	fields := map[string]json.RawMessage{}
	for dec.PeekKind() != '}' {
		kt, err := dec.ReadToken()
		if err != nil {
			return nil
		}
		key, off := kt.String(), int(dec.InputOffset())
		if err := dec.SkipValue(); err != nil {
			return nil
		}
		// Between the key and its value lie only the colon and whitespace.
		fields[key] = bytes.TrimLeft(raw[off:dec.InputOffset()], " \t\r\n:")
	}
	return fields
}

// msgRawField reads one field of a part's raw JSON.
func msgRawField(pt *api.Part, key string, v any) bool {
	raw, ok := icRawFields(pt.Raw)[key]
	return ok && json.Unmarshal(raw, v) == nil
}
