package visionmem

import "testing"

func TestMemory(t *testing.T) {
	m := &Memory{}
	if m.Has("p:m") || m.AttemptFailed("p:m", false, 400) {
		t.Fatal("zero value")
	}
	m.Reject("p:m", true)
	if !m.Has("p:m") || m.AttemptFailed("p:m", false, 400) {
		t.Fatal("a proven refusal stays")
	}
	m.Reject("p:n", false)
	if m.AttemptFailed("p:n", true, 400) || m.AttemptFailed("p:n", false, 500) || !m.Has("p:n") {
		t.Fatal("only an image-free malformed failure clears it")
	}
	if !m.AttemptFailed("p:n", false, 422) || m.Has("p:n") {
		t.Fatal("cleared")
	}
	m.Forget("p:m")
	if m.Has("p:m") {
		t.Fatal("forgotten")
	}
	for _, s := range []int{400, 413, 415, 422} {
		if !IsMalformedRequestStatus(s) {
			t.Fatal(s)
		}
	}
	if IsMalformedRequestStatus(401) || IsImageInputRejection("") || !IsImageInputRejection("Multimodal input unsupported") {
		t.Fatal("helpers")
	}
}
