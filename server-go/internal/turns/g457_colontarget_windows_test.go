package turns

import "testing"

// G457: a write target with a colon past its drive (an NTFS stream, a URL
// taken for a path) is placed in Go as path.win32 does (Node 22): the colon
// is a plain character of its segment. A device-name segment stays Node's.
func TestG457ColonTarget(t *testing.T) {
	const root = `C:\ws\proj`
	for target, want := range map[string]struct {
		in  bool
		why string
	}{
		`foo:bar`:                  {true, ""},
		`a\b:c.txt`:                {true, ""},
		`C:\ws\proj\f:s`:           {true, ""},
		`C:\other\f:s`:             {false, ""},
		`..\x:y`:                   {false, ""},
		`.\x:y`:                    {true, ""},
		`dir/file:Zone.Identifier`: {true, ""},
		`ab:`:                      {true, ""},
		`C:\ws\proj\..\proj\a:b`:   {true, ""},
		`http://example.invalid/x`: {true, ""},
		`x\..\..\a:b`:              {false, ""},
		`C:sub\a:b`:                {true, ""},
		`nul:`:                     {false, "device name"},
		`aux.txt:x`:                {false, "device name"},
		`con`:                      {false, "device name"},
		`C:\ws\proj\com1:s`:        {false, "device name"},
		`a\nul.txt`:                {false, "device name"},
		`notcon:x`:                 {true, ""},
	} {
		in, why := win32InWorkspaceWhy(target, root)
		if in != want.in || why != want.why {
			t.Errorf("%s: in %v why %q, want %v %q", target, in, why, want.in, want.why)
		}
	}
	// a workspace with a colon past its drive is still Node's
	if _, why := win32InWorkspaceWhy("a", `C:\ws:x`); why != "root" {
		t.Errorf("root: %q", why)
	}
}
