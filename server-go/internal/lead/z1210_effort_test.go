package lead

import (
	"strings"
	"testing"
)

// An Alma child thinks at the lead chat's reasoning effort, or --effort's;
// a follow-up runs at the child's own (Discord: theearlywinter).
func TestSpawnEffort(t *testing.T) {
	r := newRig(t)
	r.f.threads["lead1"].effort = "high"
	must(r.svc.StartLead(r.ctx, obj(t, `{"ref":"alma:lead1"}`)))
	a := must(r.svc.Spawn(r.ctx, obj(t, `{"lead":"alma:lead1","title":"A","brief":"a"}`)))
	if e := r.f.threads[str(at(a, "open.threadId"))].effort; e != "high" || r.f.sentEfforts[0] != "high" {
		t.Fatalf("inherited: thread %q, sent %q", e, r.f.sentEfforts[0])
	}
	b := must(r.svc.Spawn(r.ctx, obj(t, `{"lead":"alma:lead1","title":"B","brief":"b","effort":"low"}`)))
	if e := r.f.threads[str(at(b, "open.threadId"))].effort; e != "low" || r.f.sentEfforts[1] != "low" {
		t.Fatalf("--effort: thread %q, sent %q", e, r.f.sentEfforts[1])
	}
	if _, err := r.svc.Spawn(r.ctx, obj(t, `{"lead":"alma:lead1","title":"C","brief":"c","effort":"huge"}`)); err == nil || !strings.Contains(err.Error(), "effort is") {
		t.Fatalf("bad effort: %v", err)
	}
	must(r.svc.Send(r.ctx, obj(t, `{"lead":"alma:lead1","child":"#2","text":"more"}`)))
	if e := r.f.sentEfforts[len(r.f.sentEfforts)-1]; e != "low" {
		t.Fatalf("follow-up effort %q", e)
	}
}
