package iabhost

import (
	"io"
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ServeNode answers Node (NodeBridgePath, secret already checked):
//
//	{op:"close-phones", code, reason} → {}: a paired phone was removed
func (h *Hub) ServeNode(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	v, err := jsonx.Parse(data)
	in, ok := jsonx.AsObject(v)
	if err != nil || !ok || in.Val("op") != "close-phones" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	code := 4001.0
	if c, ok := in.Val("code").(float64); ok {
		code = c
	}
	reason, _ := in.Val("reason").(string)
	h.ClosePhones(int(code), reason)
	httpx.JSON(w, r, http.StatusOK, jsonx.NewObject())
}
