package ai

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"github.com/yetone/alma/server-go/ai/provider"
)

// RetryEvent describes a retryable failure reported right before Retry sleeps
// through the backoff delay.
type RetryEvent struct {
	Attempt     int           // 1-based upcoming attempt number (e.g. 2 of 3)
	MaxAttempts int           // total attempts including the initial try (MaxRetries + 1)
	Delay       time.Duration // backoff duration before the upcoming attempt
	StatusCode  int           // HTTP status code when available, else 0
	Error       error         // the failure that triggered this retry
}

// RetrySettings configures retryWithExponentialBackoffRespectingRetryHeaders.
type RetrySettings struct {
	MaxRetries    int
	InitialDelay  time.Duration // default 2s
	BackoffFactor float64       // default 2
	// Sleep is the delay function (tests); it returns ctx.Err() on abort.
	Sleep func(ctx context.Context, d time.Duration) error
	// OnRetry is called immediately before sleeping for a retryable failure.
	OnRetry func(RetryEvent)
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
	a, ok := err.(*provider.APICallError)
	if !ok || !a.IsRetryable {
		return false
	}
	return !cannotPass(a)
}

var usageLimitRe = regexp.MustCompile(`(?i)usage limit|usage_limit|insufficient_quota|exceeded your current quota|quota (?:has been )?exceeded|out of credits|credit balance is too low|insufficient (?:balance|credits?)|billing hard limit|余额不足|额度已用完|用量已达上限`)

// cannotPass: a retryable-looking error that the seconds of a backoff do not
// change (Discord, Sloan: 26 of 30 retried turns). A refused connection or an
// unknown host (a local proxy that is not running), or a 429 that is a spent
// usage limit ("not asked again before 03:50 UTC-5") — three attempts each,
// up to 374s of waiting, for an answer already certain on the first.
func cannotPass(a *provider.APICallError) bool {
	if errors.Is(a.Cause, syscall.ECONNREFUSED) {
		return true
	}
	var dns *net.DNSError
	if errors.As(a.Cause, &dns) && dns.IsNotFound {
		return true
	}
	return a.StatusCode == 429 && (usageLimitRe.MatchString(a.Message) || usageLimitRe.MatchString(a.ResponseBody))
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

func retryStatusCode(err error) int {
	var a *provider.APICallError
	if errors.As(err, &a) && a != nil {
		return a.StatusCode
	}
	return 0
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
			wait := retryDelay(err, delay)
			if s.OnRetry != nil {
				s.OnRetry(RetryEvent{
					Attempt:     try + 1,
					MaxAttempts: s.MaxRetries + 1,
					Delay:       wait,
					StatusCode:  retryStatusCode(err),
					Error:       err,
				})
			}
			if serr := sleep(ctx, wait); serr != nil {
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
