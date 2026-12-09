package herdr

// GET /api/herdr/machine/list and /api/herdr/machine/read (index.ts): the
// folders and files of another of hc's machines (`hc machine add`), read
// there through machine.exec, for the dock of a chat whose pane runs on
// it. That machine's folder is not on this computer's disk, and the same
// path here is another computer's files (Discord: yuan2514).

import (
	"bytes"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// machineReadMax is the most of a file one read carries.
const machineReadMax = 8 << 20

// MachineListScript lists dir's entries, NUL-separated, each "d/" or "f/"
// then the name; exit 3 when dir can't be entered.
func MachineListScript(dir string) string {
	return "cd -- " + machineShq(dir) + " 2>/dev/null || exit 3\n" +
		"for f in * .[!.]* ..?*; do\n" +
		"  [ -e \"$f\" ] || [ -L \"$f\" ] || continue\n" +
		"  if [ -d \"$f\" ]; then printf 'd/%s\\0' \"$f\"; else printf 'f/%s\\0' \"$f\"; fi\n" +
		"done | head -c 1048576\n"
}

// MachineReadScript prints file p; exit 3 when it is not a file, 4 when it
// is larger than max.
func MachineReadScript(p string, max int) string {
	f := machineShq(p)
	return "[ -f " + f + " ] || exit 3\n" +
		"n=$(wc -c < " + f + " | tr -d ' ')\n" +
		"[ \"$n\" -le " + strconv.Itoa(max) + " ] || exit 4\n" +
		"cat -- " + f + "\n"
}

// MachineEntry is one entry of a machine's folder.
type MachineEntry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
}

// ParseMachineList reads MachineListScript's output: folders first, then
// files, each by name.
func ParseMachineList(out []byte) []MachineEntry {
	list := []MachineEntry{}
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) < 3 || rec[1] != '/' {
			continue
		}
		list = append(list, MachineEntry{Name: string(rec[2:]), Dir: rec[0] == 'd'})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Dir != list[j].Dir {
			return list[i].Dir
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return list
}

func (s *Service) machineArgs(w http.ResponseWriter, r *http.Request, key string) (MachineExec, string, string, bool) {
	q := r.URL.Query()
	machine, p := q.Get("machine"), q.Get(key)
	if machine == "" || !path.IsAbs(p) {
		rpcError(w, r, http.StatusBadRequest, "bad_request", "machine and an absolute "+key+" are required")
		return nil, "", "", false
	}
	exec := s.Runtime.Router.machineExec()
	if exec == nil {
		rpcError(w, r, http.StatusServiceUnavailable, "unavailable", "herdr-core is not running")
		return nil, "", "", false
	}
	return exec, machine, p, true
}

func (s *Service) machineList(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	exec, machine, dir, ok := s.machineArgs(w, r, "dir")
	if !ok {
		return nil
	}
	res, err := exec(machine, MachineListScript(dir), 20)
	switch {
	case err != nil:
		rpcError(w, r, http.StatusBadGateway, "unavailable", err.Error())
	case res.Code == 3:
		rpcError(w, r, http.StatusNotFound, "not_found", "no such folder")
	default:
		httpx.JSON(w, r, http.StatusOK, map[string]any{"entries": ParseMachineList(res.Stdout)})
	}
	return nil
}

func (s *Service) machineRead(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	exec, machine, p, ok := s.machineArgs(w, r, "path")
	if !ok {
		return nil
	}
	res, err := exec(machine, MachineReadScript(p, machineReadMax), 60)
	switch {
	case err != nil:
		rpcError(w, r, http.StatusBadGateway, "unavailable", err.Error())
	case res.Code == 3:
		rpcError(w, r, http.StatusNotFound, "not_found", "no such file")
	case res.Code == 4:
		rpcError(w, r, http.StatusRequestEntityTooLarge, "too_large", "the file is too large")
	case res.Code != 0:
		rpcError(w, r, http.StatusBadGateway, "unavailable", "could not read the file")
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(len(res.Stdout)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(res.Stdout)
	}
	return nil
}
