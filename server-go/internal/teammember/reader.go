package teammember

// G225: the member's posts read in Go (onTeamMemberEvent,
// catchUpTeamMentionClues, indexTeamMentionClues's one reading per post).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/refs"
)

// catchUpLimit is TEAM_CLUE_CATCH_UP_LIMIT: new posts read per connect.
const catchUpLimit = 20

// noteChannels keeps team_channels_changed's titles.
func (w *Watcher) noteChannels(chans []any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, c := range chans {
		o, ok := jsonx.AsObject(c)
		if !ok {
			continue
		}
		id, _ := o.Val("threadId").(string)
		name, _ := o.Val("name").(string)
		if id != "" {
			w.titles[id] = name
		}
	}
}

func (w *Watcher) inFlight(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, ok := w.reading[id]
	return ok
}

func (w *Watcher) title(threadID string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.titles[threadID]
}

// TeamPostOf is what readTeamPostClues reads of a post, for me.
func TeamPostOf(p *jsonx.Object, me string) refs.TeamPost {
	meta, _ := jsonx.AsObject(p.Val("metadata"))
	id, _ := p.Val("id").(string)
	thread, _ := p.Val("threadId").(string)
	tp := refs.TeamPost{ID: id, ThreadID: thread, SlotID: id, Text: textOf(p.Val("parts")), Stamp: p.Val("timestamp"), Zone: timeZoneOf(p), Hash: SourceHash(p, me), Addressed: Addressed(p, me)}
	tp.Timestamp, _ = tp.Stamp.(string)
	if s, ok := meta.Val("slotId").(string); ok && s != "" {
		tp.SlotID = s
	}
	if a, ok := jsonx.AsObject(meta.Val("teamAuthor")); ok {
		tp.Author, _ = a.Val("name").(string)
	}
	return tp
}

// enqueue reads a delivered post off the socket's loop; a delivery while
// the post is being read is read after it, the newest one only.
func (w *Watcher) enqueue(ctx context.Context, p *jsonx.Object, updated bool) {
	id, _ := p.Val("id").(string)
	w.mu.Lock()
	if r, ok := w.reading[id]; ok {
		r.next = p
		r.updated = r.updated || updated
		w.mu.Unlock()
		return
	}
	r := &postReader{next: p, updated: updated}
	w.reading[id] = r
	w.busy.Add(1)
	w.mu.Unlock()
	go func() {
		defer w.busy.Done()
		count := 0
		for {
			w.mu.Lock()
			p := r.next
			r.next = nil
			if p == nil {
				delete(w.reading, id)
				updated := r.updated
				w.mu.Unlock()
				// An edit can also take a clue away; the dialog re-reads either way.
				if count > 0 || updated {
					w.cfg.Broadcast(ctx, "time_clues_changed", cluesChanged(id))
				}
				return
			}
			w.mu.Unlock()
			n, err := w.read(ctx, p)
			if err != nil {
				w.failed(err, "team post addressed to me", "[Team] mention clue indexing failed: %v")
				w.mu.Lock()
				delete(w.reading, id)
				w.mu.Unlock()
				return
			}
			count = n
		}
	}()
}

// read is indexTeamMentionClues for one delivered post.
func (w *Watcher) read(ctx context.Context, p *jsonx.Object) (int, error) {
	db := w.cfg.DB()
	if db == nil {
		return 0, refs.ErrTimeCluesNode
	}
	m, err := Read(ctx, db)
	if err != nil {
		return 0, err
	}
	if m == nil {
		return 0, nil
	}
	tp := TeamPostOf(p, m.Name)
	res, err := w.cfg.ReadClues(ctx, db, tp, w.title(tp.ThreadID))
	return res.Count, err
}

// failed: a post Go cannot read wakes Node, which reads it on connect.
func (w *Watcher) failed(err error, reason, format string) {
	if errors.Is(err, refs.ErrTimeCluesNode) {
		w.cfg.Wake(reason)
		return
	}
	w.cfg.Logf(format, err)
}

// hostGet is TeamClient.request('GET', path).
func (w *Watcher) hostGet(ctx context.Context, m *Membership, path string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.HostURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+m.Token)
	res, err := w.cfg.HTTP(m.HostURL).Do(req)
	if err != nil {
		return fmt.Errorf("Host unreachable — %v", err)
	}
	defer res.Body.Close()
	w.noteStatus(res.StatusCode) // request()'s 401
	body, err := io.ReadAll(io.LimitReader(res.Body, readLimit))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("Host returned %d", res.StatusCode)
	}
	_ = json.Unmarshal(body, out) // res.json().catch(() => ({}))
	return nil
}

// catchUpRead is catchUpTeamMentionClues: the posts that addressed me
// while nothing listened, newest first, at most catchUpLimit unread ones.
func (w *Watcher) catchUpRead(ctx context.Context, m *Membership) {
	var chans struct {
		Channels []json.RawMessage `json:"channels"`
	}
	var found struct {
		Results []json.RawMessage `json:"results"`
	}
	errs := make(chan error, 2)
	go func() { errs <- w.hostGet(ctx, m, "/api/team/channels", &chans) }()
	go func() {
		errs <- w.hostGet(ctx, m, "/api/team/search?q="+encodeURIComponent("@"+m.Name), &found)
	}()
	for range 2 {
		if err := <-errs; err != nil {
			w.cfg.Logf("[Team] mention clue catch-up failed: %v", err)
			return
		}
	}
	var list []any
	for _, c := range chans.Channels {
		if v, err := jsonx.Parse(c); err == nil {
			list = append(list, v)
		}
	}
	w.noteChannels(list)
	db := w.cfg.DB()
	if db == nil {
		return
	}
	type unread struct {
		p     *jsonx.Object
		stamp string
	}
	var posts []unread
	for _, r := range found.Results {
		v, err := jsonx.Parse(r)
		if err != nil {
			continue
		}
		p, ok := jsonx.AsObject(v)
		if !ok {
			continue
		}
		id, _ := p.Val("id").(string)
		if w.inFlight(id) {
			continue // being read off the socket (indexTeamMentionClues shares it)
		}
		cur, err := refs.TeamPostCurrent(ctx, db, id, SourceHash(p, m.Name))
		if err != nil {
			w.cfg.Logf("[Team] mention clue catch-up failed: %v", err)
			return
		}
		if !cur {
			stamp, _ := p.Val("timestamp").(string)
			posts = append(posts, unread{p, stamp})
		}
	}
	sort.SliceStable(posts, func(i, j int) bool { return posts[i].stamp > posts[j].stamp })
	if len(posts) > catchUpLimit {
		posts = posts[:catchUpLimit]
	}
	indexed := 0
	for _, u := range posts {
		title, named := u.p.Val("channelName").(string)
		if !named {
			thread, _ := u.p.Val("threadId").(string)
			title = w.title(thread)
		}
		n, err := w.readTitled(ctx, db, u.p, m, title)
		if err != nil {
			w.failed(err, "team post addressed to me (catch-up)", "[Team] mention clue catch-up failed: %v")
			return
		}
		indexed += n
	}
	if indexed > 0 {
		o := jsonx.NewObject()
		o.Set("team", true)
		w.cfg.Broadcast(ctx, "time_clues_changed", o)
	}
}

// readTitled reads a catch-up post under its channel's title as given
// (post.channelName, an empty one included).
func (w *Watcher) readTitled(ctx context.Context, db *sql.DB, p *jsonx.Object, m *Membership, title string) (int, error) {
	res, err := w.cfg.ReadClues(ctx, db, TeamPostOf(p, m.Name), title)
	return res.Count, err
}
