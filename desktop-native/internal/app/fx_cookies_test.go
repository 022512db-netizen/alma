package app

import (
	"errors"
	"testing"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/api"
)

type fxCkStore struct {
	set  []string
	fail string
}

func (s *fxCkStore) List(mygo.CookieFilter) ([]mygo.Cookie, error) { return nil, nil }
func (s *fxCkStore) Delete(mygo.Cookie) error                      { return nil }
func (s *fxCkStore) Set(c mygo.Cookie) error {
	if c.Name == s.fail {
		return errors.New("bad cookie " + c.Name)
	}
	s.set = append(s.set, c.Name)
	return nil
}

func TestFxCkImportAborts(t *testing.T) {
	valid := []api.BrToolCookie{{Name: "a", Domain: ".x.com", Value: "1"}, {Name: "b", Domain: ".x.com", Value: "2"}, {Name: "c", Domain: ".x.com", Value: "3"}}
	signIn, tool := &fxCkStore{}, &fxCkStore{fail: "b"}
	n, stop, err := fxCkImportSet(signIn, tool, valid)
	if err == nil || stop != 1 || n != 1 {
		t.Fatalf("n %d stop %d err %v, want 1, 1, an error", n, stop, err)
	}
	// main.ts: a set before the tool session's, nothing after the failure.
	if len(signIn.set) != 2 || signIn.set[1] != "b" || len(tool.set) != 1 {
		t.Errorf("sign-in %v tool %v", signIn.set, tool.set)
	}
	signIn, tool = &fxCkStore{}, &fxCkStore{}
	if n, stop, err := fxCkImportSet(signIn, tool, valid); err != nil || stop != -1 || n != 3 {
		t.Errorf("clean import: %d %d %v", n, stop, err)
	}
}
