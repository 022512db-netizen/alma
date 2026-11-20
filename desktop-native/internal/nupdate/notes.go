package nupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// ReleasesURL lists the published releases with their notes: the GitHub
// releases of the repo the feeds are built from.
const ReleasesURL = "https://api.github.com/repos/yetone/alma-releases/releases?per_page=100"

// maxNotesVersions caps how many versions' notes one update shows.
const maxNotesVersions = 30

type release struct {
	TagName    string `json:"tag_name"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// notesSince fetches the notes of every version after from up to to,
// newest first. A feed only carries the notes of the version it offers,
// so someone several versions behind would otherwise see one version's
// changes (Discord: tangcuyu).
func (u *Updater) notesSince(ctx context.Context, from, to string) (string, error) {
	if u.NotesURL == "" {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.NotesURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := u.client().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("nupdate: %s: %s", u.NotesURL, resp.Status)
	}
	var rels []release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&rels); err != nil {
		return "", err
	}
	return mergeNotes(rels, from, to), nil
}

// mergeNotes joins the notes of the releases in (from, to], newest first,
// each under a "## <version>" heading.
func mergeNotes(rels []release, from, to string) string {
	type entry struct{ version, body string }
	var picked []entry
	seen := map[string]bool{}
	for _, r := range rels {
		v := strings.TrimPrefix(strings.TrimSpace(r.TagName), "v")
		if v == "" || r.Draft || r.Prerelease || seen[v] {
			continue
		}
		if Compare(v, from) <= 0 || Compare(v, to) > 0 {
			continue
		}
		seen[v] = true
		body := strings.TrimSpace(strings.ReplaceAll(r.Body, "\r\n", "\n"))
		picked = append(picked, entry{v, body})
	}
	sort.SliceStable(picked, func(i, j int) bool { return Compare(picked[i].version, picked[j].version) > 0 })
	if len(picked) > maxNotesVersions {
		picked = picked[:maxNotesVersions]
	}
	var b strings.Builder
	for _, e := range picked {
		body := e.body
		if first, _, _ := strings.Cut(body, "\n"); strings.TrimSpace(first) != "## "+e.version {
			body = strings.TrimSpace("## " + e.version + "\n\n" + body)
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(body)
	}
	return b.String()
}
