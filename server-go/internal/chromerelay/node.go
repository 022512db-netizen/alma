package chromerelay

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ServeNode answers Node (NodeBridgePath, secret already checked):
//
//	{op:"request", method, params} → {result} | {error}: sendRequest for
//	                                 Node's element tools; a request whose
//	                                 answer never settles is never answered
//	{op:"state"}                   → {seq, connected, attachedTabs}
//	{op:"token"}                   → {token}: getToken()
//	{op:"close-phones", code, reason} → {}: a paired phone was removed
//	{op:"element", name, tabId, selector, text, pressEnter, index,
//	 allowHidden} → {result} | {error}: click, type, read or read-dom for
//	                                 Node's agent tools (B71); click and
//	                                 type always answer a result
//	{op:"route", name}             → {status, body}: one of the routes that
//	                                 do not read the body (status, token,
//	                                 regenerate, launch, extension-path),
//	                                 for a request the Go route deferred
func (h *Hub) ServeNode(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, httpx.BodyLimit+1<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	v, err := jsonx.Parse(data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	in, ok := jsonx.AsObject(v)
	if !ok {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	out := jsonx.NewObject()
	switch in.Val("op") {
	case "request":
		method, _ := in.Val("method").(string)
		params, _ := jsonx.AsObject(in.Val("params"))
		res, err := h.Request(method, params)
		if errors.Is(err, errHung) {
			<-r.Context().Done()
			return
		}
		if err != nil {
			out.Set("error", err.Error())
		} else {
			setDef(out, "result", res)
		}
	case "state":
		// Node's chromeRelayManager pulls this when it starts (useGoServer):
		// how a Node woken after a change Go did not push (G23) learns it.
		out = h.State()
		h.cfg.Logf("[ChromeRelay] Node's mirror pulled the state: seq %v, connected %v", out.Val("seq"), out.Val("connected"))
	case "token":
		out.Set("token", h.Token(r.Context()))
	case "close-phones":
		code := 4001.0
		if c, ok := in.Val("code").(float64); ok {
			code = c
		}
		reason, _ := in.Val("reason").(string)
		h.ClosePhones(int(code), reason)
	case "element":
		var res *jsonx.Object
		var err error
		arg := func(k string) any { return field(in, k) }
		switch in.Val("name") {
		case "click":
			res, err = h.Click(arg("tabId"), arg("selector"), arg("index"), arg("allowHidden"))
		case "type":
			res, err = h.Type(arg("tabId"), arg("selector"), arg("text"), arg("pressEnter"))
		case "read":
			res, err = h.ReadContent(r.Context(), arg("tabId"))
		case "read-dom":
			res, err = h.ReadDom(arg("tabId"))
		default:
			http.Error(w, "unknown element op", http.StatusBadRequest)
			return
		}
		if errors.Is(err, errHung) {
			<-r.Context().Done()
			return
		}
		if err != nil {
			out.Set("error", err.Error())
		} else {
			out.Set("result", res)
		}
	case "route":
		routes := map[any]func(http.ResponseWriter, *http.Request, []byte, bool) error{
			"status":         h.status,
			"token":          h.getToken,
			"regenerate":     h.regenerate,
			"launch":         h.launch,
			"extension-path": h.extensionPath,
		}
		fn := routes[in.Val("name")]
		if fn == nil {
			http.Error(w, "unknown route", http.StatusBadRequest)
			return
		}
		rec := httptest.NewRecorder()
		if err := fn(rec, r, nil, false); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		body, err := jsonx.Parse(rec.Body.Bytes())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		out.Set("status", float64(rec.Code))
		out.Set("body", body)
	default:
		http.Error(w, "unknown op", http.StatusBadRequest)
		return
	}
	httpx.JSON(w, r, http.StatusOK, out)
}
