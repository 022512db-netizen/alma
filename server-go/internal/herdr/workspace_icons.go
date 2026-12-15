package herdr

// GET /api/herdr/workspace-icons (index.ts, project-icon.ts): each
// workspace's own logo, found in the folder its panes are in, for the
// Agents screen's cards. { icons: { [workspace_id]: data:image/png URL },
// custom: [workspace_id] }, a workspace with no logo left out; an icon
// someone chose wins over the one found.

import (
	"net/http"
	"sync"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/projecticon"
)

type iconState struct {
	once  sync.Once
	icons *projecticon.Icons
}

// projectIcons is index.ts projectIcons: this machine's folders from its
// disk, another of hc's machines' through machine.exec, none without hc.
func (s *Service) projectIcons() *projecticon.Icons {
	s.icons.once.Do(func() {
		if s.icons.icons != nil {
			return
		}
		rt := s.Runtime
		s.icons.icons = &projecticon.Icons{FilesOn: func(machine string) projecticon.Files {
			if machine == "" {
				return projecticon.Local{Home: rt.Router.home}
			}
			exec := rt.Router.machineExec()
			if exec == nil {
				return nil
			}
			return projecticon.Machine{Machine: machine, Exec: func(m, line string, timeoutS int) (int, []byte, error) {
				res, err := exec(m, line, timeoutS)
				return res.Code, res.Stdout, err
			}}
		}}
	})
	return s.icons.icons
}

// PaneSpaces is paneSpaces(): each workspace's configured folder when set,
// else its panes' folders, and the machine each is on ("" for this one).
func (r *Runtime) PaneSpaces() []projecticon.PaneSpace {
	snap := r.snapshot()
	panes := asAnyList(ccGet(snap, "panes"))
	configured := map[string]bool{}
	var out []projecticon.PaneSpace
	for _, v := range asAnyList(ccGet(snap, "workspaces")) {
		w := objOf(v)
		if w == nil || !jsonx.Truthy(w.Val("workspace_id")) {
			continue
		}
		id := jsonx.ToString(w.Val("workspace_id"))
		folder, _ := strAt(w, "folder")
		if folder == "" {
			if wt := objOf(w.Val("worktree")); wt != nil {
				folder, _ = strAt(wt, "checkout_path")
				if folder == "" {
					folder, _ = strAt(wt, "repo_root")
				}
			}
		}
		if folder == "" {
			continue
		}
		configured[id] = true
		machine, _ := strAt(w, "machine")
		if machine == "" {
			if _, _, isWsl := wslGuestFolder(folder); !isWsl {
				for _, pv := range panes {
					p := objOf(pv)
					if p == nil || p.Val("workspace_id") != id {
						continue
					}
					pid, isID := strAt(p, "pane_id")
					if !isID {
						continue
					}
					if address := r.Router.remoteAddress(pid); address != "" {
						machine = MachineOf(address)
					}
					break
				}
			}
		}
		out = append(out, projecticon.PaneSpace{Workspace: id, Cwd: folder, Machine: machine})
	}
	for _, v := range panes {
		p := objOf(v)
		if p == nil || !jsonx.Truthy(p.Val("cwd")) || !jsonx.Truthy(p.Val("workspace_id")) {
			continue
		}
		id := jsonx.ToString(p.Val("workspace_id"))
		if configured[id] {
			continue
		}
		machine := ""
		if address := r.Router.remoteAddress(jsonx.ToString(p.Val("pane_id"))); address != "" {
			machine = MachineOf(address)
		}
		out = append(out, projecticon.PaneSpace{Workspace: id, Cwd: jsonx.ToString(p.Val("cwd")), Machine: machine})
	}
	return out
}

func (s *Service) workspaceIcons(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	icons := jsonx.NewObject()
	for _, e := range s.projectIcons().ForPanes(s.Runtime.PaneSpaces()) {
		icons.Set(e.Workspace, e.URL)
	}
	// An icon someone chose wins over the one found (custom_icons.go).
	custom := s.customIconsAll()
	ids := []any{}
	for _, k := range custom.Keys() {
		icons.Set(k, custom.Val(k))
		ids = append(ids, k)
	}
	httpx.JSON(w, r, http.StatusOK, obj("icons", icons, "custom", ids))
	return nil
}
