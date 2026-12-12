package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// The Plugins settings endpoints (src/services/pluginsApiClient.ts) and
// the marketplace registry PluginsSettings.tsx reads from GitHub.

// PLTypes is PluginType | PluginType[]: one type or a list of them.
type PLTypes []string

// UnmarshalJSON takes a string or an array of strings.
func (t *PLTypes) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*t = PLTypes{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*t = many
	return nil
}

// PLAuthor is string | PluginAuthor; Name holds either.
type PLAuthor struct {
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
	URL   string `json:"url,omitempty"`
}

// UnmarshalJSON takes a string or an author object.
func (a *PLAuthor) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		a.Name = s
		return nil
	}
	type plain PLAuthor
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*a = PLAuthor(p)
	return nil
}

// PLPermission is PluginPermissionRecord.
type PLPermission struct {
	PluginID   string `json:"pluginId"`
	Permission string `json:"permission"`
	Status     string `json:"status"`
}

// PLConfigProp is ConfigurationProperty.
type PLConfigProp struct {
	Key         string   `json:"-"`
	Type        string   `json:"type"`
	Default     any      `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Minimum     *float64 `json:"minimum,omitempty"`
	Maximum     *float64 `json:"maximum,omitempty"`
}

// PLConfigSchema is ConfigurationSchema, its properties in file order
// (the dialog lists Object.entries).
type PLConfigSchema struct {
	Title      string
	Properties []PLConfigProp
}

// UnmarshalJSON reads {title, properties: {...}} keeping the key order.
func (s *PLConfigSchema) UnmarshalJSON(b []byte) error {
	var raw struct {
		Title      string          `json:"title"`
		Properties json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	s.Title, s.Properties = raw.Title, nil
	if len(raw.Properties) == 0 || string(raw.Properties) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw.Properties))
	if _, err := dec.Token(); err != nil {
		return err
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		var p PLConfigProp
		if err := dec.Decode(&p); err != nil {
			return err
		}
		p.Key, _ = t.(string)
		s.Properties = append(s.Properties, p)
	}
	return nil
}

// PLManifest is the parts of PluginManifest the page reads.
type PLManifest struct {
	Main     string `json:"main"`
	Homepage string `json:"homepage,omitempty"`
	Engines  struct {
		Alma string `json:"alma"`
	} `json:"engines"`
	Permissions []string `json:"permissions,omitempty"`
	Contributes *struct {
		Providers     []json.RawMessage `json:"providers,omitempty"`
		Configuration *PLConfigSchema   `json:"configuration,omitempty"`
	} `json:"contributes,omitempty"`
}

// PLPlugin is PluginInfo.
type PLPlugin struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Version     string         `json:"version"`
	Description string         `json:"description"`
	Author      PLAuthor       `json:"author"`
	Type        PLTypes        `json:"type"`
	Source      string         `json:"source"`
	SourcePath  string         `json:"sourcePath"`
	Manifest    PLManifest     `json:"manifest"`
	Status      string         `json:"status"`
	Enabled     bool           `json:"enabled"`
	Permissions []PLPermission `json:"permissions"`
	Settings    map[string]any `json:"settings"`
	Error       string         `json:"error,omitempty"`
}

// PLUpdate is PluginUpdateInfo.
type PLUpdate struct {
	PluginID       string `json:"pluginId"`
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	UpdateSource   string `json:"updateSource"`
}

// PLMarket is a marketplace registry entry.
type PLMarket struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Author      PLAuthor `json:"author"`
	Type        []string `json:"type"`
	Tags        []string `json:"tags"`
	Repository  string   `json:"repository"`
	Path        string   `json:"path"`
	Homepage    string   `json:"homepage,omitempty"`
	Featured    bool     `json:"featured"`
}

func plID(id string) string { return url.PathEscape(id) }

// PLList is GET /api/plugins.
func (c *Client) PLList(ctx context.Context) ([]PLPlugin, error) {
	var out []PLPlugin
	err := c.do(ctx, http.MethodGet, "/api/plugins", nil, &out)
	return out, err
}

// PLInstall is POST /api/plugins {sourcePath, source}.
func (c *Client) PLInstall(ctx context.Context, sourcePath, source string) (PLPlugin, error) {
	var out PLPlugin
	err := c.do(ctx, http.MethodPost, "/api/plugins", map[string]any{"sourcePath": sourcePath, "source": source}, &out)
	return out, err
}

// PLUninstall is DELETE /api/plugins/:id.
func (c *Client) PLUninstall(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/plugins/"+plID(id), nil, nil)
}

// PLSetEnabled is POST /api/plugins/:id/enable or /disable.
func (c *Client) PLSetEnabled(ctx context.Context, id string, on bool) (PLPlugin, error) {
	verb := "disable"
	if on {
		verb = "enable"
	}
	var out PLPlugin
	err := c.do(ctx, http.MethodPost, "/api/plugins/"+plID(id)+"/"+verb, nil, &out)
	return out, err
}

// PLPutSettings is PUT /api/plugins/:id/settings.
func (c *Client) PLPutSettings(ctx context.Context, id string, settings map[string]any) error {
	return c.do(ctx, http.MethodPut, "/api/plugins/"+plID(id)+"/settings", settings, nil)
}

// PLPutPermission is PUT /api/plugins/:id/permissions {permission, status}.
func (c *Client) PLPutPermission(ctx context.Context, id, permission, status string) error {
	return c.do(ctx, http.MethodPut, "/api/plugins/"+plID(id)+"/permissions",
		map[string]any{"permission": permission, "status": status}, nil)
}

// PLRefresh is POST /api/plugins/refresh.
func (c *Client) PLRefresh(ctx context.Context) ([]PLPlugin, error) {
	var out struct {
		Plugins []PLPlugin `json:"plugins"`
	}
	err := c.do(ctx, http.MethodPost, "/api/plugins/refresh", nil, &out)
	return out.Plugins, err
}

// PLPath is GET /api/plugins-path.
func (c *Client) PLPath(ctx context.Context) (string, error) {
	var out struct {
		GlobalPath string `json:"globalPath"`
	}
	err := c.do(ctx, http.MethodGet, "/api/plugins-path", nil, &out)
	return out.GlobalPath, err
}

// PLUpdates is GET /api/plugins/updates.
func (c *Client) PLUpdates(ctx context.Context) ([]PLUpdate, error) {
	var out struct {
		Updates []PLUpdate `json:"updates"`
	}
	err := c.do(ctx, http.MethodGet, "/api/plugins/updates", nil, &out)
	return out.Updates, err
}

// PLUpdate is POST /api/plugins/:id/update.
func (c *Client) PLUpdate(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/api/plugins/"+plID(id)+"/update", nil, nil)
}

// PLRegistryURL is MARKETPLACE_REGISTRY_URL.
const PLRegistryURL = "https://raw.githubusercontent.com/yetone/alma-plugins/main/registry.json"

// PLRegistryURLs are tried in turn: MARKETPLACE_REGISTRY_URL, then the same
// file through jsDelivr, for networks where raw.githubusercontent.com fails
// (yetone/alma-releases#964).
var PLRegistryURLs = []string{PLRegistryURL, "https://cdn.jsdelivr.net/gh/yetone/alma-plugins@main/registry.json"}

// PLRegistry fetches the marketplace registry (fetchMarketplaceRegistry,
// cache: no-store) with hc (nil: http.DefaultClient). The first error is
// returned when every URL fails.
func PLRegistry(ctx context.Context, hc *http.Client) ([]PLMarket, error) {
	if hc == nil {
		hc = http.DefaultClient
	}
	var first error
	for _, u := range PLRegistryURLs {
		list, err := plRegistryFrom(ctx, hc, u)
		if err == nil {
			return list, nil
		}
		if first == nil {
			first = err
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, first
}

func plRegistryFrom(ctx context.Context, hc *http.Client, u string) ([]PLMarket, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-store")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("Failed to fetch marketplace registry")
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var reg struct {
		Plugins []PLMarket `json:"plugins"`
	}
	if err := json.Unmarshal(data, &reg); err != nil {
		return nil, err
	}
	return reg.Plugins, nil
}
