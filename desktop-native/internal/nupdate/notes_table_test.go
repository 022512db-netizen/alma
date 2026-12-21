package nupdate

import "testing"

// GitHub's Atom feed has the notes' tables as HTML; they come back as pipe
// tables, not their cells run together.
func TestHTMLNotesToMarkdownTables(t *testing.T) {
	in := `<p><strong>3. Skills rescans are cheaper.</strong></p>
<markdown-accessiblity-table><table>
<thead>
<tr>
<th></th>
<th>Before</th>
<th>After</th>
</tr>
</thead>
<tbody>
<tr>
<td>Parsing a 12 KB <code>SKILL.md</code></td>
<td>1.46 ms</td>
<td><strong>0.034 ms</strong></td>
</tr>
</tbody>
</table></markdown-accessiblity-table>
<h2>Features</h2>
<ul>
<li>One</li>
</ul>`
	want := "**3. Skills rescans are cheaper.**\n\n|  | Before | After |\n| --- | --- | --- |\n| Parsing a 12 KB `SKILL.md` | 1.46 ms | **0.034 ms** |\n\n## Features\n\n- One"
	if got := htmlNotesToMarkdown(in); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
