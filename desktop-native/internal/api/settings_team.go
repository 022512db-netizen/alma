package api

import (
	"context"
	"net/url"
)

// Team host/member settings (electron/team/api.ts, teamApiClient.ts).

// TeamRelayStatus is the host's relay tunnel.
type TeamRelayStatus struct {
	Enabled      bool    `json:"enabled"`
	SignedIn     bool    `json:"signedIn"`
	AccountEmail *string `json:"accountEmail"`
	URL          *string `json:"url"`
	State        string  `json:"state"`
	LastError    *string `json:"lastError"`
}

// TeamHostStatus is TeamStatus.host.
type TeamHostStatus struct {
	Enabled      bool            `json:"enabled"`
	Port         int             `json:"port"`
	Name         string          `json:"name"`
	TeamName     string          `json:"teamName"` // "" = Name
	Email        string          `json:"email"`
	Avatar       *string         `json:"avatar"`
	Running      bool            `json:"running"`
	LanAddresses []string        `json:"lanAddresses"`
	Relay        TeamRelayStatus `json:"relay"`
}

// TeamClientStatus is TeamStatus.client.
type TeamClientStatus struct {
	Joined    bool    `json:"joined"`
	HostURL   *string `json:"hostUrl"`
	MemberID  *string `json:"memberId"`
	Name      *string `json:"name"`
	Email     *string `json:"email"`
	Avatar    *string `json:"avatar"`
	TeamName  *string `json:"teamName"`
	State     string  `json:"state"`
	LastError *string `json:"lastError"`
}

// TeamMe is how I appear to the team.
type TeamMe struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Email  string  `json:"email"`
	Avatar *string `json:"avatar"`
}

// TeamStatus is GET /api/team/status.
type TeamStatus struct {
	Mode   string           `json:"mode"` // host | member | none
	Host   TeamHostStatus   `json:"host"`
	Client TeamClientStatus `json:"client"`
	Me     *TeamMe          `json:"me"`
}

// TeamMember is one GET /api/team/members member.
type TeamMember struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Avatar *string `json:"avatar"`
	Status string  `json:"status"` // active | revoked
	Online bool    `json:"online"`
}

// TeamMembers is GET /api/team/members.
type TeamMembers struct {
	Organizer struct {
		ID     string  `json:"id"`
		Name   string  `json:"name"`
		Avatar *string `json:"avatar"`
	} `json:"organizer"`
	Members []TeamMember `json:"members"`
}

// TeamRate is the policy's per-hour answer limits (nil: unlimited).
type TeamRate struct {
	PerMember  *int `json:"perMember"`
	PerChannel *int `json:"perChannel"`
}

// TeamPolicy is the team Alma's participation policy.
type TeamPolicy struct {
	Mode   string   `json:"mode"` // silent | on_mention | topics
	Topics []string `json:"topics"`
	Rate   TeamRate `json:"rate"`
}

// TeamChannel is one channel (the fields Settings shows).
type TeamChannel struct {
	ThreadID     string `json:"threadId"`
	Name         string `json:"name"`
	MessageCount int    `json:"messageCount"`
}

// TeamInvite is POST /api/team/host/invites.
type TeamInvite struct {
	ID         string   `json:"id"`
	Code       string   `json:"code"`
	ExpiresAt  string   `json:"expiresAt"`
	HostURLs   []string `json:"hostUrls"`
	Link       *string  `json:"link"`
	ViaRelay   bool     `json:"viaRelay"`
	Reason     *string  `json:"reason"`
	RelayError *string  `json:"relayError"`
}

func (c *Client) TeamStatus(ctx context.Context) (*TeamStatus, error) {
	var out TeamStatus
	if err := c.do(ctx, "GET", "/api/team/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) TeamUpdateMe(ctx context.Context, name, email string) error {
	return c.do(ctx, "PUT", "/api/team/me", map[string]any{"name": name, "email": email}, nil)
}

// TeamRenameMe changes only your name on the team (PUT /api/team/me
// without email, which would clear it).
func (c *Client) TeamRenameMe(ctx context.Context, name string) error {
	return c.do(ctx, "PUT", "/api/team/me", map[string]any{"name": name}, nil)
}

func (c *Client) TeamMembers(ctx context.Context) (*TeamMembers, error) {
	var out TeamMembers
	if err := c.do(ctx, "GET", "/api/team/members", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) TeamPolicy(ctx context.Context) (*TeamPolicy, error) {
	var out struct {
		Policy TeamPolicy `json:"policy"`
	}
	if err := c.do(ctx, "GET", "/api/team/policy", nil, &out); err != nil {
		return nil, err
	}
	return &out.Policy, nil
}

// TeamSetPolicy PUTs a partial policy (mode, topics and/or rate).
func (c *Client) TeamSetPolicy(ctx context.Context, patch map[string]any) (*TeamPolicy, error) {
	var out struct {
		Policy TeamPolicy `json:"policy"`
	}
	if err := c.do(ctx, "PUT", "/api/team/policy", patch, &out); err != nil {
		return nil, err
	}
	return &out.Policy, nil
}

func (c *Client) TeamChannels(ctx context.Context) ([]TeamChannel, error) {
	var out struct {
		Channels []TeamChannel `json:"channels"`
	}
	err := c.do(ctx, "GET", "/api/team/channels", nil, &out)
	return out.Channels, err
}

// TeamJoinWithLink joins with the one-string invite link.
func (c *Client) TeamJoinWithLink(ctx context.Context, invite, name, email string) error {
	return c.do(ctx, "POST", "/api/team/join", map[string]any{"invite": invite, "name": name, "email": email}, nil)
}

func (c *Client) TeamLeave(ctx context.Context) error {
	return c.do(ctx, "POST", "/api/team/leave", nil, nil)
}

// TeamEnableHost starts hosting; port 0, an empty name and a nil team name
// are left out (the stored ones stay).
func (c *Client) TeamEnableHost(ctx context.Context, port int, name, email string, teamName *string) error {
	body := map[string]any{"email": email}
	if teamName != nil {
		body["teamName"] = *teamName
	}
	if port != 0 {
		body["port"] = port
	}
	if name != "" {
		body["name"] = name
	}
	return c.do(ctx, "POST", "/api/team/host/enable", body, nil)
}

// TeamSetName renames the team for its members; "" falls back to the
// organizer's name.
func (c *Client) TeamSetName(ctx context.Context, teamName string) error {
	return c.do(ctx, "PUT", "/api/team/host/team-name", map[string]any{"teamName": teamName}, nil)
}

func (c *Client) TeamDisableHost(ctx context.Context) error {
	return c.do(ctx, "POST", "/api/team/host/disable", nil, nil)
}

func (c *Client) TeamSetRelay(ctx context.Context, enabled bool) error {
	return c.do(ctx, "PUT", "/api/team/host/relay", map[string]any{"enabled": enabled}, nil)
}

// TeamBeginRelaySignIn returns the community sign-in URL to open.
func (c *Client) TeamBeginRelaySignIn(ctx context.Context) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	err := c.do(ctx, "POST", "/api/team/host/relay/sign-in", nil, &out)
	return out.URL, err
}

// TeamCreateInvite creates a single-use invite; an empty name is left out.
func (c *Client) TeamCreateInvite(ctx context.Context, name string) (*TeamInvite, error) {
	body := map[string]any{}
	if name != "" {
		body["name"] = name
	}
	var out TeamInvite
	if err := c.do(ctx, "POST", "/api/team/host/invites", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// TeamInviteRow is one row of GET /api/team/host/invites: an invite by its
// hash, never its code.
type TeamInviteRow struct {
	ID        string  `json:"id"`
	Name      *string `json:"name"`
	CreatedAt string  `json:"createdAt"`
	ExpiresAt string  `json:"expiresAt"`
	UsedBy    *string `json:"usedBy"`
}

func (c *Client) TeamInvites(ctx context.Context) ([]TeamInviteRow, error) {
	var out struct {
		Invites []TeamInviteRow `json:"invites"`
	}
	err := c.do(ctx, "GET", "/api/team/host/invites", nil, &out)
	return out.Invites, err
}

// TeamRevokeInvite takes back an invite nobody has used: its link stops
// working.
func (c *Client) TeamRevokeInvite(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/api/team/host/invites/"+url.PathEscape(id), nil, nil)
}

func (c *Client) TeamRevokeMember(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/api/team/host/members/"+url.PathEscape(id)+"/revoke", nil, nil)
}

func (c *Client) TeamCreateChannel(ctx context.Context, name string) error {
	return c.do(ctx, "POST", "/api/team/host/channels", map[string]any{"name": name}, nil)
}

// TeamSavePerson is POST /api/people/from-team: a member as a person record.
func (c *Client) TeamSavePerson(ctx context.Context, memberID string) error {
	return c.do(ctx, "POST", "/api/people/from-team", map[string]any{"memberId": memberID}, nil)
}
