package app

// An edit chip whose image the bubble is already loading waits for that
// load instead of fetching the image a second time (the chip's <img> and
// the bubble's share the browser's one request for the url).

type z5PicWaiter struct {
	pic *cvTeamPic
	att *cmpAtt
}

var z5PicWaiters = map[*App]map[string][]z5PicWaiter{}

// z5PicWait fills at.thumb when pic, loading, arrives.
func (a *App) z5PicWait(u string, pic *cvTeamPic, at *cmpAtt) {
	m := z5PicWaiters[a]
	if m == nil {
		m = map[string][]z5PicWaiter{}
		z5PicWaiters[a] = m
	}
	m[u] = append(m[u], z5PicWaiter{pic, at})
}

// z5PicDone runs on the UI thread when msgPic's fetch of u settles.
func (a *App) z5PicDone(u string, pic *cvTeamPic) {
	m := z5PicWaiters[a]
	ws := m[u]
	if len(ws) == 0 {
		return
	}
	var keep, retry []z5PicWaiter
	for _, w := range ws {
		switch {
		case w.pic != pic:
			keep = append(keep, w)
		case w.att.thumb != nil:
		case pic.src != nil:
			w.att.thumb = pic.src
		default:
			retry = append(retry, w)
		}
	}
	if m[u] = keep; len(keep) == 0 {
		delete(m, u)
	}
	if len(m) == 0 {
		delete(z5PicWaiters, a)
	}
	// The bubble's load failed: the chip's <img> asks again on its own.
	for _, w := range retry {
		a.x1EditThumb(w.att, u)
	}
}
