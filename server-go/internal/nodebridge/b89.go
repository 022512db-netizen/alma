package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// speechOps are the Read Aloud runtime's ops in Node (electron/go-b89-bridge.ts).
// The sherpa worker, the MLX engine workers and the engine installs are child
// processes Node's speech runtime owns (Node's channel voice replies use the
// same runtime), so Go asks it for exactly these:
//
//	paths         {}           → {resources, appPath, sherpa}: where the app bundle is, and whether the sherpa worker can run
//	runtime       {}           → {active, running: {id: bool}, installing: {id: state|null}}
//	synthesize    {text}       → {audio} (base64 WAV) | {error}
//	generate      {text}       → {audio: base64|null} (textToSpeech)
//	prewarm       {text}       → {ok}
//	ensure-model  {lang}       → {ok: true} | {error}
//	install       {engine}     → {ok: true} (starts in the background)
//	cancel        {engine}     → {ok: true}
//	release       {engine}     → {installing}: the engine's worker stopped and its install cancelled, before Go deletes its files
var speechOps = map[string]bool{
	"paths": true, "runtime": true, "synthesize": true, "generate": true, "prewarm": true,
	"ensure-model": true, "install": true, "cancel": true, "release": true,
}

// slowSpeechOps wait on synthesis or a model download: no deadline of
// their own, the client's request cancels them.
var slowSpeechOps = map[string]bool{"synthesize": true, "generate": true, "ensure-model": true}

// Speech runs one Read Aloud runtime op (see speechOps). args may be nil.
func (c *Client) Speech(ctx context.Context, op string, args *jsonx.Object) (*jsonx.Object, error) {
	if !speechOps[op] {
		return nil, fmt.Errorf("nodebridge: unknown speech op %q", op)
	}
	b := jsonx.NewObject()
	b.Set("op", op)
	if args != nil {
		for _, k := range args.Keys() {
			if k != "op" {
				b.Set(k, args.Val(k))
			}
		}
	}
	hc := c.HTTP
	if slowSpeechOps[op] {
		hc = turnHTTP
	}
	v, err := c.callWith(ctx, hc, "/__alma_go/tts", b)
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, fmt.Errorf("nodebridge: tts %s: bad answer", op)
	}
	return o, nil
}
