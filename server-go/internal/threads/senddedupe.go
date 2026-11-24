package threads

// A client send is taken once per (thread, optimisticId) — electron/send-dedupe.ts.
//
// Every client stamps a send with userMessageMetadata.optimisticId and keeps
// its bubble until a row carrying that id is echoed. When the echo was slow
// (a long thread whose turn prepared for half a minute), a client sent the
// same frame again after 15s; each copy was claimed as a fold on the now-busy
// thread and became a steer (or a background run on the personal main
// conversation): one message, the same work done two or three times
// (Discord: pseudoyu, 0.4.1082).
//
// Go sees every client frame first. A repeat of a send it already took, while
// the thread is busy, is never claimed, never queued behind a control and never served as a steer
// in Go (serveSteer would write its row): it goes to Node unclaimed, whose
// handler drops it and answers the sender with the original row's
// message_added (answerDuplicateSend), the acknowledgement it waited for.
// A send whose claim ends in "error", or that never reached Node, is
// forgotten: a resend of it is a new send. Node decides in the end
// (answerDuplicateSend): a repeat is dropped when a row carries its id, or
// when Node took it and the thread is still busy; otherwise it runs.

import (
	"encoding/json"
	"strings"
	"sync"
	"time"
)

// sendDedupeTTL is SEND_DEDUPE_TTL_MS: far past any client's resend window.
const sendDedupeTTL = 30 * time.Minute

const sendDedupeMax = 5000

type sendKey struct{ threadID, optimisticID string }

type sendDedupe struct {
	mu     sync.Mutex
	now    func() time.Time
	taken  map[sendKey]time.Time
	claims map[string]sendKey // claim id → the send it was taken for
}

func (d *sendDedupe) clock() time.Time {
	if d.now != nil {
		return d.now()
	}
	return time.Now()
}

// seen: the send was taken within the TTL.
func (d *sendDedupe) seen(k sendKey) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	at, ok := d.taken[k]
	if !ok {
		return false
	}
	if d.clock().Sub(at) > sendDedupeTTL {
		delete(d.taken, k)
		return false
	}
	return true
}

func (d *sendDedupe) take(k sendKey, claimID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.clock()
	if d.taken == nil {
		d.taken = map[sendKey]time.Time{}
		d.claims = map[string]sendKey{}
	}
	if len(d.taken) >= sendDedupeMax {
		for key, at := range d.taken {
			if now.Sub(at) > sendDedupeTTL {
				delete(d.taken, key)
			}
		}
		if len(d.taken) >= sendDedupeMax {
			d.taken = map[sendKey]time.Time{}
		}
		for id, key := range d.claims {
			if _, ok := d.taken[key]; !ok {
				delete(d.claims, id)
			}
		}
	}
	d.taken[k] = now
	if claimID != "" {
		d.claims[claimID] = k
	}
}

// claimEnded: Node ended the send's claim; with "error" it wrote nothing.
func (d *sendDedupe) claimEnded(claimID, outcome string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	k, ok := d.claims[claimID]
	if !ok {
		return
	}
	delete(d.claims, claimID)
	if outcome == "error" || outcome == "not sent" {
		delete(d.taken, k)
	}
}

// sendKeyOf is the frame's (thread, optimistic id) when it is a plain new
// message (sendOptimisticId): a generate_response / steer_generation with a
// user message, no retry / edit / regenerate, and an optimistic id.
func sendKeyOf(msg []byte) (sendKey, bool) {
	var f struct {
		Type string `json:"type"`
		Data struct {
			ThreadID            string          `json:"threadId"`
			UserMessage         json.RawMessage `json:"userMessage"`
			RetryOfMessageID    json.RawMessage `json:"retryOfMessageId"`
			ReplaceMessageID    json.RawMessage `json:"replaceMessageId"`
			Regenerate          json.RawMessage `json:"regenerate"`
			UserMessageMetadata json.RawMessage `json:"userMessageMetadata"`
		} `json:"data"`
	}
	if json.Unmarshal(msg, &f) != nil || f.Type != "generate_response" && f.Type != "steer_generation" {
		return sendKey{}, false
	}
	d := f.Data
	if d.ThreadID == "" || !truthy(d.UserMessage) || truthy(d.RetryOfMessageID) || truthy(d.ReplaceMessageID) || string(d.Regenerate) == "true" {
		return sendKey{}, false
	}
	var meta struct {
		OptimisticID any `json:"optimisticId"`
	}
	if json.Unmarshal(d.UserMessageMetadata, &meta) != nil {
		return sendKey{}, false
	}
	id, _ := meta.OptimisticID.(string)
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 200 {
		return sendKey{}, false
	}
	return sendKey{threadID: d.ThreadID, optimisticID: id}, true
}
