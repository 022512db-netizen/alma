package app

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Files dragged from Finder or Explorer onto the Files tree upload into the
// workspace: on a folder's row into that folder, on a file's row into the
// file's folder, anywhere else into the root. A remote workspace's files
// go to its host through that server (Discord: starryard).

// artDropMaxFiles and artDropMaxBytes bound one drop (the server takes a
// file of up to 100 MB).
const (
	artDropMaxFiles = 2000
	artDropMaxBytes = 100 << 20
)

// artDropJob is one upload: a local file to a workspace path, or a folder
// to make (an empty one, which no file would make).
type artDropJob struct {
	local  string
	rel    string
	dir    bool
	unique bool
}

// artDropJobs lists the uploads that drop paths into the workspace folder
// dir. A dropped file keeps a file of its name ("name 2.ext", the server's
// rule); a dropped folder whose name taken() says is in use goes in as
// "name 2", and so on, so it never merges into one already there.
func artDropJobs(dir string, paths []string, taken func(rel string) bool) ([]artDropJob, error) {
	var jobs []artDropJob
	add := func(j artDropJob) error {
		if len(jobs) >= artDropMaxFiles {
			return fmt.Errorf("%s", i18n.T("fileExplorer.dropTooMany", "Too many files to upload at once (at most {{count}})", "count", fmt.Sprint(artDropMaxFiles)))
		}
		jobs = append(jobs, j)
		return nil
	}
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		name := filepath.Base(p)
		if !st.IsDir() {
			if err := artDropCheckSize(name, st.Size()); err != nil {
				return nil, err
			}
			if err := add(artDropJob{local: p, rel: artJoin(dir, name), unique: true}); err != nil {
				return nil, err
			}
			continue
		}
		top := artJoin(dir, name)
		for n := 2; taken != nil && taken(top); n++ {
			top = artJoin(dir, fmt.Sprintf("%s %d", name, n))
		}
		err = filepath.WalkDir(p, func(f string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Name() == ".DS_Store" {
				return nil
			}
			rel, err := filepath.Rel(p, f)
			if err != nil {
				return err
			}
			to := top
			if rel != "." {
				to = path.Join(top, filepath.ToSlash(rel))
			}
			switch {
			case d.IsDir():
				if artDirEmpty(f) {
					return add(artDropJob{rel: to, dir: true})
				}
				return nil
			case d.Type().IsRegular():
				info, err := d.Info()
				if err != nil {
					return err
				}
				if err := artDropCheckSize(d.Name(), info.Size()); err != nil {
					return err
				}
				return add(artDropJob{local: f, rel: to})
			}
			return nil // a link or a device: not copied
		})
		if err != nil {
			return nil, err
		}
	}
	return jobs, nil
}

func artDropCheckSize(name string, size int64) error {
	if size > artDropMaxBytes {
		return fmt.Errorf("%s", i18n.T("fileExplorer.dropTooBig", "{{name}} is over 100 MB", "name", name))
	}
	return nil
}

func artDirEmpty(dir string) bool {
	es, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range es {
		if e.Name() != ".DS_Store" {
			return false
		}
	}
	return true
}

// artTreeHas reports whether rel is a node of the loaded tree.
func artTreeHas(nodes []*api.ArtFileNode, rel string) bool {
	for _, n := range nodes {
		if n.Path == rel {
			return true
		}
		if n.Type == "directory" && len(n.Children) > 0 && len(rel) > len(n.Path) && rel[:len(n.Path)+1] == n.Path+"/" {
			return artTreeHas(n.Children, rel)
		}
	}
	return false
}

// artDropFiles uploads paths into the workspace folder dir off the UI
// thread, then opens dir, refreshes the tree and selects what came in.
func (a *App) artDropFiles(s *artState, dir string, paths []string) {
	c, id := s.cl(a), s.wsID
	if c == nil || id == "" || len(paths) == 0 {
		return
	}
	st := &s.files
	tree := st.tree
	jobs, err := artDropJobs(dir, paths, func(rel string) bool { return artTreeHas(tree, rel) })
	if err != nil {
		a.showError(err.Error())
		return
	}
	if len(jobs) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(artCtx(a), 10*time.Minute)
		defer cancel()
		var first string
		err := artRunDrop(ctx, c, id, jobs, func(rel string) {
			if first == "" {
				first = rel
			}
		})
		a.update(func() {
			if s.wsID != id {
				return
			}
			if err != nil {
				a.showError(err.Error())
			}
			if dir != "" {
				st.expanded[dir] = true
			}
			if first != "" && len(paths) == 1 {
				st.selected, st.reveal = artDropTop(dir, first), artDropTop(dir, first)
			}
			a.artLoadTree(s)
		})
	}()
}

// artRunDrop runs the uploads in order; done gets each path written.
func artRunDrop(ctx context.Context, c *api.Client, id string, jobs []artDropJob, done func(rel string)) error {
	for _, j := range jobs {
		if j.dir {
			if err := c.ArtMkdir(ctx, id, j.rel); err != nil {
				return err
			}
			done(j.rel)
			continue
		}
		f, err := os.Open(j.local)
		if err != nil {
			return err
		}
		rel, err := c.ArtUpload(ctx, id, j.rel, j.unique, f)
		f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(j.local), err)
		}
		done(rel)
	}
	return nil
}

// artDropTop is the entry of dir that rel is in or is.
func artDropTop(dir, rel string) string {
	r := rel
	if dir != "" {
		r = rel[len(dir)+1:]
	}
	if i := strings.IndexByte(r, '/'); i >= 0 {
		r = r[:i]
	}
	return artJoin(dir, r)
}
