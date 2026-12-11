package providers

import "errors"

// G349: an unported request says which input Go does not send the way
// Node would, as a fixed phrase for the Node wake reason.
type unportedWhy struct{ why string }

func (e *unportedWhy) Error() string { return errUnported.Error() + ": " + e.why }
func (e *unportedWhy) Unwrap() error { return errUnported }

func unportedBecause(why string) error { return &unportedWhy{why: why} }

// UnportedWhy is why Unported(err) holds ("" when it is not said).
func UnportedWhy(err error) string {
	var u *unportedWhy
	switch {
	case errors.As(err, &u):
		return u.why
	case errors.Is(err, errSystemProxy):
		return "system proxy"
	}
	return ""
}
