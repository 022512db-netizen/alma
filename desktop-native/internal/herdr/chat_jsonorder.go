package herdr

// Key order for tool inputs. Electron shows a tool's input as
// JSON.stringify(input, null, 2), which keeps the keys in the order the
// agent wrote them; Go's maps forget it. ChatDecodeJSON decodes like
// json.Unmarshal into any, and every object inside a tool's "input" also
// carries its key order under ChatKeyOrder; ChatJSONIndent prints it back
// in that order.

import (
	"bytes"
	"encoding/json"
	"io"
	"sort"
	"strings"
)

// ChatKeyOrder is the hidden key holding an object's keys ([]string) in
// source order. Only objects inside a tool's input carry it.
const ChatKeyOrder = "\x00keys"

// ChatDecodeJSON is json.Unmarshal into any, keeping the key order of tool
// inputs.
func ChatDecodeJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	v, err := chatDecodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errChatTrailing
	}
	chatPruneOrder(v, false)
	return v, nil
}

type chatErr string

func (e chatErr) Error() string { return string(e) }

const errChatTrailing = chatErr("herdr: trailing data after JSON value")

func chatDecodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			m := map[string]any{}
			var keys []string
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				v, err := chatDecodeValue(dec)
				if err != nil {
					return nil, err
				}
				if _, dup := m[k]; !dup {
					keys = append(keys, k)
				}
				m[k] = v
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			if len(keys) > 0 {
				m[ChatKeyOrder] = keys
			}
			return m, nil
		case '[':
			list := []any{}
			for dec.More() {
				v, err := chatDecodeValue(dec)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return list, nil
		}
		return nil, chatErr("herdr: unexpected delimiter")
	default:
		return t, nil
	}
}

// chatPruneOrder drops the order key everywhere but inside tool inputs
// (the "input" of an object with an id and a name), so nothing else sees it.
func chatPruneOrder(v any, keep bool) {
	switch x := v.(type) {
	case map[string]any:
		if !keep {
			delete(x, ChatKeyOrder)
		}
		_, hasID := x["id"]
		_, hasName := x["name"]
		for k, c := range x {
			chatPruneOrder(c, keep || (k == "input" && hasID && hasName))
		}
	case []any:
		for _, c := range x {
			chatPruneOrder(c, keep)
		}
	}
}

// ChatJSONIndent is JSON.stringify(v, null, 2): keys in source order when
// known (sorted otherwise, as encoding/json would), no HTML escaping.
func ChatJSONIndent(v any) string {
	var b strings.Builder
	chatWriteJSON(&b, v, "")
	return b.String()
}

func chatWriteJSON(b *strings.Builder, v any, indent string) {
	switch x := v.(type) {
	case map[string]any:
		keys, _ := x[ChatKeyOrder].([]string)
		if keys == nil {
			for k := range x {
				if k != ChatKeyOrder {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
		}
		if len(keys) == 0 {
			b.WriteString("{}")
			return
		}
		inner := indent + "  "
		b.WriteString("{\n")
		n := 0
		for _, k := range keys {
			c, ok := x[k]
			if !ok {
				continue
			}
			if n > 0 {
				b.WriteString(",\n")
			}
			n++
			b.WriteString(inner)
			chatWriteScalar(b, k)
			b.WriteString(": ")
			chatWriteJSON(b, c, inner)
		}
		b.WriteString("\n" + indent + "}")
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		inner := indent + "  "
		b.WriteString("[\n")
		for i, c := range x {
			if i > 0 {
				b.WriteString(",\n")
			}
			b.WriteString(inner)
			chatWriteJSON(b, c, inner)
		}
		b.WriteString("\n" + indent + "]")
	default:
		chatWriteScalar(b, x)
	}
}

func chatWriteScalar(b *strings.Builder, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		b.WriteString("null")
		return
	}
	b.Write(bytes.TrimRight(buf.Bytes(), "\n"))
}
