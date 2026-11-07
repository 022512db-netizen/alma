package api

import "context"

// NetSProxyResult is ProxyTestResult (settingsApiService.ts).
type NetSProxyResult struct {
	OK          bool    `json:"ok"`
	Status      int     `json:"status,omitempty"`
	LatencyMs   *int64  `json:"latencyMs,omitempty"`
	IP          string  `json:"ip,omitempty"`
	CountryCode string  `json:"countryCode,omitempty"`
	CountryFlag string  `json:"countryFlag,omitempty"`
	Error       *string `json:"error,omitempty"`
}

// NetSTestProxy is settingsApiService.testProxy: POST
// /api/settings/test-proxy with the proxy settings as they are edited.
func (c *Client) NetSTestProxy(ctx context.Context, proxy any) (NetSProxyResult, error) {
	var out NetSProxyResult
	err := c.do(ctx, "POST", "/api/settings/test-proxy", map[string]any{"proxy": proxy}, &out)
	return out, err
}
