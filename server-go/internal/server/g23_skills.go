package server

// G23: a skill write while the lazy Node child is idle. DELETE
// /api/skills/:id and POST /api/skills/refresh (`alma skill create` lands
// there) sent Node the effect's reference-index half — the deleted skill's
// indexBodyReferences, reindexSkillBodies after the refresh — which woke
// it. Go now writes those reference_links rows itself (refs.IndexBody, the
// snippet port of indexBodyReferences), so the refs graph Go answers sees
// them at once, and Node, which loads its skills cache when it starts, is
// left the cache patches it does without. The broadcast is Go's when it
// owns /ws/skills; otherwise the effect still goes to Node.
// Kill switch: ALMA_NODE_GEN_LAZY_SKILLS=1.

import (
	"context"

	"github.com/yetone/alma/server-go/internal/refs"
)

func (s *Server) skillsIdle() bool { return s.idleFor("SKILLS") }

// indexSkillBody is indexBodyReferences(formatReferenceUri('skill', name), body).
func (s *Server) indexSkillBody(ctx context.Context, name, body string) {
	if db := s.DB(); db != nil {
		refs.IndexBody(ctx, db, refs.FormatURI("skill", name), body)
	}
}
