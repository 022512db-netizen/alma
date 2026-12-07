//go:build windows

package secdesk

import (
	"encoding/binary"
	"errors"
	"time"
	"unicode/utf16"
)

// Unlock outcomes, as the phone's unlock card takes them.
const (
	Unlocked    = "unlocked"
	NotLocked   = "not_locked"
	StillLocked = "still_locked"
)

const (
	vkBack    = 0x08
	vkReturn  = 0x0D
	vkSpace   = 0x20
	vkControl = 0x11
	keyUp     = 0x0002
	keyUni    = 0x0004
)

// key is one keyboard INPUT: a virtual key, or a UTF-16 unit (uni).
type key struct {
	vk, unit uint16
	up, uni  bool
}

func tap(vk uint16) []key { return []key{{vk: vk}, {vk: vk, up: true}} }

// encodeKeys lays keys out as 64-bit INPUT structs (INPUT_KEYBOARD).
func encodeKeys(keys []key) []byte {
	raw := make([]byte, len(keys)*InputSize)
	for i, k := range keys {
		e := raw[i*InputSize:]
		binary.LittleEndian.PutUint32(e[0:], 1)
		var flags uint32
		if k.up {
			flags |= keyUp
		}
		if k.uni {
			flags |= keyUni
			binary.LittleEndian.PutUint16(e[10:], k.unit)
		} else {
			binary.LittleEndian.PutUint16(e[8:], k.vk)
		}
		binary.LittleEndian.PutUint32(e[12:], flags)
	}
	return raw
}

func (c *Client) keys(secureOnly bool, keys []key) error {
	if secureOnly {
		return c.InputSecure(encodeKeys(keys), len(keys))
	}
	return c.Input(encodeKeys(keys), len(keys))
}

// passwordKeys: select-all and delete what the box holds, then the
// password as UTF-16 units (any layout, any script).
func passwordKeys(password string) []key {
	keys := []key{{vk: vkControl}, {vk: 'A'}, {vk: 'A', up: true}, {vk: vkControl, up: true}}
	keys = append(keys, tap(vkBack)...)
	for _, u := range utf16.Encode([]rune(password)) {
		keys = append(keys, key{unit: u, uni: true}, key{unit: u, uni: true, up: true})
	}
	return keys
}

// Unlock types password into Windows' sign-in screen.
//
// The curtain (the time and the date) is lifted with Ctrl+Alt+Del, which
// the service sends, or a key if Ctrl+Alt+Del isn't allowed. Space then
// closes "The password is incorrect" if a try before left it up (on the
// box itself it is only a character, cleared next; Enter there would sign
// in with an empty password, and Esc doesn't close the message). The box
// is cleared and the password typed with secure-only input, so not a key
// of it can reach the user's desktop if the session unlocked or the box
// went away meanwhile; Enter submits it, and the session is watched until
// it unlocks.
func (c *Client) Unlock(password string) (string, error) {
	st, err := c.State()
	if err != nil {
		return "", err
	}
	if !st.Locked {
		return NotLocked, nil
	}
	if !st.Secure {
		_ = c.SAS()
		if !c.waitSecure(2 * time.Second) {
			_ = c.keys(false, tap(vkControl))
			if !c.waitSecure(2 * time.Second) {
				return "", errors.New("Windows didn't show its sign-in screen")
			}
		}
		if st, err := c.State(); err == nil && !st.Locked {
			return Unlocked, nil
		}
		// The box takes the focus a moment after the screen shows.
		time.Sleep(600 * time.Millisecond)
	}
	if err := c.keys(true, tap(vkSpace)); err == nil {
		time.Sleep(500 * time.Millisecond)
	}
	if err := c.keys(true, passwordKeys(password)); err != nil {
		if errors.Is(err, ErrNotSecure) {
			if st, e := c.State(); e == nil && !st.Locked {
				return Unlocked, nil // signed in at the computer meanwhile
			}
			return "", errors.New("Windows closed its sign-in screen before the password went in; try again")
		}
		return "", err
	}
	// A PIN may have signed in by itself as its last digit went in: then
	// Enter would land in an app.
	time.Sleep(150 * time.Millisecond)
	if st, err := c.State(); err == nil && !st.Locked {
		return Unlocked, nil
	}
	if err := c.keys(true, tap(vkReturn)); err != nil && !errors.Is(err, ErrNotSecure) {
		return "", err
	}
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
		st, err := c.State()
		if err != nil {
			return "", err
		}
		if !st.Locked {
			return Unlocked, nil
		}
	}
	// "The password is incorrect": close it, so the sign-in screen shows
	// the box again (if it hasn't come up yet, the next try closes it).
	// Space, not Enter, for if it closed already. Secure-only: it can't
	// reach an app.
	_ = c.keys(true, tap(vkSpace))
	return StillLocked, nil
}

func (c *Client) waitSecure(d time.Duration) bool {
	for deadline := time.Now().Add(d); time.Now().Before(deadline); {
		if st, err := c.State(); err == nil && (st.Secure || !st.Locked) {
			return true
		}
		time.Sleep(75 * time.Millisecond)
	}
	return false
}

var pLockWorkStation = user32.NewProc("LockWorkStation")

// Lock locks this process's session.
func Lock() error {
	if r, _, err := pLockWorkStation.Call(); r == 0 {
		return err
	}
	return nil
}
