package app

import (
	"encoding/csv"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// CSV and TSV files preview as a table, under the same Preview | Code
// switch a Markdown file has, Code being the text (and Edit) as before.
// The delimiter is found, not assumed: a CSV saved where the decimal mark
// is a comma is split on semicolons (T3Code #36738).

// ux23CsvRows caps the rows read: the table is a preview, not the file.
const ux23CsvRows = 20000

type ux23Csv struct {
	src *api.ArtFileContent // the content parsed
	pv  *apPrev
}

// artIsDelimited reports whether the file previews as a table.
func artIsDelimited(p string) bool {
	switch artExt(p) {
	case "csv", "tsv":
		return true
	}
	return false
}

// ux23Delimiter is the separator of text: tab for a TSV; otherwise the
// one of , ; tab | that splits the first lines most often into the same
// number of fields more than one.
func ux23Delimiter(text, ext string) rune {
	if ext == "tsv" {
		return '\t'
	}
	lines := strings.SplitN(text, "\n", 12)
	if len(lines) > 10 {
		lines = lines[:10]
	}
	best, bestScore := ',', 0
	for _, d := range []rune{',', ';', '\t', '|'} {
		counts := map[int]int{}
		for _, l := range lines {
			if strings.TrimSpace(l) == "" {
				continue
			}
			if n := ux23Fields(l, d); n > 1 {
				counts[n]++
			}
		}
		score := 0
		for _, k := range counts {
			score = max(score, k)
		}
		if score > bestScore {
			best, bestScore = d, score
		}
	}
	return best
}

// ux23Fields counts the fields of one line split on d, quotes kept whole.
func ux23Fields(line string, d rune) int {
	n, quoted := 1, false
	for _, r := range line {
		switch {
		case r == '"':
			quoted = !quoted
		case r == d && !quoted:
			n++
		}
	}
	return n
}

// ux23ParseDelimited reads text into one sheet named name.
func ux23ParseDelimited(text, ext, name string) *apXlsx {
	text = strings.TrimPrefix(text, "\ufeff")
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = ux23Delimiter(text, ext)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	s := &apSheet{name: name}
	for len(s.rows) < ux23CsvRows {
		rec, err := r.Read()
		if err != nil {
			if _, ok := err.(*csv.ParseError); ok {
				continue
			}
			break
		}
		s.rows = append(s.rows, rec)
		s.cols = max(s.cols, len(rec))
	}
	for i, row := range s.rows {
		if len(row) < s.cols {
			s.rows[i] = append(row, make([]string, s.cols-len(row))...)
		}
	}
	return &apXlsx{sheets: []*apSheet{s}}
}

// ux23CsvView is the Preview side: the spreadsheet preview's table.
func (a *App) ux23CsvView(c *ui.Context, p *theme.Palette, s *artState) {
	st := &s.files
	v := &st.view
	if st.csv == nil || st.csv.src != v.content || st.csv.pv.path != v.path {
		xl := ux23ParseDelimited(v.content.Content, artExt(v.path), path.Base(strings.ReplaceAll(v.path, "\\", "/")))
		st.csv = &ux23Csv{src: v.content, pv: &apPrev{ws: s.wsID, path: v.path, kind: artKindExcel, xl: xl}}
	}
	ui.Column(c.Key("ux23-csv")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		a.apXlsxView(c, p, st.csv.pv)
	})
}
