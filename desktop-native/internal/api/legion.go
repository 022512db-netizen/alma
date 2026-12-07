package api

// Legion (docs/legion.md): standing squads of agents with callsigns, ranks
// and a record, built on Lead. The server is electron/legion; these are its
// /api/legion routes as the desktop uses them.

import (
	"context"
	"net/http"
	"net/url"
)

type LegionStats struct {
	Ops     int     `json:"ops"`
	Wins    int     `json:"wins"`
	Reworks int     `json:"reworks"`
	Minutes float64 `json:"minutes"`
}

type LegionComputer struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// LegionUnit is a unit with its rank worked out.
type LegionUnit struct {
	ID        string          `json:"id"`
	Callsign  string          `json:"callsign"`
	Role      string          `json:"role"` // cmd, eng, rev, sco
	Agent     string          `json:"agent"`
	Model     string          `json:"model,omitempty"`
	Computer  *LegionComputer `json:"computer,omitempty"`
	Notes     []string        `json:"notes"`
	Stats     LegionStats     `json:"stats"`
	Rank      int             `json:"rank"`
	RankName  string          `json:"rankName"`
	Squads    []string        `json:"squads"`
	CreatedAt int64           `json:"createdAt"`
}

type LegionSlot struct {
	UnitID  string      `json:"unitId"`
	Area    string      `json:"area,omitempty"`
	Why     string      `json:"why,omitempty"`
	Unit    *LegionUnit `json:"unit"`
	Recruit bool        `json:"recruit"`
}

type LegionObjective struct {
	Cmd string `json:"cmd"`
	Dir string `json:"dir"`
}

type LegionOrders struct {
	Budget                float64 `json:"budget"`
	TimeLimit             int     `json:"timeLimit"`
	AskOnlyForPermissions bool    `json:"askOnlyForPermissions"`
	Worktrees             bool    `json:"worktrees"`
	NoPushMain            bool    `json:"noPushMain"`
}

type LegionScan struct {
	Name       string   `json:"name"`
	Regions    int      `json:"regions"`
	Agents     []string `json:"agents"`
	Computers  int      `json:"computers"`
	Objectives int      `json:"objectives"`
}

// LegionScaffold is set while a squad is a fresh scaffold: it can still be
// re-templated or undone.
type LegionScaffold struct {
	Template string     `json:"template"`
	Recruits []string   `json:"recruits"`
	Scan     LegionScan `json:"scan"`
}

type LegionRun struct {
	Cmd  string `json:"cmd"`
	Dir  string `json:"dir"`
	OK   bool   `json:"ok"`
	Code *int   `json:"code"`
	Ms   int64  `json:"ms"`
	Tail string `json:"tail"`
}

type LegionDebrief struct {
	At   int64       `json:"at"`
	Runs []LegionRun `json:"runs"`
}

type LegionOp struct {
	ID         string          `json:"id"`
	SquadID    string          `json:"squadId"`
	Task       string          `json:"task"`
	Lead       string          `json:"lead"`
	State      string          `json:"state"` // active, won, lost
	StartedAt  int64           `json:"startedAt"`
	EndedAt    int64           `json:"endedAt,omitempty"`
	Debriefs   []LegionDebrief `json:"debriefs"`
	Reworks    map[string]int  `json:"reworks"`
	Promotions map[string]int  `json:"promotions,omitempty"`
	MVP        string          `json:"mvp,omitempty"`
	Summary    string          `json:"summary,omitempty"`
}

type LegionSquad struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Cwd        string            `json:"cwd"`
	ProjectID  *string           `json:"projectId,omitempty"`
	Formation  string            `json:"formation"` // relay, pincer, race, cover
	Slots      []LegionSlot      `json:"slots"`
	Orders     LegionOrders      `json:"orders"`
	Objectives []LegionObjective `json:"objectives"`
	Scaffold   *LegionScaffold   `json:"scaffold,omitempty"`
	ActiveOp   *LegionOp         `json:"activeOp"`
	LastOp     *LegionOp         `json:"lastOp"`
	CreatedAt  int64             `json:"createdAt"`
	UpdatedAt  int64             `json:"updatedAt"`
}

// LegionDeployed is POST /api/legion/deploy's answer: the operation and its
// commander (lead ref; threadId when that is a new Alma chat).
type LegionDeployed struct {
	Op       LegionOp `json:"op"`
	Lead     string   `json:"lead"`
	ThreadID string   `json:"threadId,omitempty"`
}

type LegionDebriefed struct {
	Op   LegionOp    `json:"op"`
	Runs []LegionRun `json:"runs"`
	Text string      `json:"text"`
}

func (c *Client) LegionSquads(ctx context.Context) ([]LegionSquad, error) {
	var out struct {
		Squads []LegionSquad `json:"squads"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/legion/squads", nil, &out); err != nil {
		return nil, err
	}
	return out.Squads, nil
}

func (c *Client) LegionRoster(ctx context.Context) ([]LegionUnit, error) {
	var out struct {
		Units []LegionUnit `json:"units"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/legion/roster", nil, &out); err != nil {
		return nil, err
	}
	return out.Units, nil
}

func (c *Client) LegionOps(ctx context.Context, squad string) ([]LegionOp, error) {
	var out struct {
		Ops []LegionOp `json:"ops"`
	}
	path := "/api/legion/ops"
	if squad != "" {
		path += "?" + url.Values{"squad": {squad}}.Encode()
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.Ops, nil
}

// LegionScaffold assembles a squad for a project (or a folder) from the
// template; with squad set it re-templates that fresh scaffold.
func (c *Client) LegionScaffold(ctx context.Context, projectID, cwd, squad, template string) (*LegionSquad, error) {
	body := map[string]any{}
	for k, v := range map[string]string{"projectId": projectID, "cwd": cwd, "squad": squad, "template": template} {
		if v != "" {
			body[k] = v
		}
	}
	var out LegionSquad
	if err := c.do(ctx, http.MethodPost, "/api/legion/scaffold", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// LegionCreateSquad makes an empty squad for a project (or a folder).
func (c *Client) LegionCreateSquad(ctx context.Context, projectID, cwd string) (*LegionSquad, error) {
	body := map[string]any{}
	if projectID != "" {
		body["projectId"] = projectID
	}
	if cwd != "" {
		body["cwd"] = cwd
	}
	var out LegionSquad
	if err := c.do(ctx, http.MethodPost, "/api/legion/squad/create", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// LegionUpdateSquad changes what body names (name, formation, orders,
// objectives, slots).
func (c *Client) LegionUpdateSquad(ctx context.Context, squad string, body map[string]any) (*LegionSquad, error) {
	b := map[string]any{"squad": squad}
	for k, v := range body {
		b[k] = v
	}
	var out LegionSquad
	if err := c.do(ctx, http.MethodPost, "/api/legion/squad/update", b, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// LegionUndo takes back a fresh scaffold and the recruits it brought.
func (c *Client) LegionUndo(ctx context.Context, squad string) error {
	return c.do(ctx, http.MethodPost, "/api/legion/undo", map[string]any{"squad": squad}, nil)
}

func (c *Client) LegionDeleteSquad(ctx context.Context, squad string) error {
	return c.do(ctx, http.MethodPost, "/api/legion/squad/delete", map[string]any{"squad": squad}, nil)
}

// LegionDeploy starts an operation: a new commander chat briefed with the
// squad.
func (c *Client) LegionDeploy(ctx context.Context, squad, task string) (*LegionDeployed, error) {
	var out LegionDeployed
	if err := c.do(ctx, http.MethodPost, "/api/legion/deploy", map[string]any{"squad": squad, "task": task}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// LegionDebrief runs the operation's objectives; end closes it as lost.
func (c *Client) LegionDebrief(ctx context.Context, op string, signoff, end bool) (*LegionDebriefed, error) {
	body := map[string]any{"op": op}
	if signoff {
		body["signoff"] = true
	}
	if end {
		body["end"] = true
	}
	var out LegionDebriefed
	if err := c.do(ctx, http.MethodPost, "/api/legion/debrief", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
