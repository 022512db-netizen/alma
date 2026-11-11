package parser

import "testing"

func alerts(d *Document) (out []string) {
	for j := 1; j < d.Len(); j++ {
		if b := d.Block(j); b.Kind == Quote {
			out = append(out, b.Alert)
		}
	}
	return out
}

func TestAlerts(t *testing.T) {
	d := Parse("> [!NOTE]\n> Read this.\n\n> [!warning]  \n> Careful.\n\n> [!NOTE] not alone\n\n> plain\n")
	got := alerts(d)
	want := []string{"note", "warning", "", ""}
	if len(got) != len(want) {
		t.Fatalf("quotes %q, want %q", got, want)
	}
	for k := range want {
		if got[k] != want[k] {
			t.Fatalf("quotes %q, want %q", got, want)
		}
	}
	// The marker line is not the quote's text.
	q := 1
	if d.Block(q+1).Kind != Paragraph || d.Lines(q+1) != "Read this.\n" {
		t.Fatalf("first alert's paragraph %q", d.Lines(q+1))
	}
}

func TestAlertStreaming(t *testing.T) {
	d := New(Default)
	src := "> [!TIP]\n> Use it.\n"
	for k := 0; k < len(src); k++ {
		d.Append(src[k : k+1])
	}
	if got := alerts(d); len(got) != 1 || got[0] != "tip" {
		t.Fatalf("streamed quotes %q", got)
	}
}
