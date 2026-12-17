package server

import (
	"sync"
	"testing"
	"time"
)

func TestLimitResume(t *testing.T) {
	now := time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	got := map[string][]time.Time{}
	done := make(chan struct{}, 16)
	l := &limitResume{now: func() time.Time { return now }, set: func(id string, at time.Time) bool {
		mu.Lock()
		got[id] = append(got[id], at)
		mu.Unlock()
		done <- struct{}{}
		return true
	}}
	wait := func() {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("not scheduled")
		}
	}
	quiet := func() {
		select {
		case <-done:
			t.Fatal("scheduled when it should not be")
		case <-time.After(50 * time.Millisecond):
		}
	}

	// A 429 with a reset time: continues just after it.
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"a","error":"x","details":{"statusCode":429,"resetAt":"2026-12-11T05:00:00.000Z"}}}`))
	wait()
	if want := time.Date(2026, 12, 11, 5, 0, 30, 0, time.UTC); !got["a"][0].Equal(want) {
		t.Fatalf("at %v, want %v", got["a"][0], want)
	}

	// No reset time: the backoff, longer each time, at most four in a row.
	for i, d := range []time.Duration{5 * time.Minute, 15 * time.Minute, 45 * time.Minute, 45 * time.Minute} {
		l.observe([]byte(`{"type":"generation_error","data":{"threadId":"b","details":{"type":"rate_limit_error"}}}`))
		wait()
		if !got["b"][i].Equal(now.Add(d)) {
			t.Fatalf("try %d at %v, want +%v", i, got["b"][i], d)
		}
	}
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"b","details":{"type":"rate_limit_error"}}}`))
	quiet()
	// A finished turn starts the count again.
	unset := make(chan time.Time, 1)
	l.unset = func(id string, at time.Time) { unset <- at }
	l.observe([]byte(`{"type":"generation_completed","data":{"threadId":"b"}}`))
	select {
	case at := <-unset:
		if !at.Equal(now.Add(45 * time.Minute)) {
			t.Fatalf("dropped the resume at %v", at)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a finished turn left its resume waiting")
	}
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"b","details":{"statusCode":429}}}`))
	wait()

	// Not armed: an exhausted quota with no reset, a cron run, another
	// error, or a frame that only mentions one.
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"c","details":{"code":"insufficient_quota"}}}`))
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"d","cronRunId":"r1","details":{"statusCode":429}}}`))
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"e","details":{"statusCode":500}}}`))
	l.observe([]byte(`{"type":"message_delta","data":{"threadId":"f","delta":"generation_error"}}`))
	quiet()

	// An exhausted quota that says when it resets does continue.
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"g","details":{"code":"insufficient_quota","resetAt":"2026-12-12T00:00:00Z"}}}`))
	wait()

	// When general.autoResumeUsageLimit is disabled, nothing is scheduled.
	l.enabled = func() bool { return false }
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"h","details":{"statusCode":429,"resetAt":"2026-12-12T00:00:00Z"}}}`))
	quiet()
	l.enabled = nil

	// Incident-key dedup: duplicate 429 with the same resetAt minute does not re-arm.
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"a","details":{"statusCode":429,"resetAt":"2026-12-11T05:00:15.000Z"}}}`))
	quiet()
	// Duplicate 429 with same messageId and no resetAt also dedups.
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"m1","messageId":"msg-1","details":{"type":"rate_limit_error"}}}`))
	wait()
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"m1","messageId":"msg-1","details":{"type":"rate_limit_error"}}}`))
	quiet()

	// Expired resetAt (> 60s ago) must NOT arm and must NOT fall back to backoff.
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"exp","details":{"statusCode":429,"resetAt":"2026-12-11T01:58:00.000Z"}}}`))
	quiet()

	// Within 60s clock-skew grace: arms once at now + 30s, then dedups.
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"skew","details":{"statusCode":429,"resetAt":"2026-12-11T01:59:30.000Z"}}}`))
	wait()
	if !got["skew"][0].Equal(now.Add(30 * time.Second)) {
		t.Fatalf("skew grace at %v, want +30s", got["skew"][0])
	}
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"skew","details":{"statusCode":429,"resetAt":"2026-12-11T01:59:30.000Z"}}}`))
	quiet()

	// 30-day wait (within 35d max) is armed at resetAt + 30s.
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"m30","details":{"statusCode":429,"resetAt":"2027-01-10T02:00:00.000Z"}}}`))
	wait()
	if want := time.Date(2027, 1, 10, 2, 0, 30, 0, time.UTC); !got["m30"][0].Equal(want) {
		t.Fatalf("30d wait at %v, want %v", got["m30"][0], want)
	}

	// Window-aware fallback backoff when resetAt is absent.
	for i, d := range []time.Duration{2 * time.Hour, 6 * time.Hour, 12 * time.Hour} {
		l.observe([]byte(`{"type":"generation_error","data":{"threadId":"wk","details":{"statusCode":429,"message":"You've hit your weekly limit"}}}`))
		wait()
		if !got["wk"][i].Equal(now.Add(d)) {
			t.Fatalf("weekly backoff[%d] at %v, want +%v", i, got["wk"][i], d)
		}
	}
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"mo","details":{"statusCode":429,"windowKind":"monthly"}}}`))
	wait()
	if !got["mo"][0].Equal(now.Add(6 * time.Hour)) {
		t.Fatalf("monthly backoff at %v, want +6h", got["mo"][0])
	}
	l.observe([]byte(`{"type":"generation_error","data":{"threadId":"dy","details":{"statusCode":429,"message":"Daily quota exceeded"}}}`))
	wait()
	if !got["dy"][0].Equal(now.Add(30 * time.Minute)) {
		t.Fatalf("daily backoff at %v, want +30m", got["dy"][0])
	}
}

func TestLimitInfo(t *testing.T) {
	for _, c := range []struct {
		in           string
		limit, quota bool
	}{
		{`{"details":{"statusCode":429}}`, true, false},
		{`{"code":"RESOURCE_EXHAUSTED"}`, true, false},
		{`{"details":{"code":"insufficient_quota"}}`, true, true},
		{`{"details":{"code":429}}`, true, false},
		{`{"details":{"statusCode":401}}`, false, false},
	} {
		v := mustObj(t, c.in)
		limit, _, quota := limitInfo(v)
		if limit != c.limit || quota != c.quota {
			t.Errorf("%s: limit %v quota %v", c.in, limit, quota)
		}
	}
}
