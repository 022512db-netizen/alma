package threads

// G330: a send with no model, or an unprefixed one, is given the model
// Node's WS handler would resolve before the driver enters it.
//
// The Telegram and Discord bridges' commitment follow-up (a reply that
// promised an action is nudged to do it) sends no model, as
// message-bridge.ts and discord-bridge.ts do: the handler resolves the
// frame's model, else the thread's, else chat.defaultModel, then an
// unprefixed one to the first provider that lists it. Go's entry took a
// send only with a model, so each follow-up woke a parked Node (or ran
// through an awake Node's prepare). Kill switch ALMA_NODE_MODEL_FILL=1.

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// modelFillInGo: G330 is on.
func modelFillInGo() bool { return os.Getenv("ALMA_NODE_MODEL_FILL") != "1" }

// modelFrame is what the fill reads of a send.
type modelFrame struct {
	Type string `json:"type"`
	Data struct {
		ThreadID string          `json:"threadId"`
		Model    json.RawMessage `json:"model"`
	} `json:"data"`
}

// withModel is msg with the model the handler would use; msg itself when
// it names a provider:model already, or when the fill leaves it to Node.
func (s *Service) withModel(msg []byte) []byte {
	if s.ModelFill == nil || !modelFillInGo() {
		return msg
	}
	var f modelFrame
	if json.Unmarshal(msg, &f) != nil || f.Type != "generate_response" || f.Data.ThreadID == "" {
		return msg
	}
	var model any
	if len(f.Data.Model) > 0 {
		v, err := jsonx.Parse(f.Data.Model)
		if err != nil {
			return msg
		}
		model = v
	}
	if m, ok := model.(string); ok && strings.Contains(m, ":") {
		return msg
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	got, ok := s.ModelFill(ctx, f.Data.ThreadID, model)
	if m, same := model.(string); !ok || got == "" || same && m == got {
		return msg
	}
	v, err := jsonx.Parse(msg)
	if err != nil {
		return msg
	}
	frame, _ := jsonx.AsObject(v)
	data, _ := jsonx.AsObject(frame.Val("data"))
	if data == nil {
		return msg
	}
	data.Set("model", got)
	log.Printf("[GoTurn] thread %s: send's model %s (as Node's handler resolves it)", f.Data.ThreadID, got)
	return jsonx.Marshal(frame)
}
