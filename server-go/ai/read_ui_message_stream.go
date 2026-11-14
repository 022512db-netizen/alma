package ai

import (
	"errors"
	"iter"
)

// ReadUIMessageStreamOptions configures ReadUIMessageStream.
type ReadUIMessageStreamOptions struct {
	// Message is the assistant message to continue (resume); nil starts a
	// new one. It is copied, not mutated.
	Message *UIMessage
	Stream  iter.Seq2[UIMessageChunk, error]
	// OnError receives 'error' chunks and stream errors.
	OnError func(err error)
	// TerminateOnError ends the output with the first error.
	TerminateOnError bool
}

// errControllerClosed is what enqueueing into the errored output throws.
var errControllerClosed = &TypeError{Message: "Invalid state: Controller is already closed"}

// TypeError is a JS TypeError.
type TypeError struct{ Message string }

func (e *TypeError) Error() string { return e.Message }

// Name is the JS error name.
func (e *TypeError) Name() string { return "TypeError" }

// ReadUIMessageStream mirrors readUIMessageStream: it yields a snapshot
// (deep copy) of the assistant message after every change. With
// TerminateOnError the first error is yielded as the final element; without
// it errors only reach OnError and the output ends normally.
//
// Like ai, processing continues after a terminating error until the next
// message snapshot would be emitted (that enqueue fails with a TypeError,
// which is reported to OnError too). Breaking out of the loop stops
// consuming opts.Stream (ai keeps draining it in the background).
func ReadUIMessageStream(opts ReadUIMessageStreamOptions) iter.Seq2[UIMessage, error] {
	return func(yield func(UIMessage, error) bool) {
		var last *UIMessage
		id := ""
		if opts.Message != nil {
			c := opts.Message.Clone()
			last = &c
			id = c.ID
		}
		state := CreateStreamingUIMessageState(last, id)
		hasErrored := false
		stopped := false // consumer broke out, or the output errored
		var writeErr error
		handleError := func(err error) {
			if opts.OnError != nil {
				opts.OnError(err)
			}
			if !hasErrored && opts.TerminateOnError {
				hasErrored = true
				if !stopped {
					stopped = true
					yield(UIMessage{}, err)
				}
			}
		}
		write := func() {
			if writeErr != nil {
				return
			}
			if hasErrored {
				writeErr = errControllerClosed
				return
			}
			if stopped {
				return
			}
			if !yield(state.Message.Clone(), nil) {
				stopped = true
			}
		}
		popts := ProcessUIMessageStreamOptions{State: state, Write: write, OnError: handleError}
		for chunk, err := range opts.Stream {
			if err == nil {
				err = applyUIMessageChunk(state, chunk, popts)
			}
			if err == nil && writeErr != nil {
				err = writeErr
			}
			if err != nil {
				handleError(err)
				return
			}
			if stopped && !hasErrored {
				return
			}
		}
	}
}

// IsUIMessageStreamError reports a *UIMessageStreamError.
func IsUIMessageStreamError(err error) bool {
	var e *UIMessageStreamError
	return errors.As(err, &e)
}
