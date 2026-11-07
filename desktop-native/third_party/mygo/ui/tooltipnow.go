package ui

import "time"

// TooltipBaseDelay is TooltipBase whose tip shows once the pointer has
// rested on anchor for delay rather than 0.6 seconds (0: at once), as a
// Radix Tooltip under a TooltipProvider with that delayDuration.
func TooltipBaseDelay(c *Context, anchor Element, delay time.Duration, fn func(tip Element)) Element {
	_ctx := c.build()
	if _ctx == nil {
		return Element{}
	}
	_ctx.rt.beginBuild()
	a := anchor.nodeFor(_ctx.rt)
	a.tipDelay, a.tipDelaySet = max(delay, 0), true
	_e := coreTooltipBase(_ctx, a, func(tip *node) { fn(wrapElement(tip)) })
	_ctx.rt.endBuild()
	return wrapElement(_e)
}
