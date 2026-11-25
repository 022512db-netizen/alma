package app

import "github.com/yetone/alma/desktop-native/internal/herdr"

// m2HdcSig is what of a herdr chat's items changes its height as it
// streams: the count, and the last item's text, summary, images and tool
// result. hdcChatView pins to the end in the frame it changes, so the
// grown content shows at the end at once (origin's ResizeObserver pins
// before the paint); a change it does not see (an image loading) still
// pins a frame late, when MaxY moves.
type m2HdcSig struct {
	n                        int
	id                       string
	text, summary, images    int
	result, resultImages     int
	hasResult, done, hasTool bool
	sending                  int // messages shown as sent (herdr/chat_sending.go)
}

func m2HdcSigOf(items []herdr.ChatItem) m2HdcSig {
	s := m2HdcSig{n: len(items)}
	if len(items) == 0 {
		return s
	}
	it := &items[len(items)-1]
	s.id, s.text, s.summary, s.images = it.ID, len(it.Text), len(it.Summary), len(it.Images)
	if t := it.Tool; t != nil {
		s.hasTool, s.result, s.resultImages, s.hasResult, s.done = true, len(t.Result), len(t.ResultImages), t.HasResult, t.Done
	}
	return s
}
