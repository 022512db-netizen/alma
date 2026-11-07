package app

// `alma iab cdp`: IabManager.cdp, the raw DevTools protocol passthrough.
// WebView2 speaks the protocol (CallDevToolsProtocolMethod) and gets every
// method as in Electron. WebKit has no protocol, so the methods agents use
// are answered here with CDP's own result shapes; any other method fails
// as Chrome fails an unknown one.

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
)

// brIabCDPMapped lists what the WebKit mapping answers.
var brIabCDPMapped = []string{
	"Runtime.evaluate", "Page.navigate", "Page.reload", "Page.captureScreenshot",
	"Page.getLayoutMetrics", "Page.printToPDF", "Page.handleJavaScriptDialog",
	"Emulation.setDeviceMetricsOverride", "Emulation.clearDeviceMetricsOverride",
	"Emulation.setUserAgentOverride", "Network.getCookies", "*.enable", "*.disable",
}

func (a *App) brIabCDP(b brIabTarget, method string, params map[string]any) (int, any) {
	if params == nil {
		params = map[string]any{}
	}
	if brIabHasCDP(b.page) {
		res, err := brIabSend(b.page, method, params)
		if err != nil {
			return brIabErr(500, err)
		}
		return 200, map[string]any{"result": res}
	}
	res, err := a.brIabCDPWebKit(b, method, params)
	if err != nil {
		return brIabErr(500, err)
	}
	return 200, map[string]any{"result": res}
}

func brIabCDPType(v any) string {
	switch v.(type) {
	case nil:
		return "undefined"
	case string:
		return "string"
	case float64, int, int64:
		return "number"
	case bool:
		return "boolean"
	}
	return "object"
}

func (a *App) brIabCDPWebKit(b brIabTarget, method string, params map[string]any) (any, error) {
	p := b.page
	if res, ok, err := a.z3CDPWebKit(b, method, params); ok { // z3_iab_cdp.go: Input.* and the rest origin and skills send
		return res, err
	}
	if strings.HasSuffix(method, ".enable") || strings.HasSuffix(method, ".disable") {
		return map[string]any{}, nil
	}
	switch method {
	case "Runtime.evaluate":
		expr, _ := params["expression"].(string)
		v, err := p.Eval(expr)
		if err != nil {
			msg := err.Error()
			var ee *mygo.EvalError
			if errors.As(err, &ee) {
				msg = ee.Message
			}
			return map[string]any{
				"result":           map[string]any{"type": "object", "subtype": "error", "description": msg},
				"exceptionDetails": map[string]any{"exceptionId": 1, "text": "Uncaught", "lineNumber": 0, "columnNumber": 0, "exception": map[string]any{"type": "object", "subtype": "error", "description": msg}},
			}, nil
		}
		r := map[string]any{"type": brIabCDPType(v)}
		if v != nil {
			r["value"] = v
		}
		return map[string]any{"result": r}, nil
	case "Page.navigate":
		u, _ := params["url"].(string)
		if err := p.LoadURL(u); err != nil {
			return map[string]any{"frameId": "main", "errorText": err.Error()}, nil
		}
		return map[string]any{"frameId": "main"}, nil
	case "Page.reload":
		p.Reload()
		return map[string]any{}, nil
	case "Page.captureScreenshot":
		var out map[string]any
		var err error
		if params["captureBeyondViewport"] == true {
			out, err = brIabFullPage(b)
		} else {
			out, err = brIabScreenshot(b)
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"data": out["image_base64"]}, nil
	case "Page.getLayoutMetrics":
		v, err := brIabEval(p, `[innerWidth, innerHeight, scrollX, scrollY, document.documentElement.scrollWidth, Math.max(document.documentElement.scrollHeight, document.body ? document.body.scrollHeight : 0), visualViewport ? visualViewport.scale : 1, devicePixelRatio]`)
		if err != nil {
			return nil, err
		}
		n := brIabNums(v)
		if len(n) != 8 {
			return nil, errors.New("could not measure the page")
		}
		layout := map[string]any{"pageX": n[2], "pageY": n[3], "clientWidth": n[0], "clientHeight": n[1]}
		visual := map[string]any{"offsetX": 0, "offsetY": 0, "pageX": n[2], "pageY": n[3], "clientWidth": n[0], "clientHeight": n[1], "scale": n[6], "zoom": 1}
		content := map[string]any{"x": 0, "y": 0, "width": max(n[4], n[0]), "height": max(n[5], n[1])}
		dev := func(m map[string]any) map[string]any {
			o := map[string]any{}
			for k, v := range m {
				if f, ok := v.(float64); ok && k != "scale" && k != "zoom" {
					v = f * n[7]
				}
				o[k] = v
			}
			return o
		}
		return map[string]any{
			"cssLayoutViewport": layout, "cssVisualViewport": visual, "cssContentSize": content,
			"layoutViewport": dev(layout), "visualViewport": dev(visual), "contentSize": dev(content),
		}, nil
	case "Page.printToPDF":
		pdf, err := p.PDF()
		if err != nil {
			return nil, err
		}
		return map[string]any{"data": base64.StdEncoding.EncodeToString(pdf)}, nil
	case "Page.handleJavaScriptDialog":
		dp, ok := p.(brIabDialogPage)
		if !ok {
			return nil, errors.New("No dialog is showing")
		}
		action := "dismiss"
		if params["accept"] == true {
			action = "accept"
		}
		_, res := brIabDialogNative(b.tab.id, dp, action, "", params["promptText"])
		if m, _ := res.(map[string]any); m != nil && m["success"] != true {
			return nil, fmt.Errorf("%v", m["error"])
		}
		return map[string]any{}, nil
	case "Emulation.setDeviceMetricsOverride", "Emulation.clearDeviceMetricsOverride":
		body := map[string]any{}
		if method == "Emulation.setDeviceMetricsOverride" {
			body = params
		}
		_, res := a.brIabViewport(b, body)
		if m, _ := res.(map[string]any); m != nil && m["success"] != true {
			return nil, fmt.Errorf("%v", m["error"])
		}
		return map[string]any{}, nil
	case "Emulation.setUserAgentOverride":
		zp, ok := p.(brIabZoomPage)
		if !ok {
			return nil, errors.New("this page cannot change its user agent")
		}
		ua, _ := params["userAgent"].(string)
		zp.SetUserAgent(ua)
		return map[string]any{}, nil
	case "Network.getCookies", "Network.getAllCookies", "Storage.getCookies":
		cookies := []map[string]any{}
		if b.sess != nil {
			f := mygo.CookieFilter{}
			if method == "Network.getCookies" {
				u := p.URL()
				if arr, ok := params["urls"].([]any); ok && len(arr) > 0 {
					u, _ = arr[0].(string)
				}
				f.URL = u
			}
			cs, err := b.sess.Cookies.List(f)
			if err != nil {
				return nil, err
			}
			for _, c := range cs {
				cookies = append(cookies, brIabCDPCookie(c))
			}
		}
		return map[string]any{"cookies": cookies}, nil
	}
	return nil, fmt.Errorf("'%s' wasn't found (this engine has no raw CDP; supported methods: %s)", method, strings.Join(brIabCDPMapped, ", "))
}

// brIabCDPCookie is Network.Cookie.
func brIabCDPCookie(c mygo.Cookie) map[string]any {
	p := c.Path
	if p == "" {
		p = "/"
	}
	exp := -1.0
	if !c.Expires.IsZero() {
		exp = float64(c.Expires.Unix())
	}
	m := map[string]any{
		"name": c.Name, "value": c.Value, "domain": c.Domain, "path": p,
		"expires": exp, "size": len(c.Name) + len(c.Value), "httpOnly": c.HTTPOnly,
		"secure": c.Secure, "session": c.Expires.IsZero(),
	}
	switch c.SameSite {
	case mygo.CookieSameSiteLax:
		m["sameSite"] = "Lax"
	case mygo.CookieSameSiteStrict:
		m["sameSite"] = "Strict"
	case mygo.CookieSameSiteNone:
		m["sameSite"] = "None"
	}
	return m
}
