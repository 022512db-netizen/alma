package herdr

// choice.go: the choice on an agent's screen, for the lead's panel
// (internal/server/g159_leadask.go), and the pull request of a folder.

import (
	"context"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ScreenOption is one row of a choice; Num is what POST /api/herdr/answer
// takes. Box is a row with a check box, Text one that takes your own words.
type ScreenOption struct {
	Num                int
	Label              string
	Box, Checked, Text bool
}

// ScreenChoice is parsePrompt's result in plain fields. Multi has check
// boxes and a Submit row.
type ScreenChoice struct {
	Question, Title, Detail, Code string
	Multi                         bool
	Options                       []ScreenOption
}

// ReadChoice is the choice waiting on screen, nil for none.
func ReadChoice(screen string) *ScreenChoice {
	p := parsePrompt(screen)
	if p == nil || len(p.options) == 0 {
		return nil
	}
	c := &ScreenChoice{}
	if p.question != nil {
		c.Question = jsTrim(*p.question)
	}
	if x := p.context; x != nil {
		c.Title = jsTrim(x.title)
		c.Detail = jsTrim(strings.Join(append(append([]string{}, x.detail...), x.notes...), "\n"))
		switch {
		case x.command != nil:
			c.Code = *x.command
		case x.raw != nil:
			c.Code = *x.raw
		}
	}
	for i, o := range p.options {
		op := ScreenOption{Num: i + 1, Label: o.label, Text: isFreeText(p, i)}
		if o.checked != nil {
			op.Box, op.Checked = true, *o.checked
			c.Multi = c.Multi || p.submit != nil
		}
		c.Options = append(c.Options, op)
	}
	return c
}

// ScreenText is the text of a pane.read result.
func ScreenText(result any) (string, bool) {
	t, bad := readText(result)
	return t, !bad && t != ""
}

// FolderPR is the pull request of the branch cwd is on, as GET prs has it;
// nil for none.
func (s *Service) FolderPR(ctx context.Context, cwd string) *jsonx.Object {
	if cwd == "" {
		return nil
	}
	pr := s.prs.forFolder(ctx, cwd)
	if pr == nil {
		return nil
	}
	return pr.object()
}
