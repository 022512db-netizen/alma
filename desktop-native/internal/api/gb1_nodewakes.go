package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// NodeWake is one wake of the server's lazy Node child (G342): its kind
// (the reason's first word) and the reason, cleaned by the server of
// ids, paths and addresses.
type NodeWake struct {
	Seq    int    `json:"seq"`
	At     int64  `json:"at"` // unix ms
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

// NodeWakes is GET /api/server/node-wakes: the wakes after seq after of
// run (all kept ones when run is another server's run).
type NodeWakes struct {
	Run   string     `json:"run"`
	Seq   int        `json:"seq"`
	Wakes []NodeWake `json:"wakes"`
}

// NodeWakes asks the server for the wakes after seq after of run. A
// server without the route answers 404 (an *Error).
func (c *Client) NodeWakes(ctx context.Context, run string, after int) (NodeWakes, error) {
	var out NodeWakes
	q := url.Values{}
	if run != "" {
		q.Set("run", run)
		q.Set("after", strconv.Itoa(after))
	}
	path := "/api/server/node-wakes"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}
