//go:build race

package bots

// roomTestScale stretches the whole-room tests' clock: under the race
// detector every step costs several times more, and at the normal scale
// that overhead, not the scheduling under test, decides who goes first.
const roomTestScale = 3
