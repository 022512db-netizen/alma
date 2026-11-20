package threads

// Turn begin S4a (PLAN.md "S4"): the user row a Go turn begins with is
// saved by Go. Node's prepareTurn sends, on the bridge socket,
//
//	{"type":"__alma_go","op":"user_save","reqId":"…","threadId":"…",
//	 "message":"<JSON.stringify({id,role,parts})>","metadata":"<JSON>",
//	 "replaceMessageId":"…","userParticipation":bool}
//
// and Go answers once the row is committed (or not):
//
//	{"type":"__alma_go","op":"user_saved","reqId":"…","ok":true,"id":"…","broadcast":bool}
//	{"type":"__alma_go","op":"user_saved","reqId":"…","ok":false,"fallback":"…"}
//
// With broadcast, Go indexed the row and pushed its message_added on this
// socket before the answer, so Node's handler sends it to the clients
// first. ok:false: nothing was written, Node saves the row as before.

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// UserSaveFunc saves a user_save frame's row (threadshttp.SaveTurnUser).
// push sends a thread-sync broadcast on the bridge socket; committed runs
// after the row's commit, before anything is broadcast.
type UserSaveFunc func(ctx context.Context, in *jsonx.Object, push func(ctx context.Context, typ string, data any) error, committed func(threadID, rowID, message string)) *jsonx.Object

// onUserSave runs one user_save off the upstream read goroutine.
func (s *Service) onUserSave(msg []byte) {
	v, err := jsonx.Parse(msg)
	in, ok := jsonx.AsObject(v)
	reqID, _ := in.Val("reqId").(string)
	if err != nil || !ok || reqID == "" {
		log.Printf("[turns-s4] bad user_save frame: %v", err)
		return
	}
	go func() {
		var out *jsonx.Object
		if s.UserSave != nil && s.ctl != nil {
			ctx, cancel := context.WithTimeout(context.Background(), rowInsertTimeout)
			out = s.UserSave(ctx, in, func(ctx context.Context, typ string, data any) error {
				// The envelope is a struct (encoding/json), which writes a
				// *jsonx.Object as {}: hand it the row's jsonx text.
				return s.Broadcast(ctx, typ, json.RawMessage(jsonx.Marshal(data)), nil)
			}, ctHoldUserText)
			cancel()
		}
		if out == nil {
			out = jsonx.NewObject()
			out.Set("ok", false)
			out.Set("fallback", "off")
		}
		frame := jsonx.NewObject()
		frame.Set("type", "__alma_go")
		frame.Set("op", "user_saved")
		frame.Set("reqId", reqID)
		for _, k := range out.Keys() {
			frame.Set(k, out.Val(k))
		}
		ctx, cancel := context.WithTimeout(context.Background(), rowInsertTimeout)
		defer cancel()
		if err := s.Channel.SendUpstream(ctx, jsonx.Marshal(frame)); err != nil {
			log.Printf("[turns-s4] user_saved %s: %v", reqID, err)
		}
	}()
}

// ctHoldUserText is ctHoldUserRow for a row Go saved itself (S4a).
func ctHoldUserText(threadID, rowID, message string) {
	if ctRowHold == 0 || !strings.Contains(message, ctHoldMarker) {
		return
	}
	log.Printf("[msgtree] thread %s: test hold %v on user row %s", threadID, ctRowHold, rowID)
	time.Sleep(ctRowHold)
}
