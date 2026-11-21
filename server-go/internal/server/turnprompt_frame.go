package server

// Request build R7b3: the turn_prompt frame (threads/turnprompt.go) answers
// each section with the route Node used to call for it, run in process, so
// a section's answer is byte for byte the route's.

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/threads"
	"github.com/yetone/alma/server-go/internal/turnprompt"
	"github.com/yetone/alma/server-go/internal/turnrefs"
)

// turnPromptHandler is the route behind one turn_prompt section, or nil
// when Go does not serve it.
func (s *Server) turnPromptHandler(section string) http.HandlerFunc {
	switch section {
	case "prompt":
		return func(w http.ResponseWriter, r *http.Request) {
			s.openDB()
			(&turnprompt.Bridge{DB: s.DB}).ServeHTTP(w, r)
		}
	case "skills":
		if s.Skills == nil {
			return nil
		}
		return s.Skills.ServeTurn
	case "guide":
		return func(w http.ResponseWriter, r *http.Request) {
			s.openDB()
			g := &turnprompt.Guide{}
			if s.Refs != nil {
				g.Clues = s.Refs.TodayCluePrompt
			}
			g.ServeHTTP(w, r)
		}
	case "channel":
		return turnprompt.ServeChannel
	case "project":
		if s.Workspaces == nil {
			return nil
		}
		return func(w http.ResponseWriter, r *http.Request) {
			s.openDB()
			s.Workspaces.ServeTurnProject(w, r)
		}
	case "refs":
		return func(w http.ResponseWriter, r *http.Request) {
			s.openDB()
			(&turnrefs.Service{DB: s.DB}).ServeHTTP(w, r)
		}
	}
	return nil
}

func turnPromptFallback(reason string) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("fallback", reason)
	return o
}

// turnPromptSection runs one section's route on its body and returns the
// route's answer ({"result":…} or {"fallback":…}).
func (s *Server) turnPromptSection(ctx context.Context, section string, body any) *jsonx.Object {
	h := s.turnPromptHandler(section)
	if h == nil {
		return turnPromptFallback("off")
	}
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(jsonx.Marshal(body))).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code != http.StatusOK {
		return turnPromptFallback("HTTP " + strconv.Itoa(rec.Code) + ": " + strings.TrimSpace(rec.Body.String()))
	}
	v, err := jsonx.Parse(rec.Body.Bytes())
	o, ok := jsonx.AsObject(v)
	if err != nil || !ok {
		return turnPromptFallback("bad answer")
	}
	return o
}

// turnPrompt answers one turn_prompt frame's sections.
func (s *Server) turnPrompt(ctx context.Context, threadID string, in *jsonx.Object) *jsonx.Object {
	out := jsonx.NewObject()
	var done []string
	for _, k := range threads.TurnPromptSections {
		body := in.Val(k)
		if body == nil {
			continue
		}
		sec := s.turnPromptSection(ctx, k, body)
		out.Set(k, sec)
		if sec.Has("result") {
			done = append(done, k)
		} else {
			done = append(done, k+"(fallback)")
		}
	}
	log.Printf("[turn-prompt] %s prompt body in Go: %s", threadID, strings.Join(done, " "))
	return out
}

// turnToolsGuide answers the guide that rides in a turn_tools frame (R7b3
// with R7b2): the guide's route on Node's body, with toolSearch read off the
// catalog Go just answered (ToolSearch among its tools), which Node checks
// against the catalog it built from that answer.
func (s *Server) turnToolsGuide(ctx context.Context, in, out *jsonx.Object) {
	g, ok := jsonx.AsObject(in.Val("guide"))
	if !ok {
		return
	}
	var res *jsonx.Object
	if cat, ok := jsonx.AsObject(out.Val("catalog")); ok {
		res, _ = jsonx.AsObject(cat.Val("result"))
	}
	if res == nil {
		out.Set("guide", turnPromptFallback("no catalog"))
		return
	}
	// Node's selectedTools are the catalog's tools (after the project
	// boundary), not its whole list.
	toolSearch := false
	names, _ := res.Val("tools").([]string)
	for _, n := range names {
		if n == "ToolSearch" {
			toolSearch = true
		}
	}
	body := g.Clone()
	body.Set("toolSearch", toolSearch)
	sec := s.turnPromptSection(ctx, "guide", body)
	sec.Set("toolSearch", toolSearch)
	out.Set("guide", sec)
}
