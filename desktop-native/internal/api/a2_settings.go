package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// A2PickModel is a model as GET /api/providers/:id/models lists it, for
// the tool and vision pickers. Vision stays tri-state: the vision picker
// drops a model only when it is known not to see.
type A2PickModel struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Capabilities struct {
		Vision      *bool `json:"vision"`
		ImageOutput *bool `json:"imageOutput"`
	} `json:"capabilities"`
}

// A2ProviderModels is apiClient.getProviderModels: every model the
// provider offers, enabled or not.
func (c *Client) A2ProviderModels(ctx context.Context, id string) ([]A2PickModel, error) {
	var out struct {
		Models []A2PickModel `json:"models"`
	}
	return out.Models, c.do(ctx, http.MethodGet, "/api/providers/"+url.PathEscape(id)+"/models", nil, &out)
}

// a2PersonFM is PersonFrontmatter without its JSON methods.
type a2PersonFM PersonFrontmatter

// a2PersonKnown are the keys PersonFrontmatter has fields for.
var a2PersonKnown = map[string]bool{"telegram_id": true, "discord_id": true, "discord_username": true, "feishu_id": true, "username": true, "team_member_id": true}

// UnmarshalJSON keeps the keys the form does not know in A2Extra, so a
// save sends `{ ...person.frontmatter, ... }` as PeopleSettings does.
func (f *PersonFrontmatter) UnmarshalJSON(b []byte) error {
	var known a2PersonFM
	if err := json.Unmarshal(b, &known); err != nil {
		return err
	}
	var all map[string]any
	_ = json.Unmarshal(b, &all)
	*f = PersonFrontmatter(known)
	for k, v := range all {
		if !a2PersonKnown[k] {
			if f.A2Extra == nil {
				f.A2Extra = map[string]any{}
			}
			f.A2Extra[k] = v
		}
	}
	return nil
}

// MarshalJSON writes the known fields over the kept ones.
func (f PersonFrontmatter) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(a2PersonFM(f))
	if err != nil || len(f.A2Extra) == 0 {
		return b, err
	}
	out := map[string]any{}
	for k, v := range f.A2Extra {
		out[k] = v
	}
	var known map[string]any
	if err := json.Unmarshal(b, &known); err != nil {
		return nil, err
	}
	for k, v := range known {
		out[k] = v
	}
	return json.Marshal(out)
}
