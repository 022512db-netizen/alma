package app

import "testing"

func TestBdBoardBodyProject(t *testing.T) {
	proj := func(f bdForm, creating, was bool) (any, bool) {
		v, ok := bdBoardBody(&f, "b", creating, was)["project"]
		return v, ok
	}
	cases := []struct {
		name          string
		f             bdForm
		creating, was bool
		want          any // nil = left out
	}{
		{"new, off", bdForm{place: "/u/code/alma"}, true, false, nil},
		{"new, on", bdForm{place: "/u/code/alma", project: true}, true, false, true},
		{"new, on in a workspace", bdForm{place: "alma", project: true}, true, false, true},
		{"new, on without a place", bdForm{project: true}, true, false, nil},
		{"edit, unchanged on", bdForm{place: "alma", project: true}, false, true, nil},
		{"edit, unchanged off", bdForm{place: "alma"}, false, false, nil},
		{"edit, turned on", bdForm{place: "alma", project: true}, false, false, true},
		{"edit, turned off", bdForm{place: "alma"}, false, true, false},
		{"edit, turned off and place cleared", bdForm{}, false, true, false},
		{"edit, turned on without a place", bdForm{project: true}, false, false, nil},
	}
	for _, c := range cases {
		v, ok := proj(c.f, c.creating, c.was)
		if c.want == nil {
			if ok {
				t.Errorf("%s: project = %v, want it left out", c.name, v)
			}
			continue
		}
		if !ok || v != c.want {
			t.Errorf("%s: project = %v (sent %v), want %v", c.name, v, ok, c.want)
		}
	}
}
