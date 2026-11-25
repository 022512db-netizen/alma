package herdr

// Archived chats (electron/herdr/archive.ts): herdr tabs the computer's
// Alma closed to free memory, idle ones in a workspace over its tab limit,
// or ones the user archived. Each keeps what opens the same session again.
// The count comes on the events socket (`archived`); the list, the
// settings and the actions are /api/herdr/archive*.

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// ArchivedChat is one archived chat.
type ArchivedChat struct {
	ID         string
	ArchivedAt time.Time
	// Manual: the user archived it, rather than the tab limit.
	Manual bool
	// WorkspaceID is the herdr workspace it was in; Workspace its label.
	WorkspaceID string
	Workspace   string
	Tab         string
	Title       string
	Agent       AgentKind
	Cwd         string
}

// Name is what a row calls the chat: its title, its tab, its agent.
func (c ArchivedChat) Name() string {
	switch {
	case c.Title != "":
		return c.Title
	case c.Tab != "":
		return c.Tab
	}
	return string(c.Agent)
}

// ArchiveSettings is when chats are archived by themselves.
type ArchiveSettings struct {
	Enabled   bool
	MaxTabs   int
	IdleHours float64
}

// Archivable says whether an agent's chat can be archived (it can
// be opened again later).
func Archivable(agent AgentKind) bool {
	switch agent {
	case "claude", "codex", "pi", "omp":
		return true
	}
	return false
}

func parseArchiveSettings(v any) ArchiveSettings {
	m := jobj(v)
	out := ArchiveSettings{Enabled: true, MaxTabs: 6, IdleHours: 3}
	if b, ok := m["enabled"].(bool); ok {
		out.Enabled = b
	}
	if n, ok := jnum(m, "max_tabs"); ok {
		out.MaxTabs = n
	}
	if f, ok := m["idle_hours"].(float64); ok {
		out.IdleHours = f
	}
	return out
}

func parseArchived(v any) []ArchivedChat {
	l, _ := v.([]any)
	out := make([]ArchivedChat, 0, len(l))
	for _, x := range l {
		m := jobj(x)
		id := jstr(m, "id")
		if id == "" {
			continue
		}
		at, _ := m["archived_at"].(float64)
		out = append(out, ArchivedChat{
			ID:          id,
			ArchivedAt:  time.UnixMilli(int64(at)),
			Manual:      jstr(m, "reason") == "manual",
			WorkspaceID: jstr(m, "workspace_id"),
			Workspace:   jstr(m, "workspace"),
			Tab:         jstr(m, "tab"),
			Title:       jstr(m, "title"),
			Agent:       AgentKind(jstr(m, "agent")),
			Cwd:         jstr(m, "cwd"),
		})
	}
	return out
}

// archiveErr is the host's error in an answer, else a bad status.
func archiveErr(r Response) error {
	if e := jobj(jobj(r.JSON)["error"]); e != nil {
		msg, _ := e["message"].(string)
		if msg == "" {
			msg, _ = e["code"].(string)
		}
		return &AgentError{msg}
	}
	if r.Status == 404 && r.JSON == nil {
		return &AgentError{"Update Alma on that computer to archive chats."}
	}
	if !r.OK {
		return &AgentError{fmt.Sprintf("The computer answered with HTTP %d.", r.Status)}
	}
	return nil
}

// Archive reads the archived chats, newest first, and the settings.
func (s *Store) Archive(ctx context.Context) (ArchiveSettings, []ArchivedChat, error) {
	r, err := s.Backend.Get(ctx, "/api/herdr/archive")
	if err != nil {
		return ArchiveSettings{}, nil, err
	}
	if err := archiveErr(r); err != nil {
		return ArchiveSettings{}, nil, err
	}
	m := jobj(r.JSON)
	chats := parseArchived(m["chats"])
	s.update(func(st *State) { st.Archived = len(chats) })
	return parseArchiveSettings(m["settings"]), chats, nil
}

// SetArchiveSettings changes when chats are archived by themselves.
func (s *Store) SetArchiveSettings(ctx context.Context, v ArchiveSettings) (ArchiveSettings, error) {
	r, err := s.Backend.Put(ctx, "/api/herdr/archive/settings", map[string]any{
		"enabled": v.Enabled, "max_tabs": v.MaxTabs, "idle_hours": v.IdleHours,
	})
	if err != nil {
		return v, err
	}
	if err := archiveErr(r); err != nil {
		return v, err
	}
	return parseArchiveSettings(jobj(r.JSON)["settings"]), nil
}

// ArchivePane archives the chat in a pane: its tab closes, and it goes on
// the list.
func (s *Store) ArchivePane(ctx context.Context, paneID string) error {
	r, err := s.Backend.Post(ctx, "/api/herdr/archive", map[string]any{"pane": paneID})
	if err != nil {
		return err
	}
	if err := archiveErr(r); err != nil {
		return err
	}
	s.Kick()
	return nil
}

// ReopenArchived opens an archived chat again in a new tab and returns its
// pane.
func (s *Store) ReopenArchived(ctx context.Context, id string) (string, error) {
	r, err := s.Backend.Post(ctx, "/api/herdr/archive/reopen", map[string]any{"id": id})
	if err != nil {
		return "", err
	}
	if err := archiveErr(r); err != nil {
		return "", err
	}
	s.Kick()
	return jstr(jobj(r.JSON), "pane_id"), nil
}

// ForgetArchived takes a chat off the list; its session stays on the
// computer.
func (s *Store) ForgetArchived(ctx context.Context, id string) error {
	r, err := s.Backend.Request(ctx, http.MethodDelete, "/api/herdr/archive/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return err
	}
	return archiveErr(r)
}
