package jsonx

import "testing"

func TestDecodeUTF8(t *testing.T) {
	for in, want := range map[string]string{
		"ok é":           "ok é",
		"a\xffb":         "a�b",
		"\xe2\x82":       "�",
		"\xe2\x82x":      "�x",
		"\xf0\x80\x80":   "���",
		"\xed\xa0\x80":   "���",
		"\xEF\xBB\xBF{}": "\uFEFF{}",
	} {
		if got := DecodeUTF8([]byte(in)); got != want {
			t.Errorf("DecodeUTF8(%q) = %q, want %q", in, got, want)
		}
	}
}
