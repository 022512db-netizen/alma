package web

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func TestFileDialogAccept(t *testing.T) {
	cases := []struct {
		name    string
		filters []platform.FileFilter
		want    string
	}{
		{"empty", nil, ""},
		{"extensions normalized and deduped", []platform.FileFilter{
			{Name: "Images", Extensions: []string{"PNG", ".jpg", "*.jpeg", "png"}},
			{Name: "Docs", Extensions: []string{"pdf", " .md "}},
		}, ".png,.jpg,.jpeg,.pdf,.md"},
		{"wildcard clears accept", []platform.FileFilter{
			{Name: "Images", Extensions: []string{"png"}},
			{Name: "All", Extensions: []string{"*"}},
		}, ""},
		{"star dot star clears accept", []platform.FileFilter{
			{Name: "All", Extensions: []string{"*.*"}},
		}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := fileDialogAccept(tc.filters); got != tc.want {
				t.Fatalf("fileDialogAccept() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSaveDialogName(t *testing.T) {
	if got := saveDialogName("/Users/a/Downloads/report.pdf", nil); got != "report.pdf" {
		t.Fatalf("got %q", got)
	}
	if got := saveDialogName(`C:\Users\a\Downloads\chart.png`, nil); got != "chart.png" {
		t.Fatalf("got %q", got)
	}
	if got := saveDialogName("", []platform.FileFilter{{Extensions: []string{"csv"}}}); got != "download.csv" {
		t.Fatalf("got %q", got)
	}
	if got := saveDialogName("notes", []platform.FileFilter{{Extensions: []string{".md"}}}); got != "notes.md" {
		t.Fatalf("got %q", got)
	}
}
