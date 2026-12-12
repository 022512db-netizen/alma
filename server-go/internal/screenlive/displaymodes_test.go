package screenlive

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestDisplayModesListAndSet(t *testing.T) {
	r, s, a := ctlRig(t, Options{})
	settle(t, "status", func() bool { return len(r.conn.sent("status")) > 0 })
	if st := r.conn.sent("status"); st[len(st)-1].Val("displayModes") != true {
		t.Fatal("status without displayModes:", jsonx.MarshalString(st[len(st)-1]))
	}
	modes := func(cur float64) (any, error) {
		return obj("display_id", 1.0, "modes", []any{
			obj("width", 960.0, "height", 600.0, "pixel_width", 1920.0, "pixel_height", 1200.0, "hidpi", true, "current", cur == 960),
			obj("width", 1440.0, "height", 900.0, "pixel_width", 2880.0, "pixel_height", 1800.0, "hidpi", true, "current", cur == 1440),
			obj("width", 0.0, "height", 0.0), // dropped
		}), nil
	}
	a.set("display_modes", func(*jsonx.Object) (any, error) { return modes(960) })
	s.Message([]byte(`{"type":"display_modes"}`))
	settle(t, "list", func() bool { return len(r.conn.sent("display_modes")) == 1 })
	if c := r.helper.of("display_modes")[0]; c.Args != `{"display_id":1}` {
		t.Fatal(c)
	}
	want := `{"type":"display_modes","displayId":1,"modes":[` +
		`{"width":960,"height":600,"pixelWidth":1920,"pixelHeight":1200,"hidpi":true,"current":true},` +
		`{"width":1440,"height":900,"pixelWidth":2880,"pixelHeight":1800,"hidpi":true,"current":false}]}`
	if got := jsonx.MarshalString(r.conn.sent("display_modes")[0]); got != want {
		t.Fatal(got)
	}

	a.set("set_display_mode", func(*jsonx.Object) (any, error) { return modes(1440) })
	s.Message([]byte(`{"type":"display_mode","width":1440,"height":900,"hidpi":true}`))
	settle(t, "set", func() bool { return len(r.conn.sent("display_modes")) == 2 })
	if c := r.helper.of("set_display_mode")[0]; c.Args != `{"display_id":1,"width":1440,"height":900,"hidpi":true}` {
		t.Fatal(c)
	}
	if m := r.conn.sent("display_modes")[1].Val("modes").([]any)[1]; m.(*jsonx.Object).Val("current") != true {
		t.Fatal(jsonx.MarshalString(m))
	}

	// A refused mode says why; an older helper's missing list says nothing.
	a.set("set_display_mode", func(*jsonx.Object) (any, error) {
		return nil, &HelperError{Code: "invalid_arg", Message: "display 1 has no 1×1 mode"}
	})
	s.Message([]byte(`{"type":"display_mode","width":1,"height":1}`))
	settle(t, "error", func() bool { return len(r.conn.sent("error")) == 1 })
	a.set("display_modes", func(*jsonx.Object) (any, error) {
		return nil, &HelperError{Code: "invalid_arg", Message: "unknown cmd: display_modes"}
	})
	s.Message([]byte(`{"type":"display_modes"}`))
	settle(t, "asked", func() bool { return len(r.helper.of("display_modes")) == 2 })
	s.Message([]byte(`{"type":"display_mode","width":0,"height":900}`)) // ignored
	s.mu.Lock()
	s.mu.Unlock()
	if n := len(r.conn.sent("error")); n != 1 {
		t.Fatal("errors:", n)
	}
	if n := len(r.helper.of("set_display_mode")); n != 2 {
		t.Fatal("sets:", n)
	}
}
