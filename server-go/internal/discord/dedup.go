package discord

import (
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G20c: DiscordBridge's send dedup (recentlySentMessages,
// sendMessagePartsDedup's check-and-set) lives here when the bot's brain
// runs in Go: the brain's replies, the /api/discord/:channelId/send route,
// the routine sends (CronSend) and the sends Node still makes (op 'claim'
// on the brain's path) all claim from this one table.

// sendDedupTTL is MESSAGE_DEDUP_TTL_MS.
const sendDedupTTL = 10_000.0

type sendDedup struct {
	mu   sync.Mutex
	sent map[string]float64 // key → Date.now() of the claim
	now  func() float64
}

func dedupNow() float64 { return float64(time.Now().UnixMilli()) }

// simpleHash is discord-bridge.ts simpleHash: h = (h*31 + c) | 0 over the
// UTF-16 units, as (h >>> 0).toString(16).
func simpleHash(s string) string {
	var h int32
	for _, c := range utf16.Encode([]rune(s)) {
		h = h*31 + int32(c)
	}
	return strconv.FormatUint(uint64(uint32(h)), 16)
}

// sendDedupKey is sendDedupKey(channelId, text, replyTo): replyTo "" is
// null or undefined (replyToMessageId ?? ”).
func sendDedupKey(channelID, text, replyTo string) string {
	t := strings.ReplaceAll(text, "\r\n", "\n")
	var b strings.Builder
	space := false
	for _, r := range t {
		if r == ' ' || r == '\t' {
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		b.WriteRune(r)
	}
	return channelID + ":" + replyTo + ":" + simpleHash(jsonx.TrimJS(b.String()))
}

// claim is claimSendForGo: the claim's timestamp, or ok false when the same
// send was claimed under 10 s ago.
func (d *sendDedup) claim(channelID, text, replyTo string) (float64, bool) {
	key := sendDedupKey(channelID, text, replyTo)
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	for k, ts := range d.sent { // cleanupMessageDedup
		if now-ts > sendDedupTTL {
			delete(d.sent, k)
		}
	}
	if last, ok := d.sent[key]; ok && last != 0 && now-last < sendDedupTTL {
		return 0, false
	}
	d.sent[key] = now
	return now, true
}

// release is releaseSendForGo: the claim goes when it is still the key's.
func (d *sendDedup) release(channelID, text, replyTo string, claim float64) {
	key := sendDedupKey(channelID, text, replyTo)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sent[key] == claim {
		delete(d.sent, key)
	}
}

func (rt *Runtime) dedup() *sendDedup {
	rt.dedupOnce.Do(func() {
		now := rt.cfg.Now
		if now == nil {
			now = dedupNow
		}
		rt.sends = &sendDedup{sent: map[string]float64{}, now: now}
	})
	return rt.sends
}

// ClaimSend is the dedup's check-and-set (replyTo "" for none): ok false
// when the same send went out under 10 s ago.
func (rt *Runtime) ClaimSend(channelID, text, replyTo string) (float64, bool) {
	return rt.dedup().claim(channelID, text, replyTo)
}

// ResetSends empties the dedup: a new DiscordBridge (its brain's 'start')
// starts with an empty messageDedup map, as the instance field does.
func (rt *Runtime) ResetSends() {
	d := rt.dedup()
	d.mu.Lock()
	d.sent = map[string]float64{}
	d.mu.Unlock()
}

// ReleaseSend gives a claim back (the send went to Node after all).
func (rt *Runtime) ReleaseSend(channelID, text, replyTo string, claim float64) {
	rt.dedup().release(channelID, text, replyTo, claim)
}

func str(v any) string { s, _ := v.(string); return s }
