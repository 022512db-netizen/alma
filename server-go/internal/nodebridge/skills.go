package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The skills bridge (go-bridge(skills) in electron/server.ts): the Go
// server owns /api/skills; Node keeps skillsManager's cache for generation.

// SkillsEnv returns the bundled skills directory ("" when the app has
// none) after Node ran its one-time legacy bundled-copy cleanup.
func (c *Client) SkillsEnv(ctx context.Context) (string, error) {
	v, err := c.call(ctx, "/__alma_go/skills-env", jsonx.NewObject())
	if err != nil {
		return "", err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return "", fmt.Errorf("nodebridge: skills-env: bad answer")
	}
	switch d := o.Val("bundledDir").(type) {
	case nil:
		return "", nil
	case string:
		return d, nil
	}
	return "", fmt.Errorf("nodebridge: skills-env: bad answer")
}

// SkillsRemoteScan returns a remote workspace's project skills, scanned on
// the host through its daemon (FileSystemSkill objects).
func (c *Client) SkillsRemoteScan(ctx context.Context, hostID, workspacePath string) ([]any, error) {
	b := jsonx.NewObject()
	b.Set("hostId", hostID)
	b.Set("workspacePath", workspacePath)
	v, err := c.call(ctx, "/__alma_go/skills-remote-scan", b)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: skills-remote-scan: bad answer")
	}
	l, ok := o.Val("skills").([]any)
	if !ok {
		return nil, fmt.Errorf("nodebridge: skills-remote-scan: bad answer")
	}
	return l, nil
}

// SkillsEffect applies a Go write to Node's skills cache, then broadcasts
// on /ws/skills. Keys, applied in this order: patch {id, enabled,
// sortOrder, updatedAt} (a cached skill's new state), remove (an id),
// invalidate (true), unindex (a deleted skill's name: drop its body
// references), broadcast {type, data}, refresh {workspacePath?} (rescan
// and reindex skill bodies, in the background).
func (c *Client) SkillsEffect(ctx context.Context, effect *jsonx.Object) error {
	if c.idle() && skillsEffectCacheOnly(effect) {
		return nil // Node loads the skills when it starts
	}
	return c.post(ctx, "/__alma_go/skills-effect", effect)
}

// skillsEffectCacheOnly: effect only patches Node's skills cache (patch,
// remove, invalidate). An unindex or refresh writes the database, and a
// broadcast reaches Node's /ws/skills clients: those still go to Node.
func skillsEffectCacheOnly(effect *jsonx.Object) bool {
	for _, k := range effect.Keys() {
		switch k {
		case "patch", "remove", "invalidate":
		default:
			return false
		}
	}
	return true
}
