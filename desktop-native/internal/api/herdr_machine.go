package api

import (
	"context"
	"net/url"
)

// HerdrMachineEntry is one entry of a folder on another of hc's machines.
type HerdrMachineEntry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
}

// HerdrMachineList is GET /api/herdr/machine/list: dir's entries on
// machine (`hc machine add`), folders first.
func (c *Client) HerdrMachineList(ctx context.Context, machine, dir string) ([]HerdrMachineEntry, error) {
	var out struct {
		Entries []HerdrMachineEntry `json:"entries"`
	}
	q := url.Values{"machine": {machine}, "dir": {dir}}
	if err := c.do(ctx, "GET", "/api/herdr/machine/list?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return out.Entries, nil
}

// HerdrMachineRead is GET /api/herdr/machine/read: the file p on machine
// (up to limit bytes; a 413 for one past the server's own cap).
func (c *Client) HerdrMachineRead(ctx context.Context, machine, p string, limit int64) ([]byte, error) {
	q := url.Values{"machine": {machine}, "path": {p}}
	return c.ArtFetchBytes(ctx, c.Base+"/api/herdr/machine/read?"+q.Encode(), limit)
}
