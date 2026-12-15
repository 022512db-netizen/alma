package threadshttp

// G184: GET/PUT /api/threads/:threadId/context-images in Go (server.ts
// getThreadContextImages / setThreadContextImages over contextImages.ts):
// the images the next request would carry, from buildEffectiveMessages over
// the active path, and the thread's metadata.contextImageExclusions. A PUT
// sets the whole set ({excluded: [keys]}) or keeps the newest N images
// ({keepRecent: N}), with skipUpdatedAt and no broadcast, as Node's does.

import (
	"database/sql"
	"math"
	"net/http"

	"github.com/yetone/alma/server-go/internal/contextimages"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

func registerContextImages(r *router.Registry, s *Service) {
	r.Handle(http.MethodGet, "/api/threads/:threadId/context-images", Group, false, s.contextImagesGet)
	r.Handle(http.MethodPut, "/api/threads/:threadId/context-images", Group, true, s.contextImagesPut)
}

// threadContextImages is server.ts threadContextImages' list: the latest
// place of each image, nil thread when there is none.
func (s *Service) threadContextImages(r *http.Request, db *sql.DB, id string) (*jsonx.Object, []contextimages.Image, error) {
	t, err := s.activePathThread(r, db, id)
	if err != nil || t == nil {
		return nil, nil, err
	}
	msgs, _ := t.Val("messages").([]any)
	rows, err := effRows(msgs)
	if err != nil {
		return nil, nil, err
	}
	zone := HostZone()
	if zone == "" {
		zone = "UTC" // the sent-at line is text: no image depends on it
	}
	built, err := buildEffective(rows, zone)
	if err != nil {
		return nil, nil, err
	}
	in := make([]contextimages.Message, 0, len(built))
	for _, m := range built {
		if m.hasParts {
			in = append(in, contextimages.Message{ID: m.id, Role: m.role, Parts: m.parts})
		}
	}
	return t, contextimages.Latest(contextimages.List(in)), nil
}

func contextImagesAnswer(id string, images []contextimages.Image, excluded map[string]bool) []byte {
	list := make([]any, len(images))
	n := 0
	for i, img := range images {
		ex := excluded[img.Key]
		if ex {
			n++
		}
		list[i] = img.Object(ex)
	}
	o := jsonx.NewObject()
	o.Set("threadId", id)
	o.Set("images", list)
	o.Set("excludedCount", n)
	return jsonx.Marshal(o)
}

func (s *Service) contextImagesGet(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	id := router.Param(r, "threadId")
	t, images, err := s.threadContextImages(r, db, id)
	if err != nil {
		return err
	}
	if t == nil {
		httpx.Error(w, r, http.StatusNotFound, "Thread not found")
		return nil
	}
	httpx.Send(w, r, 200, "application/json; charset=utf-8", contextImagesAnswer(id, images, contextimages.Exclusions(t.Val("metadata"))))
	return nil
}

func (s *Service) contextImagesPut(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	in, ok := jsonBody(r, body, over)
	if !ok {
		return errDefer
	}
	id := router.Param(r, "threadId")
	t, images, err := s.threadContextImages(r, db, id)
	if err != nil {
		return err
	}
	if t == nil {
		httpx.Error(w, r, http.StatusNotFound, "Thread not found")
		return nil
	}
	var next []string
	if kr, has := in.Get("keepRecent"); has {
		n := jsonx.ToNumber(kr) // Number(body.keepRecent)
		if math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) || n < 0 {
			httpx.Error(w, r, http.StatusBadRequest, "keepRecent must be a whole number")
			return nil
		}
		next = []string{}
		if n < float64(len(images)) {
			for _, img := range images[:len(images)-int(n)] {
				next = append(next, img.Key)
			}
		}
	} else {
		next, ok = contextimages.Sanitize(in.Val("excluded"))
		if !ok {
			httpx.Error(w, r, http.StatusBadRequest, "excluded must be a list of image keys")
			return nil
		}
	}
	list := make([]any, len(next))
	for i, k := range next {
		list[i] = k
	}
	patch := jsonx.NewObject()
	patch.Set("contextImageExclusions", list)
	if msgs, ok := t.Val("messages").([]any); ok {
		if rows, rerr := effRows(msgs); rerr == nil {
			if usageMsgID := latestUsageMessageID(rows); usageMsgID != "" {
				if baseID, _, hasBase := contextimages.UsageBaseline(t.Val("metadata")); !hasBase || baseID != usageMsgID {
					prev := contextimages.ExclusionsSlice(t.Val("metadata"))
					prevAny := make([]any, len(prev))
					for i, k := range prev {
						prevAny[i] = k
					}
					base := jsonx.NewObject()
					base.Set("messageId", usageMsgID)
					base.Set("excluded", prevAny)
					patch.Set("contextImageExclusionsBaseline", base)
				}
			}
		}
	}
	upd := jsonx.NewObject()
	upd.Set("metadata", patch)
	err = writeTx(r.Context(), db, func(tx *sql.Tx) error {
		_, err := updateRow(tx, id, upd, true)
		return err
	})
	if err != nil {
		return err
	}
	excluded := map[string]bool{}
	for _, k := range next {
		excluded[k] = true
	}
	httpx.Send(w, r, 200, "application/json; charset=utf-8", contextImagesAnswer(id, images, excluded))
	return nil
}
