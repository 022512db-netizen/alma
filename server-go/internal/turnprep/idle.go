package turnprep

// G7 (d) step 7, the idle driver (server/idledrive.go): a turn Go prepared
// with no frame of Node's runs Node-less only when its composed turn_run
// is whole. With no turn_run of Node's to compare, a key Go could not
// compose cannot be told from one Node leaves out too (the dry driver's
// composeGaps), so any is a reason to leave the send to Node.

import "sort"

// IdleGaps are the reasons c cannot run Node-less ("<key> (<why>)", and
// "toolShell (<why>)"); none: it can.
func IdleGaps(c *Composed) []string {
	if c == nil {
		return []string{"not composed"}
	}
	var gaps []string
	for k, why := range c.Not {
		if !c.Owned[k] && !composeSkip[k] {
			gaps = append(gaps, k+" ("+why+")")
		}
	}
	sort.Strings(gaps)
	if c.ToolShellWhy != "" {
		gaps = append(gaps, "toolShell ("+c.ToolShellWhy+")")
	}
	return gaps
}
