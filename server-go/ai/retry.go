package ai

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/yetone/alma/server-go/ai/provider"
)

// RetrySettings configures retryWithExponentialBackoffRespectingRetryHeaders.
type RetrySettings struct {
	MaxRetries       int
	InitialDelay     time.Duration // default 2s
	BackoffFactor    float64       // default 2
	// Sleep is the delay function (tests); it returns ctx.Err() on abort.
	Sleep func(ctx context.Context, d time.Duration) error
}

func defaultSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return &AbortError{Reason: errors.New("Delay was aborted")}
	case <-t.C:
		return nil
	}
}

func isAbortError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ae *AbortError
	if errors.As(err, &ae) {
		return true
	}
	n := errorName(err)
	return n == "AbortError" || n == "ResponseAborted" || n == "TimeoutError"
}

func isRetryable(err error) bool {
	var ae *provider.APICallError
	if errors.As(err, &ae) && ae == err {
		return ae.IsRetryable
	}
	if a, ok := err.(*provider.APICallError); ok {
		return a.IsRetryable
	}
	return false
}

func retryDelay(err error, backoff time.Duration) time.Duration {
	a, ok := err.(*provider.APICallError)
	if !ok {
		var inner *provider.APICallError
		if errors.As(errors.Unwrap(err), &inner) {
			a = inner
		}
	}
	if a == nil || a.ResponseHeaders == nil {
		return backoff
	}
	var ms *float64
	if v := a.ResponseHeaders["retry-after-ms"]; v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			ms = &f
		}
	}
	if v := a.ResponseHeaders["retry-after"]; v != "" && ms == nil {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			x := f * 1000
			ms = &x
		} else if t, err := http.ParseTime(v); err == nil {
			x := float64(time.Until(t).Milliseconds())
			ms = &x
		}
	}
	bms := float64(backoff.Milliseconds())
	if ms != nil && !math.IsNaN(*ms) && *ms >= 0 && (*ms < 60000 || *ms < bms) {
		return time.Duration(*ms * float64(time.Millisecond))
	}
	return backoff
}

// Retry runs f with exponential backoff, retrying retryable APICallErrors
// and honoring retry-after(-ms) headers (prepareRetries).
func Retry[T any](ctx context.Context, s RetrySettings, f func() (T, error)) (T, error) {
	delay := s.InitialDelay
	if delay == 0 {
		delay = 2 * time.Second
	}
	factor := s.BackoffFactor
	if factor == 0 {
		factor = 2
	}
	sleep := s.Sleep
	if sleep == nil {
		sleep = defaultSleep
	}
	var errs []error
	for {
		v, err := f()
		if err == nil {
			return v, nil
		}
		var zero T
		if isAbortError(err) || s.MaxRetries == 0 {
			return zero, err
		}
		msg := provider.GetErrorMessage(err)
		errs = append(errs, err)
		try := len(errs)
		if try > s.MaxRetries {
			return zero, &RetryError{Message: fmt.Sprintf("Failed after %d attempts. Last error: %s", try, msg),
				Reason: "maxRetriesExceeded", Errors: errs, LastError: err}
		}
		if isRetryable(err) {
			if serr := sleep(ctx, retryDelay(err, delay)); serr != nil {
				return zero, serr
			}
			delay = time.Duration(float64(delay) * factor)
			continue
		}
		if try == 1 {
			return zero, err
		}
		return zero, &RetryError{Message: fmt.Sprintf("Failed after %d attempts with non-retryable error: '%s'", try, msg),
			Reason: "errorNotRetryable", Errors: errs, LastError: err}
	}
}
