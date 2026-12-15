package turns

// G282 (PLAN.md): the image-rejection retry of a Node-less turn. Node's
// finalizeTurnError (and finalizeTurn's captured stream error) throws
// IMAGE_INPUT_REJECTED when an attempt that sent inline images was refused
// for them (imageRejectionError): the model is remembered for the session
// (imageRejectingModels) and the retry shell's backoff runs the next attempt,
// whose prepare reads the model's vision as false and withholds the images.
// A suspicion that rests on a status alone is cleared when the image-free
// attempt fails the same way, and kept when an attempt goes through.
//
// Kill switch ALMA_NODE_LOCAL_IMAGE_REJECT=1: the error ends the turn as
// before.

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/visionmem"
)

func localImageRejectOn() bool { return os.Getenv("ALMA_NODE_LOCAL_IMAGE_REJECT") != "1" }

// providerErrorText is server.ts's: what the provider said (the message,
// the response body and the retry wrapper's lastError), never the
// formatted error, whose request body mentions "image" whenever images
// were sent.
func providerErrorText(e *nodebridge.TurnError) string {
	if e == nil {
		return ""
	}
	if len(e.Value) > 0 {
		var s string
		if json.Unmarshal(e.Value, &s) == nil {
			return s
		}
		return ""
	}
	parts := []string{e.Message}
	if e.ResponseBody != "" {
		parts = append(parts, e.ResponseBody)
	}
	if e.LastError != nil && e.LastError != e {
		parts = append(parts, providerErrorText(e.LastError))
	}
	return strings.Join(parts, "\n")
}

// providerStatusCode is server.ts's: the error's status, else its
// lastError's (0: none).
func providerStatusCode(e *nodebridge.TurnError) int {
	for d := 0; e != nil && d < 8; d++ {
		if len(e.Value) > 0 {
			return 0
		}
		if e.StatusCode != 0 {
			return e.StatusCode
		}
		e = e.LastError
	}
	return 0
}

// imageRejected is imageRejectionError: this attempt sent inline images
// and the provider refused them (the model is remembered).
func (t *turn) imageRejected(e *nodebridge.TurnError) bool {
	if e == nil || !localImageRejectOn() || !t.localRetryOn() {
		return false
	}
	model := modelString(t.p)
	t.mu.Lock()
	sent := t.sentImages
	t.mu.Unlock()
	status := providerStatusCode(e)
	if visionmem.Default.AttemptFailed(model, sent, status) {
		log.Printf("[Vision] %s failed the same way without images; they were not the cause, sending them again", model)
	}
	if !sent || visionmem.Default.Has(model) {
		return false
	}
	// Images sent on trust to a model no catalog vouches for: any request
	// the endpoint calls malformed may be them (one image-free retry).
	proven := visionmem.IsImageInputRejection(providerErrorText(e))
	malformed := t.p.TurnVisionInput == nil && visionmem.IsMalformedRequestStatus(status)
	if !malformed && !proven {
		return false
	}
	visionmem.Default.Reject(model, proven)
	log.Printf("[Vision] %s rejected image input; retrying with images withheld for the rest of this session", model)
	return true
}

// imageRejectedRetry hands IMAGE_INPUT_REJECTED to the retry shell (a
// retryable error: the shell's backoff and counts).
func (t *turn) imageRejectedRetry(ctx context.Context, storageID string, resp *nodebridge.TurnFinishResponse) {
	sentinel := &nodebridge.TurnError{Name: "Error", Message: "IMAGE_INPUT_REJECTED"}
	t.localShell(ctx, storageID, sentinel, classifyRetry(sentinel, time.Now()), resp)
}

// imageAttemptSucceeded is finalizeTurn's attemptSucceeded: a turn that went
// through confirms a suspected refusal.
func (t *turn) imageAttemptSucceeded() {
	if localImageRejectOn() {
		visionmem.Default.AttemptSucceeded(modelString(t.p))
	}
}
