package threads

// go-bridge(turns) B25: Go writes the new rows of a Go-bridged turn (PLAN.md
// "B25 design"). Node sends, on the bridge socket,
//
//	{"type":"__alma_go","op":"row_insert","reqId":"…","threadId":"…","row":{…},
//	 "replaceAt":"…","appendToActivePath":bool,"userParticipation":bool,"role":"…"}
//
// and Go answers once its transaction committed or rolled back:
//
//	{"type":"__alma_go","op":"row_inserted","reqId":"…","ok":true}
//	{"type":"__alma_go","op":"row_inserted","reqId":"…","ok":false,"defer":true,"error":"…"}
//
// On anything but ok Node runs its own addMessage (idempotent by the primary
// key: see internal/msgtree).

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgtree"
)

type rowInsertFrame struct {
	ReqID string `json:"reqId"`
	msgtree.Request
}

type rowInsertedFrame struct {
	Type  string `json:"type"`
	Op    string `json:"op"`
	ReqID string `json:"reqId"`
	OK    bool   `json:"ok"`
	Defer bool   `json:"defer,omitempty"`
	Error string `json:"error,omitempty"`
}

const rowInsertTimeout = 10 * time.Second

// onRowInsert runs one row_insert off the upstream read goroutine.
func (s *Service) onRowInsert(msg []byte) {
	var f rowInsertFrame
	if err := json.Unmarshal(msg, &f); err != nil || f.ReqID == "" {
		log.Printf("[msgtree] bad row_insert frame: %v", err)
		return
	}
	go func() {
		out := rowInsertedFrame{Type: "__alma_go", Op: "row_inserted", ReqID: f.ReqID}
		err := s.insertRow(f.Request)
		switch {
		case err == nil:
			out.OK = true
		case errors.Is(err, msgtree.ErrDefer):
			out.Defer = true
			out.Error = err.Error()
		default:
			out.Defer = true
			out.Error = err.Error()
			log.Printf("[msgtree] thread %s: row %s: %v — Node writes it", f.ThreadID, f.Row.ID, err)
		}
		if out.OK {
			ctHoldUserRow(f)
		}
		ctx, cancel := context.WithTimeout(context.Background(), rowInsertTimeout)
		defer cancel()
		if err := s.Channel.SendUpstream(ctx, jsonx.Marshal(out)); err != nil {
			log.Printf("[msgtree] row_inserted %s: %v", f.ReqID, err)
		}
	}()
}

// ctRowHold (contract tests only, B26): ALMA_CT_ROW_HOLD_MS holds Go's answer
// for a committed user row whose message carries ctHoldMarker, so a test
// can act inside the window between a send's user-row write and its turn
// start. Unset (every real launch): no hold.
var ctRowHold = func() time.Duration {
	ms, err := strconv.Atoi(os.Getenv("ALMA_CT_ROW_HOLD_MS"))
	if err != nil || ms <= 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}()

const ctHoldMarker = "ct-hold-user-row"

func ctHoldUserRow(f rowInsertFrame) {
	if ctRowHold == 0 || f.Role != "user" || !strings.Contains(f.Row.Message, ctHoldMarker) {
		return
	}
	log.Printf("[msgtree] thread %s: test hold %v on user row %s", f.ThreadID, ctRowHold, f.Row.ID)
	time.Sleep(ctRowHold)
}

// ctHoldGenSet (contract tests only, B31): a gen set frame Node marked
// ctHold (its send carried "ct-hold-gen-set") is applied ALMA_CT_ROW_HOLD_MS
// late, so a test can act between Node's set and Go's ack. It holds the
// upstream reader: every frame after it waits too, the ack order is kept.
func ctHoldGenSet(threadID string) {
	if ctRowHold == 0 {
		return
	}
	log.Printf("[ct] gen set thread %s held %v before Go applies it", threadID, ctRowHold)
	time.Sleep(ctRowHold)
}

func (s *Service) insertRow(req msgtree.Request) error {
	if s.ctl == nil || s.ctl.DB == nil || s.ctl.DB() == nil {
		return msgtree.ErrDefer // not TURNS mode: Node writes as before
	}
	ctx, cancel := context.WithTimeout(context.Background(), rowInsertTimeout)
	defer cancel()
	return msgtree.Insert(ctx, s.ctl.DB(), req)
}
