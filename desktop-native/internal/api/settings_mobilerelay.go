package api

import (
	"context"
	"errors"
	"fmt"
)

// MobileRelayDevice is one phone that registered itself by name.
type MobileRelayDevice struct {
	ID         string  `json:"id"`        // n1: one row per phone (a1b65834)
	Revocable  bool    `json:"revocable"` // n1
	Name       *string `json:"name"`
	AppVersion *string `json:"appVersion"`
	Platform   string  `json:"platform"`
	LastSeenAt *int64  `json:"lastSeenAt"`
}

// MobileRelayPhones is the status's paired phones.
type MobileRelayPhones struct {
	ConnectedNow bool                `json:"connectedNow"`
	LastSeenAt   *int64              `json:"lastSeenAt"`
	Devices      []MobileRelayDevice `json:"devices"`
}

// MobileRelayStatus is GET /api/mobile-relay/status.
type MobileRelayStatus struct {
	Enabled       bool               `json:"enabled"`
	ServerURL     string             `json:"serverUrl"`
	E2EEncryption *bool              `json:"e2eEncryption"`
	ConnectURL    *string            `json:"connectUrl"`
	PairingLink   *string            `json:"pairingLink"`
	HasToken      bool               `json:"hasToken"`
	AccountEmail  *string            `json:"accountEmail"`
	State         string             `json:"state"`
	LastError     *string            `json:"lastError"`
	ConnectedAt   *int64             `json:"connectedAt"`
	Phones        *MobileRelayPhones `json:"phones"`

	LanFirewall    *N1MobileRelayLanFirewall `json:"lanFirewall"`    // n1: e5602717
	AutoDeviceName string                    `json:"autoDeviceName"` // n1: 62685f9c
}

// MobileRelayStatus fetches the relay's public status.
func (c *Client) MobileRelayStatus(ctx context.Context) (*MobileRelayStatus, error) {
	var out MobileRelayStatus
	if err := c.do(ctx, "GET", "/api/mobile-relay/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// MobileRelayPost POSTs body (nil for none) to one of the mobile-relay
// actions (enable, disable, token, e2e, reconnect, regenerate). A failed
// request's error is the body's error, else "Request failed (status)".
func (c *Client) MobileRelayPost(ctx context.Context, action string, body any) error {
	err := c.do(ctx, "POST", "/api/mobile-relay/"+action, body, nil)
	var e *Error
	if errors.As(err, &e) {
		// do() already took the body's error field (or the raw body).
		msg := e.Message
		if msg == "" || msg[0] == '{' || msg[0] == '<' {
			msg = fmt.Sprintf("Request failed (%d)", e.Status)
		}
		return errors.New(msg)
	}
	return err
}

// MobileRelayConnectAccount is POST /api/mobile-relay/connect-account:
// the community sign-in URL to open in the system browser.
func (c *Client) MobileRelayConnectAccount(ctx context.Context) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	if err := c.do(ctx, "POST", "/api/mobile-relay/connect-account", nil, &out); err != nil || out.URL == "" {
		return "", errors.New("Failed to start sign-in")
	}
	return out.URL, nil
}
