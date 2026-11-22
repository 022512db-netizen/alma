package cron

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestPersonalStepG11(t *testing.T) {
	h := newHarness(t)
	step := func(s string) (string, error) {
		v, err := h.s.PersonalStep(mustParse(t, s).(*jsonx.Object))
		if err != nil {
			return "", err
		}
		return jsonx.MarshalString(v), nil
	}
	if got, err := step(`{"op":"listJobs"}`); err != nil || got != `[]` {
		t.Fatalf("list: %s %v", got, err)
	}
	got, err := step(`{"op":"addJob","opts":{"name":"check-in","scheduleType":"every","schedule":"5m","executionMode":"main","payload":{"personalCheckIn":true}}}`)
	if err != nil {
		t.Fatal(err)
	}
	job := mustParse(t, got).(*jsonx.Object)
	id, _ := job.Val("id").(string)
	if id == "" || job.Val("name") != "check-in" {
		t.Fatalf("add: %s", got)
	}
	if got, err := step(`{"op":"updateJob","id":"` + id + `","patch":{"name":"renamed"}}`); err != nil || mustParse(t, got).(*jsonx.Object).Val("name") != "renamed" {
		t.Fatalf("update: %s %v", got, err)
	}
	if got, err := step(`{"op":"updateJob","id":"nope","patch":{}}`); err != nil || got != `null` {
		t.Fatalf("update missing: %s %v", got, err)
	}
	if got, err := step(`{"op":"listJobs"}`); err != nil || len(mustParse(t, got).([]any)) != 1 {
		t.Fatalf("list after add: %s %v", got, err)
	}
	if got, err := step(`{"op":"removeJob","id":"` + id + `"}`); err != nil || got != `true` {
		t.Fatalf("remove: %s %v", got, err)
	}
	if got, err := step(`{"op":"removeJob","id":"` + id + `"}`); err != nil || got != `false` {
		t.Fatalf("remove again: %s %v", got, err)
	}
	if _, err := step(`{"op":"zap"}`); err == nil || err.Error() != "unknown cron step zap" {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := step(`{}`); err == nil || err.Error() != "unknown cron step undefined" {
		t.Fatalf("no op: %v", err)
	}
	if _, err := step(`{"op":5}`); !errors.Is(err, ErrPersonalNode) {
		t.Fatalf("number op: %v", err)
	}
}
