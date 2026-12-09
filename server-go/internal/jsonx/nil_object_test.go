package jsonx

import "testing"

// A nil object reads as empty, like JS `o?.[k]`: no nil dereference.
func TestNilObjectReadsEmpty(t *testing.T) {
	var o *Object
	if v, ok := o.Get("argv"); v != nil || ok {
		t.Errorf("Get: %v %v", v, ok)
	}
	if o.Val("argv") != nil || o.Has("argv") || o.Len() != 0 || len(o.Keys()) != 0 {
		t.Error("nil object is not empty")
	}
}
