package memories

import (
	"errors"
	"testing"
)

func TestG467WakeWhy(t *testing.T) {
	var w interface{ WakeWhy() string }
	if err := toNode("thread"); !errors.Is(err, ErrToNode) || !errors.As(err, &w) || w.WakeWhy() != "thread" || err.Error() != "memories: Node runs the memory step: thread" {
		t.Fatal(err)
	}
	if err := toNode("tool model: some error text"); !errors.As(err, &w) || w.WakeWhy() != "" {
		t.Fatal(err)
	}
}
