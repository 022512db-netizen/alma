package chromerelay

// The ChromeRelay* agent tools (electron/tools/chromeRelay.ts) for a Go turn.
// In go mode chromeRelayManager posts every request to this hub
// (/__alma_go/chrome-relay-node), so a Go turn runs the tools here instead of
// sending them to Node first: the same requests reach the extension, and the
// tool returns what chromeRelay.ts's execute would. The input is the tool's
// zod-parsed input (defaults filled).
//
// The extension tells the two apart only by request id: a turn's requests
// are treq_<n>_<ms>, Node's (and the routes') req_<n>_<ms>.

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodepath"
)

// ToolKind reports a ChromeRelay* tool RunTool runs.
func ToolKind(name string) bool {
	switch name {
	case "ChromeRelayListTabs", "ChromeRelayNavigate", "ChromeRelayClick", "ChromeRelayType", "ChromeRelayScreenshot",
		"ChromeRelayRead", "ChromeRelayReadDom", "ChromeRelayEval", "ChromeRelayScroll", "ChromeRelayUpload",
		"ChromeRelayBack", "ChromeRelayForward", "ChromeRelayCloseTab":
		return true
	}
	return false
}

// Hung reports RunTool's error for a request whose promise never settles in
// Node: the tool hangs until its timeout.
func (h *Hub) Hung(err error) bool { return errors.Is(err, errHung) }

// screenshotMaxModelWidth is CHROME_SCREENSHOT_MAX_MODEL_WIDTH.
const screenshotMaxModelWidth = 1024

// sips is ChromeRelayScreenshot's resize (macOS); tests replace it.
var sips = func(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/sips", args...).Run()
}

// RunTool runs the ChromeRelay* tool name with its parsed input (JSON) and
// returns its output (JSON). An error is the tool's throw (its message is
// what the model sees), or errHung (Hung).
func (h *Hub) RunTool(ctx context.Context, name string, input []byte) ([]byte, error) {
	in, err := jsonx.Parse(input)
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(in)
	if !ok {
		return nil, errors.New("chromerelay: tool input is not an object")
	}
	t := h.For(sessionOf(ctx))
	t.idPrefix = "treq_"
	out, err := t.runTool(ctx, name, o)
	if err != nil {
		return nil, err
	}
	return jsonx.Marshal(out), nil
}

func (h *Hub) runTool(ctx context.Context, name string, in *jsonx.Object) (*jsonx.Object, error) {
	arg := func(k string) any { return field(in, k) }
	switch name {
	case "ChromeRelayListTabs":
		tabs, err := h.Request("tabs.list", nil)
		if err != nil {
			return nil, err
		}
		o := jsonx.NewObject()
		setDef(o, "tabs", tabs)
		return o, nil
	case "ChromeRelayNavigate":
		return h.navigateTool(arg("tabId"), arg("url"))
	case "ChromeRelayClick":
		return h.inTab(arg("tabId"), func(tab any) (*jsonx.Object, error) {
			return h.Click(tab, arg("selector"), arg("index"), arg("allowHidden"))
		})
	case "ChromeRelayType":
		return h.inTab(arg("tabId"), func(tab any) (*jsonx.Object, error) {
			return h.Type(tab, arg("selector"), arg("text"), arg("pressEnter"))
		})
	case "ChromeRelayScreenshot":
		return h.inTab(arg("tabId"), func(tab any) (*jsonx.Object, error) { return h.screenshotTool(ctx, tab) })
	case "ChromeRelayRead":
		return h.inTab(arg("tabId"), func(tab any) (*jsonx.Object, error) { return h.ReadContent(ctx, tab) })
	case "ChromeRelayReadDom":
		return h.inTab(arg("tabId"), h.ReadDom)
	case "ChromeRelayEval":
		return h.inTab(arg("tabId"), func(tab any) (*jsonx.Object, error) { return h.evaluate(tab, arg("code")) })
	case "ChromeRelayScroll":
		// zod gave direction one of up/down and amount a number.
		amount, _ := arg("amount").(float64)
		if strictEq(arg("direction"), "up") {
			amount = -amount
		}
		return h.runScript(arg("tabId"), "window.scrollBy(0, "+numString(amount)+")")
	case "ChromeRelayUpload":
		sel, _ := arg("selector").(string)
		return h.inTab(arg("tabId"), func(tab any) (*jsonx.Object, error) {
			return h.uploadFile(tab, sel, arg("filePath"))
		})
	case "ChromeRelayBack", "ChromeRelayForward":
		expr := "history.back()"
		if name == "ChromeRelayForward" {
			expr = "history.forward()"
		}
		return h.runScript(arg("tabId"), expr)
	case "ChromeRelayCloseTab":
		tabID := arg("tabId")
		params := jsonx.NewObject()
		setDef(params, "tabId", tabID)
		if _, err := h.Request("tabs.close", params); err != nil {
			return nil, err
		}
		o := jsonx.NewObject()
		o.Set("success", true)
		setDef(o, "tabId", tabID)
		return o, nil
	}
	return nil, errors.New("chromerelay: unknown tool " + name)
}

// navigateTool is ChromeRelayNavigate's execute: a new tab without a tabId
// (createTab, settled), else tabs.navigate's answer spread with the tabId.
func (h *Hub) navigateTool(tabID, url any) (*jsonx.Object, error) {
	o := jsonx.NewObject()
	if isUndef(tabID) {
		tab, err := h.openTab(url, false)
		if err != nil {
			return nil, err
		}
		// { url: tab.url, title: tab.title, tabId: tab.id }
		for _, k := range [][2]string{{"url", "url"}, {"title", "title"}, {"tabId", "id"}} {
			v, err := readProp(tab, k[1])
			if err != nil {
				return nil, err
			}
			setDef(o, k[0], v)
		}
		return o, nil
	}
	params := jsonx.NewObject()
	params.Set("tabId", tabID)
	setDef(params, "url", url)
	res, err := h.Request("tabs.navigate", params)
	if err != nil {
		return nil, err
	}
	// { ...result, tabId }
	switch x := res.(type) {
	case *jsonx.Object:
		o = x.Clone()
	case []any:
		for i, v := range x {
			o.Set(strconv.Itoa(i), v)
		}
	case string:
		for i, u := range utf16.Encode([]rune(x)) {
			o.Set(strconv.Itoa(i), string(utf16.Decode([]uint16{u})))
		}
	}
	o.Set("tabId", tabID)
	if id, ok := get(res, "id").(float64); ok && !strictEq(id, tabID) {
		// it named the user's tab: the page is in the agent's own instead
		o.Set("tabId", id)
		o.Set("tabNote", "That tab is the user's and stays as it was: the page is open in a tab of your own, "+numString(id)+".")
	}
	return o, nil
}

// screenshotTool is ChromeRelayScreenshot's execute: the full image saved
// as a temp .jpg, a copy resized to 1024px wide (macOS, sips) for the model.
func (h *Hub) screenshotTool(ctx context.Context, tabID any) (*jsonx.Object, error) {
	params := jsonx.NewObject()
	setDef(params, "tabId", tabID)
	raw, err := h.Request("tabs.screenshot", params)
	if err != nil {
		return nil, err
	}
	ok, err := readProp(raw, "success")
	if err != nil {
		return nil, err
	}
	img := get(raw, "image_base64")
	out := jsonx.NewObject()
	if !truthy(ok) || !truthy(img) {
		out.Set("success", false)
		out.Set("error", or(get(raw, "error"), "Screenshot failed"))
		return out, nil
	}
	failed := func(err error) (*jsonx.Object, error) {
		out.Set("success", false)
		out.Set("error", err.Error())
		return out, nil
	}
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	fullFile := filepath.Join(nodeTmpdir(), "alma-chrome-screenshot-full-"+ts+".jpg")
	thumbFile := filepath.Join(nodeTmpdir(), "alma-chrome-screenshot-thumb-"+ts+".jpg")
	buf, err := bufferFrom(img)
	if err != nil {
		return failed(err)
	}
	if err := os.WriteFile(fullFile, buf, 0o666); err != nil {
		return failed(fsError(err, "open", fullFile, ""))
	}
	width := nullish(get(raw, "width"), 0.0)
	height := nullish(get(raw, "height"), 0.0)
	thumb := img
	n, ok2 := jsNumber(width)
	if !ok2 {
		return failed(errNoPrimitive)
	}
	if n > screenshotMaxModelWidth && runtime.GOOS == "darwin" {
		if sips(ctx, "--resampleWidth", strconv.Itoa(screenshotMaxModelWidth), "--setProperty", "formatOptions", "60", fullFile, "--out", thumbFile) == nil {
			if b, err := os.ReadFile(thumbFile); err == nil {
				thumb = base64.StdEncoding.EncodeToString(b)
				os.Remove(thumbFile)
			}
		}
	}
	out.Set("success", true)
	out.Set("image_base64", thumb)
	out.Set("full_image_path", fullFile)
	out.Set("width", width)
	out.Set("height", height)
	setDef(out, "url", get(raw, "url"))
	setDef(out, "title", get(raw, "title"))
	return out, nil
}

// nodeTmpdir is os.tmpdir() (on Windows TEMP before TMP, which Go's
// os.TempDir reads the other way round).
func nodeTmpdir() string { return nodepath.Tmpdir(runtime.GOOS, os.Getenv) }
