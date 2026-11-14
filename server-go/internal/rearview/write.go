package rearview

// POST /api/rearview/ack and /api/rearview/freeze (RearviewLedger.ackMilestone
// and .freeze).
//
// Node's turns stay the ledger's only line writer. These two routes write
// only meta.json's ackedMilestone and a snapshot file: the bridge's flush
// first writes the queued lines out and answers the in-memory count and
// lastMilestone, as Node's own ack and freeze read them. Node's flush keeps
// an ackedMilestone it finds in meta.json (electron/rearview.ts), so an ack
// written here survives the next flush.
//
// Defers, where Node's answer is not reproduced:
//   - everything the read routes defer on (no bridge, a disabled ledger, a
//     ledger or meta file that is not valid UTF-8);
//   - a meta.json that is not a JSON object (Node's best-effort ack skips
//     or rewrites it in ways not worth copying);
//   - a freeze body that is not empty and not a JSON object.

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// now is replaced in tests.
var now = time.Now

// ackMeta is ackMilestone after the flush: meta.json's keys kept, count,
// lastMilestone and ackedMilestone set from the ledger's memory.
func ackMeta(st State) error {
	p := filepath.Join(st.Dir, "meta.json")
	meta := jsonx.NewObject()
	text, missing, err := readText(p)
	if err != nil {
		return err
	}
	if !missing {
		v, err := jsonx.Parse([]byte(text))
		if err != nil {
			return errDefer
		}
		o, ok := jsonx.AsObject(v)
		if !ok {
			return errDefer
		}
		meta = o
	}
	meta.Set("count", st.Count)
	meta.Set("lastMilestone", st.LastMilestone)
	meta.Set("ackedMilestone", st.LastMilestone)
	// Best effort, as in Node: a failed write still answers ok.
	_ = os.WriteFile(p, jsonx.Marshal(meta), 0o644)
	return nil
}

func (s *Service) ack(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	st, err := s.sync(r)
	if err != nil {
		return err
	}
	if err := ackMeta(st); err != nil {
		return err
	}
	res := jsonx.NewObject()
	res.Set("ok", true)
	httpx.JSON(w, r, http.StatusOK, res)
	return nil
}

// field is `${e[k]}`.
func field(e *jsonx.Object, k string) string {
	v, ok := e.Get(k)
	if !ok {
		return "undefined"
	}
	return jsonx.ToString(v)
}

func (s *Service) freeze(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	var only map[string]bool
	if len(body) > 0 || over {
		b, ok := httpx.JSONBody(r, body, over)
		if !ok {
			return errDefer
		}
		if arr, ok := b.Val("onlyMarks").([]any); ok {
			for _, m := range arr {
				if ms, ok := m.(string); ok && (ms == "✓" || ms == "!" || ms == "?") {
					if only == nil {
						only = map[string]bool{}
					}
					only[ms] = true
				}
			}
		}
	}
	st, err := s.sync(r)
	if err != nil {
		return err
	}
	entries, err := readEntries(st.Dir, 1000000)
	if err != nil {
		return err
	}
	var body2 []byte
	n := 0
	for i := len(entries) - 1; i >= 0; i-- { // chronological
		e := entries[i]
		if only != nil {
			m, _ := e.Val("m").(string)
			if !only[m] {
				continue
			}
		}
		if n > 0 {
			body2 = append(body2, '\n')
		}
		body2 = append(body2, field(e, "t")+" "+field(e, "i")+" "+field(e, "c")+" "+field(e, "m")...)
		n++
	}
	body2 = append(body2, '\n')
	dir := filepath.Join(st.Dir, "snapshots")
	t := now()
	file := filepath.Join(dir, "rearview-"+t.UTC().Format("2006-01-02")+"-"+strconv.FormatInt(t.UnixMilli(), 36)+".txt")
	header := "# Alma 倒后镜快照 / Rearview snapshot\n# " + strconv.Itoa(n) + " lines. Columns: time(minute) id chain mark.\n# Contains ONLY predefined system waypoints — no prompts, names, arguments, outputs or identity.\n"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		httpx.Error(w, r, http.StatusInternalServerError, errMessage(err))
		return nil
	}
	if err := os.WriteFile(file, append([]byte(header), body2...), 0o644); err != nil {
		httpx.Error(w, r, http.StatusInternalServerError, errMessage(err))
		return nil
	}
	_ = ackMeta(st)
	res := jsonx.NewObject()
	res.Set("path", file)
	res.Set("lines", float64(n))
	httpx.JSON(w, r, http.StatusOK, res)
	return nil
}

// errMessage is close to Node's fs error text ("EACCES: permission denied, open '…'").
func errMessage(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error() + ", " + pe.Op + " '" + pe.Path + "'"
	}
	return err.Error()
}
