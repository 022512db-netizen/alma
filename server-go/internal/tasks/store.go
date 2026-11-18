package tasks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// StoreEnv tells the Node child that Go writes the records to disk: Node
// keeps them in memory and pushes `persist` and `logs` with its changes
// instead of writing tasks.json and the logs itself (taskManager.ts
// setTaskPersistence). ALMA_NODE_TASK_STORE=1 keeps Node writing them.
const StoreEnv = "ALMA_GO_TASKS_STORE"

type logLine struct {
	ID   string `json:"id"`
	Line string `json:"line"`
}

// persistText is tasks.json as persistTasks did: the records updated
// in the last 7 days, in insertion order, JSON.stringify(recent, null, 2).
func (m *Mirror) persistText(now time.Time) ([]byte, error) {
	cutoff := now.Add(-7 * 24 * time.Hour)
	var b strings.Builder
	b.WriteByte('[')
	n := 0
	for _, id := range m.order {
		text := m.recs[id].text
		var head struct {
			UpdatedAt any `json:"updatedAt"`
		}
		if err := json.Unmarshal([]byte(text), &head); err != nil {
			return nil, fmt.Errorf("task %s: %w", id, err)
		}
		s, _ := head.UpdatedAt.(string)
		at, err := time.Parse(time.RFC3339Nano, s)
		if err != nil || !at.After(cutoff) {
			continue
		}
		if n > 0 {
			b.WriteByte(',')
		}
		b.WriteString(text)
		n++
	}
	b.WriteByte(']')
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(b.String()), "", "  "); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// store writes what one push asks for: its log lines appended to
// logs/<id>.jsonl in order, then tasks.json from the copy.
func (m *Mirror) store(p *push) error {
	if m.Dir == "" || (!p.Persist && len(p.Logs) == 0) {
		return nil
	}
	m.ioMu.Lock()
	defer m.ioMu.Unlock()
	if len(p.Logs) > 0 {
		logs := filepath.Join(m.Dir, "logs")
		if err := os.MkdirAll(logs, 0o755); err != nil {
			return err
		}
		for _, l := range p.Logs {
			if l.ID == "" || strings.ContainsAny(l.ID, `/\`) || l.ID == "." || l.ID == ".." {
				return fmt.Errorf("bad task id %q", l.ID)
			}
			f, err := os.OpenFile(filepath.Join(logs, l.ID+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err != nil {
				return err
			}
			_, err = f.WriteString(l.Line)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		}
	}
	if !p.Persist {
		return nil
	}
	m.mu.Lock()
	data, err := m.persistText(time.Now())
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(m.Dir, ".tasks-*.json")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(m.Dir, "tasks.json"))
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
