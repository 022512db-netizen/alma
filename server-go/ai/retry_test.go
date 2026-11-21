package ai

import (
	"context"
	"errors"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/provider"
)

func TestRetry(t *testing.T) {
	var slept []time.Duration
	s := RetrySettings{MaxRetries: 2, Sleep: func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }}
	apiErr := func(retry bool, h map[string]string) error {
		return &provider.APICallError{Message: "boom", IsRetryable: retry, ResponseHeaders: h, StatusCode: 500}
	}

	// exhausted: backoff 2s, 4s; header retry-after-ms wins when small.
	n := 0
	_, err := Retry(context.Background(), s, func() (int, error) {
		n++
		if n == 1 {
			return 0, apiErr(true, map[string]string{"retry-after-ms": "5"})
		}
		return 0, apiErr(true, nil)
	})
	var re *RetryError
	if !errors.As(err, &re) || re.Reason != "maxRetriesExceeded" || re.Message != "Failed after 3 attempts. Last error: AI_APICallError: boom" {
		t.Fatalf("err %v", err)
	}
	if len(slept) != 2 || slept[0] != 5*time.Millisecond || slept[1] != 4*time.Second {
		t.Fatalf("slept %v", slept)
	}

	// non-retryable first try: rethrown as is.
	_, err = Retry(context.Background(), s, func() (int, error) { return 0, apiErr(false, nil) })
	if _, ok := err.(*provider.APICallError); !ok {
		t.Fatalf("want raw APICallError, got %T", err)
	}

	// non-retryable after a retry.
	n = 0
	_, err = Retry(context.Background(), s, func() (int, error) {
		n++
		return 0, apiErr(n == 1, nil)
	})
	if !errors.As(err, &re) || re.Reason != "errorNotRetryable" || re.Message != "Failed after 2 attempts with non-retryable error: 'AI_APICallError: boom'" {
		t.Fatalf("err %v", err)
	}

	// success after retry.
	n = 0
	v, err := Retry(context.Background(), s, func() (int, error) {
		n++
		if n < 2 {
			return 0, apiErr(true, nil)
		}
		return 7, nil
	})
	if err != nil || v != 7 {
		t.Fatalf("v %d err %v", v, err)
	}

	// abort errors are rethrown.
	_, err = Retry(context.Background(), s, func() (int, error) { return 0, context.Canceled })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("abort %v", err)
	}
}

func TestRetryStopsOnWhatCannotPass(t *testing.T) {
	s := RetrySettings{MaxRetries: 2, Sleep: func(context.Context, time.Duration) error { return nil }}
	for name, e := range map[string]*provider.APICallError{
		"refused": {Message: "Cannot connect to API: connection refused", IsRetryable: true,
			Cause: &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connect", Err: syscall.ECONNREFUSED}}},
		"no such host": {Message: "Cannot connect to API: no such host", IsRetryable: true, Cause: &net.DNSError{Err: "no such host", Name: "x.invalid", IsNotFound: true}},
		"usage limit":  {Message: "The usage limit has been reached (not asked again before 03:50 UTC-5)", StatusCode: 429, IsRetryable: true},
		"quota body":   {Message: "Too Many Requests", StatusCode: 429, IsRetryable: true, ResponseBody: `{"error":{"code":"insufficient_quota"}}`},
	} {
		n := 0
		_, err := Retry(context.Background(), s, func() (int, error) { n++; return 0, e })
		if n != 1 || err != error(e) {
			t.Fatalf("%s: %d attempts, err %v", name, n, err)
		}
	}
	n := 0
	_, _ = Retry(context.Background(), s, func() (int, error) {
		n++
		return 0, &provider.APICallError{Message: "Too Many Requests", StatusCode: 429, IsRetryable: true}
	})
	if n != 3 {
		t.Fatalf("a plain 429 is retried: %d attempts", n)
	}
}
