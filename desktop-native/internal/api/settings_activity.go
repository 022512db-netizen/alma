package api

import (
	"context"
	"net/url"
	"strconv"
)

// The Activity Recorder routes (src/services/activityRecorderApiClient.ts,
// electron/server.ts /api/activity-recorder/*).

// ActivityFrontmost is the app in front when the recorder last looked.
type ActivityFrontmost struct {
	BundleID *string `json:"bundleId"`
	AppName  *string `json:"appName"`
}

// ActivityStatus is GET /api/activity-recorder/status. Before the recorder
// service exists the server answers only {running:false, config:null}, so
// SessionCount is a pointer: nil is "unknown", which the Clear button
// treats differently from 0.
type ActivityStatus struct {
	Running          bool               `json:"running"`
	CurrentSessionID *string            `json:"currentSessionId"`
	ScreenLocked     bool               `json:"screenLocked"`
	Frontmost        *ActivityFrontmost `json:"frontmost"`
	Config           map[string]any     `json:"config"`
	OutputDir        string             `json:"outputDir"`
	TotalBytes       float64            `json:"totalBytes"`
	SessionCount     *int               `json:"sessionCount"`
}

// ActivityPermissions is GET /api/activity-recorder/permissions.
type ActivityPermissions struct {
	Platform            string `json:"platform"`
	ScreenRecording     string `json:"screenRecording"`
	Accessibility       bool   `json:"accessibility"`
	OpenSettingsCapable bool   `json:"openSettingsCapable"`
}

// ActivitySession is one recorded session.
type ActivitySession struct {
	ID                  string   `json:"id"`
	StartedAt           float64  `json:"startedAt"`
	EndedAt             *float64 `json:"endedAt"`
	DurationMs          *float64 `json:"durationMs"`
	TriggerKind         string   `json:"triggerKind"`
	AppNames            []string `json:"appNames"`
	EventCount          int      `json:"eventCount"`
	SnapshotCount       int      `json:"snapshotCount"`
	TotalBytes          float64  `json:"totalBytes"`
	AnalysisStatus      string   `json:"analysisStatus"`
	AnalysisTitle       *string  `json:"analysisTitle"`
	AnalysisDescription *string  `json:"analysisDescription"`
	AnalysisError       *string  `json:"analysisError"`
}

// ActivityRecorderStatus is GET /api/activity-recorder/status.
func (c *Client) ActivityRecorderStatus(ctx context.Context) (*ActivityStatus, error) {
	var out ActivityStatus
	if err := c.do(ctx, "GET", "/api/activity-recorder/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ActivityRecorderPermissions is GET /api/activity-recorder/permissions.
func (c *Client) ActivityRecorderPermissions(ctx context.Context) (*ActivityPermissions, error) {
	var out ActivityPermissions
	if err := c.do(ctx, "GET", "/api/activity-recorder/permissions", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ActivityRecorderUpdateConfig is PUT /api/activity-recorder/config with
// a partial config.
func (c *Client) ActivityRecorderUpdateConfig(ctx context.Context, partial map[string]any) error {
	return c.do(ctx, "PUT", "/api/activity-recorder/config", partial, nil)
}

// ActivityRecorderStart is POST /api/activity-recorder/start.
func (c *Client) ActivityRecorderStart(ctx context.Context) error {
	return c.do(ctx, "POST", "/api/activity-recorder/start", nil, nil)
}

// ActivityRecorderStop is POST /api/activity-recorder/stop.
func (c *Client) ActivityRecorderStop(ctx context.Context) error {
	return c.do(ctx, "POST", "/api/activity-recorder/stop", nil, nil)
}

// ActivityRecorderOpenPermission is POST
// /api/activity-recorder/permissions/open?which=screen|accessibility.
func (c *Client) ActivityRecorderOpenPermission(ctx context.Context, which string) error {
	return c.do(ctx, "POST", "/api/activity-recorder/permissions/open?which="+url.QueryEscape(which), nil, nil)
}

// ActivityRecorderSessions is GET /api/activity-recorder/sessions?limit=N.
func (c *Client) ActivityRecorderSessions(ctx context.Context, limit int) ([]ActivitySession, error) {
	var out struct {
		Sessions []ActivitySession `json:"sessions"`
	}
	err := c.do(ctx, "GET", "/api/activity-recorder/sessions?limit="+strconv.Itoa(limit), nil, &out)
	return out.Sessions, err
}

// ActivityRecorderFailedSessions is GET /api/activity-recorder/sessions?analysisStatus=failed&limit=N.
func (c *Client) ActivityRecorderFailedSessions(ctx context.Context, limit int) ([]ActivitySession, error) {
	var out struct {
		Sessions []ActivitySession `json:"sessions"`
	}
	err := c.do(ctx, "GET", "/api/activity-recorder/sessions?analysisStatus=failed&limit="+strconv.Itoa(limit), nil, &out)
	return out.Sessions, err
}

// ActivityRecorderAnalyzeSession is POST /api/activity-recorder/sessions/:id/analyze.
func (c *Client) ActivityRecorderAnalyzeSession(ctx context.Context, id string) (*ActivitySession, error) {
	var out *ActivitySession
	err := c.do(ctx, "POST", "/api/activity-recorder/sessions/"+url.PathEscape(id)+"/analyze", nil, &out)
	return out, err
}

// ActivityRecorderRetryFailed is POST /api/activity-recorder/sessions/retry-failed:
// every failed session back to pending, analyzed in the background.
func (c *Client) ActivityRecorderRetryFailed(ctx context.Context) (int, error) {
	var out struct {
		Queued int `json:"queued"`
	}
	err := c.do(ctx, "POST", "/api/activity-recorder/sessions/retry-failed", nil, &out)
	return out.Queued, err
}

// ActivityRecorderDeleteSession is DELETE /api/activity-recorder/sessions/:id.
func (c *Client) ActivityRecorderDeleteSession(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/api/activity-recorder/sessions/"+url.PathEscape(id), nil, nil)
}
