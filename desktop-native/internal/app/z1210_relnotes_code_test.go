package app

import "testing"

// A tag written as code in release notes is text; markup outside code
// still goes (Discord: tangcuyu).
func TestReleaseNotesKeepTagsInCode(t *testing.T) {
	for in, want := range map[string]string{
		"- 修复了以 `<barChart>`、`<pieChart>` 写的图表": "- 修复了以 `<barChart>`、`<pieChart>` 写的图表",
		"<p>Fixed <b>bold</b> and `<x/>`</p>":   "Fixed bold and `<x/>`",
		"odd ` tick <i>here</i>":                "odd ` tick here",
		"a &lt;b&gt; `<c>`":                     "a <b> `<c>`",
	} {
		if got := cvReleaseNotes(in); got != want {
			t.Errorf("cvReleaseNotes(%q) = %q, want %q", in, got, want)
		}
	}
}
