package recorder

// The recorder's typed view of its normalized config (activity
// RecorderConfig / FollowConfig, which keep it as the JSON Node holds).
// normalizeConfig fixes the type of the keys it touches; the others are
// whatever the settings section held, so they are read the way the
// recorder's JS reads them: a flag by truthiness, a timer delay as
// setTimeout coerces it, a threshold as a comparison coerces it.

import (
	"math"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type config struct {
	raw *jsonx.Object

	enabled               bool
	outputDir             string
	outputDirOK           bool
	snapshotDebounce      float64
	heartbeatInterval     float64
	idleThreshold         float64
	typingPause           float64
	visualCheckInterval   float64
	histogramThreshold    float64
	pixelDiffThreshold    float64
	pixelTolerance        float64
	enableOcr             bool
	ocrLanguages          string
	ocrEveryN             float64
	ocrRedactRules        []string
	enableInputMonitor    bool
	sensitiveApps         []any
	maxStorageBytes       float64
	captureFormat         any
	jpegQuality           float64
	browserPollInterval   float64
	nativeCaptureMac      bool
	captureFormatIsJPGStr bool
}

func num(v any) float64 { return jsonx.ToNumber(v) }

// parseConfig reads cfg (normalized).
func parseConfig(cfg *jsonx.Object) *config {
	c := &config{raw: cfg}
	c.enabled = jsonx.Truthy(cfg.Val("enabled"))
	c.outputDir, c.outputDirOK = cfg.Val("outputDir").(string)
	c.snapshotDebounce = num(cfg.Val("snapshotDebounceMs"))
	c.heartbeatInterval = num(cfg.Val("heartbeatIntervalMs"))
	c.idleThreshold = num(cfg.Val("idleThresholdMs"))
	c.typingPause = num(cfg.Val("typingPauseMs"))
	c.visualCheckInterval = num(cfg.Val("visualCheckIntervalMs"))
	c.histogramThreshold = num(cfg.Val("histogramChangeThreshold"))
	c.pixelDiffThreshold = num(cfg.Val("pixelDiffThreshold"))
	c.pixelTolerance = num(cfg.Val("pixelTolerance"))
	c.enableOcr = jsonx.Truthy(cfg.Val("enableOcr"))
	c.ocrLanguages = jsJoin(cfg.Val("ocrLanguages"))
	c.ocrEveryN = num(cfg.Val("ocrEveryN"))
	for _, r := range asList(cfg.Val("ocrRedactRules")) {
		if s, ok := r.(string); ok {
			c.ocrRedactRules = append(c.ocrRedactRules, s)
		}
	}
	c.enableInputMonitor = jsonx.Truthy(cfg.Val("enableInputMonitor"))
	c.sensitiveApps = asList(cfg.Val("sensitiveApps"))
	c.maxStorageBytes = num(cfg.Val("maxStorageBytes"))
	c.captureFormat = cfg.Val("captureFormat")
	c.captureFormatIsJPGStr = c.captureFormat == "jpg"
	c.jpegQuality = num(cfg.Val("jpegQuality"))
	c.browserPollInterval = num(cfg.Val("browserPollIntervalMs"))
	c.nativeCaptureMac = jsonx.Truthy(cfg.Val("nativeCaptureMac"))
	return c
}

func asList(v any) []any {
	a, _ := v.([]any)
	return a
}

// jsJoin is ocrLanguages.join(',') for the list's strings and numbers
// (the shapes a settings page writes); other members join as JS would
// render them only roughly, which only the OCR helper's argument sees.
func jsJoin(v any) string {
	a, ok := v.([]any)
	if !ok {
		if s, ok := v.(string); ok {
			return s // a string's join is not defined; Node throws, Go passes it
		}
		return ""
	}
	out := ""
	for i, x := range a {
		if i > 0 {
			out += ","
		}
		switch t := x.(type) {
		case nil:
		case string:
			out += t
		default:
			out += jsonx.ToString(t)
		}
	}
	return out
}

// jsDelay is a setTimeout/setInterval delay: below 1 ms, not a number or
// over 2^31-1 ms runs after 1 ms.
func jsDelay(ms float64) time.Duration {
	if math.IsNaN(ms) || ms < 1 || ms > math.MaxInt32 {
		return time.Millisecond
	}
	return time.Duration(math.Trunc(ms)) * time.Millisecond
}

// sensitive is isSensitiveAppFocused for the frontmost bundle id b
// (whatever the input monitor's payload held): a truthy b found in the
// list by ===.
func (c *config) sensitive(b any) bool {
	if !jsonx.Truthy(b) {
		return false
	}
	for _, x := range c.sensitiveApps {
		if sameValue(x, b) {
			if f, ok := b.(float64); ok && f != f {
				continue // NaN !== NaN
			}
			return true
		}
	}
	return false
}

// ocrN is Math.max(1, ocrEveryN || 1).
func (c *config) ocrN() float64 {
	n := c.ocrEveryN
	if math.IsNaN(n) || n == 0 {
		n = 1
	}
	return math.Max(1, n)
}
