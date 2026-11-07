package app

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The model options dialog's Context window / Max output tokens and unit
// price inputs are <Input type="number"> (NewProvidersSettings.tsx
// 4778-4850): only number characters go in, and ArrowUp / ArrowDown step
// them as Chromium does (no min and step 1 for the token counts; min 0
// and step="any" for the prices), each step being an input event.

// fa2ProvNumText is what a type="number" input lets the text hold.
func fa2ProvNumText(s string) string {
	return w2PaNumSanitize(s) // w2_pa.go
}

// fa2ProvTokens applies a token-count text as its onChange does:
// parseInt of a non-empty value, or undefined.
func (d *provOptsDlg) fa2ProvTokens(key, text string) {
	t := strings.TrimSpace(text)
	end := 0
	for end < len(t) && (t[end] >= '0' && t[end] <= '9' || end == 0 && (t[0] == '-' || t[0] == '+')) {
		end++
	}
	if n, err := strconv.ParseInt(t[:end], 10, 64); err == nil && n != 0 {
		d.caps[key] = float64(n)
	} else {
		// `value || ''`: 0 shows empty and parseInt("") is undefined.
		delete(d.caps, key)
	}
}

// fa2ProvPrice applies a unit price text as its onChange does: a finite,
// non-negative Number(raw) is kept, anything else removes the key.
func (d *provOptsDlg) fa2ProvPrice(k, txt string) {
	d.priceText[k] = txt
	pr := provCopyMap(provMap(d.caps["pricing"]))
	f, err := strconv.ParseFloat(strings.TrimSpace(txt), 64)
	if strings.TrimSpace(txt) == "" || err != nil || f < 0 || math.IsInf(f, 0) || math.IsNaN(f) {
		delete(pr, k)
	} else {
		pr[k] = f
	}
	if len(pr) > 0 {
		d.caps["pricing"] = pr
	} else {
		delete(d.caps, "pricing")
	}
}

// fa2ProvTokensStep makes in step like the token-count inputs.
func (d *provOptsDlg) fa2ProvTokensStep(in ui.Element, key string, text *string) {
	fa2NumberStep(in, math.Inf(-1), math.Inf(1), 1, false, func(n float64) {
		*text = strconv.FormatFloat(n, 'f', -1, 64)
		d.fa2ProvTokens(key, *text)
	})
}

// fa2ProvPriceStep makes in step like a price input: min 0, step any.
func (d *provOptsDlg) fa2ProvPriceStep(in ui.Element, k string) {
	fa2NumberStep(in, 0, math.Inf(1), 1, true, func(n float64) {
		d.fa2ProvPrice(k, strconv.FormatFloat(n, 'f', -1, 64))
	})
}
