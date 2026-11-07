package app

// The rest of the CDP a skill sends through `alma iab cdp` on WebKit,
// which has no protocol: the DOM domain's nodes, Runtime's remote
// objects, Page's document start scripts, Network's cookies, the
// overlay's highlight, CSS styles and the accessibility tree. A registry
// in the page (z3CDPLib) hands out node ids and object ids the way
// Chrome's agents do; a node's id is its backend id too.

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// z3CDPMore lists what z3CDPMoreCall answers, for brIabCDP's error.
var z3CDPMore = []string{
	"Input.dispatchMouseEvent", "Input.dispatchKeyEvent", "Input.insertText", "Input.dispatchTouchEvent",
	"Emulation.setTouchEmulationEnabled", "Emulation.setEmitTouchEventsForMouse", "Emulation.setEmulatedMedia",
	"Runtime.callFunctionOn", "Runtime.getProperties", "Runtime.releaseObject", "Runtime.releaseObjectGroup", "Runtime.addBinding",
	"DOM.getDocument", "DOM.querySelector", "DOM.querySelectorAll", "DOM.describeNode", "DOM.resolveNode", "DOM.requestNode",
	"DOM.pushNodesByBackendIdsToFrontend", "DOM.getOuterHTML", "DOM.setOuterHTML", "DOM.getAttributes", "DOM.setAttributeValue",
	"DOM.removeAttribute", "DOM.setNodeValue", "DOM.removeNode", "DOM.focus", "DOM.scrollIntoViewIfNeeded", "DOM.getBoxModel",
	"DOM.getContentQuads", "DOM.getNodeForLocation", "DOM.setFileInputFiles",
	"CSS.getComputedStyleForNode", "CSS.getMatchedStylesForNode", "Overlay.highlightNode", "Overlay.highlightRect", "Overlay.hideHighlight",
	"Accessibility.getFullAXTree", "Page.addScriptToEvaluateOnNewDocument", "Page.removeScriptToEvaluateOnNewDocument",
	"Page.captureSnapshot", "Page.getFrameTree", "Page.stopLoading", "Page.bringToFront", "Page.startScreencast", "Page.stopScreencast",
	"Page.screencastFrameAck", "Network.setCookie", "Network.setCookies", "Network.deleteCookies", "Network.clearBrowserCookies",
	"Network.setUserAgentOverride", "Storage.setCookies", "Storage.clearCookies", "Browser.getVersion",
}

func init() { brIabCDPMapped = append(brIabCDPMapped, z3CDPMore...) }

// z3StopPage is a page that can stop loading.
type z3StopPage interface{ Stop() }

func (p brIabView) Stop() { p.v.Page().Stop() }

// z3CDPRun evaluates body after the registry R and the call's params a,
// as an async function body that returns the result.
func z3CDPRun(p brIabPage, params map[string]any, body string) (map[string]any, error) {
	if params == nil {
		params = map[string]any{}
	}
	v, err := brIabEval(p, "const R=("+z3CDPLib+")();const a="+brIabJS(params)+";\n"+body)
	if err != nil {
		return nil, err
	}
	m, _ := v.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

// z3CDPMoreCall answers the methods above; ok false for others.
func (a *App) z3CDPMoreCall(b brIabTarget, method string, params map[string]any) (any, bool, error) {
	p := b.page
	if _, real := p.(z3ScriptPage); !real {
		return nil, false, nil // a test's fake page: brIabCDPWebKit's mapping
	}
	run := func(body string) (any, bool, error) {
		res, err := z3CDPRun(p, params, body)
		return res, true, err
	}
	switch method {
	case "Input.dispatchTouchEvent":
		return z3CDPTouch(p, params)
	case "Runtime.evaluate":
		expr, _ := params["expression"].(string)
		tail := "if(a.awaitPromise&&v&&typeof v.then==='function')v=await v;return{result:R.remote(v,a.returnByValue,a.objectGroup)}}catch(e){return R.thrown(e)}"
		res, err := z3CDPRun(p, params, "let v;try{v=(\n"+expr+"\n);"+tail)
		if err != nil {
			// Not an expression: statements, as Eval runs them.
			res, err = z3CDPRun(p, params, "let v;try{v=await (async()=>{\n"+expr+"\n})();"+tail)
		}
		if err != nil {
			e := map[string]any{"type": "object", "subtype": "error", "className": "SyntaxError", "description": err.Error()}
			return map[string]any{"result": e, "exceptionDetails": map[string]any{"exceptionId": 1, "text": "Uncaught", "lineNumber": 0, "columnNumber": 0, "exception": e}}, true, nil
		}
		return res, true, nil
	case "Runtime.callFunctionOn":
		fn, _ := params["functionDeclaration"].(string)
		if strings.TrimSpace(fn) == "" {
			return nil, true, errors.New("Given expression does not evaluate to a function")
		}
		_, hasObj := params["objectId"]
		_, hasCtx := params["executionContextId"]
		if !hasObj && !hasCtx {
			return nil, true, errors.New("Either ObjectId or executionContextId must be specified")
		}
		res, err := z3CDPRun(p, params, "const self=a.objectId!=null?R.get(a.objectId):undefined;const args=(a.arguments||[]).map(R.arg);let f;try{f=(\n"+fn+"\n)}catch(e){return R.thrown(e)}\n"+
			"if(typeof f!=='function')throw new Error('Given expression does not evaluate to a function');let v;try{v=f.apply(self,args);if(a.awaitPromise&&v&&typeof v.then==='function')v=await v;return{result:R.remote(v,a.returnByValue,a.objectGroup)}}catch(e){return R.thrown(e)}")
		if err != nil {
			e := map[string]any{"type": "object", "subtype": "error", "className": "SyntaxError", "description": err.Error()}
			if strings.Contains(err.Error(), "Could not find object") || strings.Contains(err.Error(), "does not evaluate") {
				return nil, true, err
			}
			return map[string]any{"result": e, "exceptionDetails": map[string]any{"exceptionId": 1, "text": "Uncaught", "lineNumber": 0, "columnNumber": 0, "exception": e}}, true, nil
		}
		return res, true, nil
	case "Runtime.getProperties":
		return run("return R.props(a)")
	case "Runtime.releaseObject":
		return run("R.release(a.objectId);return{}")
	case "Runtime.releaseObjectGroup":
		return run("R.releaseGroup(a.objectGroup);return{}")
	case "Runtime.addBinding":
		// The binding's calls are events, which `alma iab cdp` does not
		// pass on; the function is there so the page's calls do not throw.
		return run("const n=String(a.name||'');if(n&&!(n in window))window[n]=function(){};return{}")
	case "Runtime.removeBinding", "Runtime.runIfWaitingForDebugger":
		return map[string]any{}, true, nil
	case "DOM.getDocument":
		return run("return{root:R.desc(document,a.depth==null?1:a.depth,a.pierce)}")
	case "DOM.querySelector":
		return run("const n=R.node(a.nodeId).querySelector(a.selector);return{nodeId:n?R.id(n):0}")
	case "DOM.querySelectorAll":
		return run("return{nodeIds:[...R.node(a.nodeId).querySelectorAll(a.selector)].map(R.id)}")
	case "DOM.describeNode":
		return run("return{node:R.desc(R.target(a),a.depth==null?0:a.depth,a.pierce)}")
	case "DOM.resolveNode":
		return run("return{object:R.remote(R.target(a),false,a.objectGroup)}")
	case "DOM.requestNode":
		return run("return{nodeId:R.id(R.target(a))}")
	case "DOM.pushNodesByBackendIdsToFrontend":
		return run("return{nodeIds:(a.backendNodeIds||[]).map(i=>{try{return R.id(R.node(i))}catch(e){return 0}})}")
	case "DOM.getOuterHTML":
		return run("return{outerHTML:R.html(R.target(a))}")
	case "DOM.setOuterHTML":
		return run("const n=R.node(a.nodeId);if(n.nodeType===1)n.outerHTML=a.outerHTML;else if(n.nodeType===9){n.open();n.write(a.outerHTML);n.close()}else n.nodeValue=a.outerHTML;return{}")
	case "DOM.getAttributes":
		return run("const n=R.node(a.nodeId),o=[];for(const t of n.attributes||[])o.push(t.name,t.value);return{attributes:o}")
	case "DOM.setAttributeValue":
		return run("R.node(a.nodeId).setAttribute(a.name,a.value);return{}")
	case "DOM.removeAttribute":
		return run("R.node(a.nodeId).removeAttribute(a.name);return{}")
	case "DOM.setNodeValue":
		return run("R.node(a.nodeId).nodeValue=a.value;return{}")
	case "DOM.removeNode":
		return run("R.node(a.nodeId).remove();return{}")
	case "DOM.focus":
		return run("const n=R.target(a);if(typeof n.focus!=='function')throw new Error('Element is not focusable');n.focus();return{}")
	case "DOM.scrollIntoViewIfNeeded":
		return run("const n=R.target(a),e=n.nodeType===1?n:n.parentElement;if(!e)throw new Error('Node is detached from document');if(e.scrollIntoViewIfNeeded)e.scrollIntoViewIfNeeded(true);else e.scrollIntoView({block:'center',inline:'center'});return{}")
	case "DOM.getBoxModel":
		return run("return{model:R.box(R.target(a))}")
	case "DOM.getContentQuads":
		return run("return{quads:R.quads(R.target(a))}")
	case "DOM.getNodeForLocation":
		return run("let d=document,x=a.x,y=a.y,n=d.elementFromPoint(x,y);for(;;){if(!n)throw new Error('No node found at given location');if((n.tagName==='IFRAME'||n.tagName==='FRAME')){let cd;try{cd=n.contentDocument}catch(e){}if(cd){const r=n.getBoundingClientRect();x-=r.left+n.clientLeft;y-=r.top+n.clientTop;const m=cd.elementFromPoint(x,y);if(m){n=m;continue}}}break}const i=R.id(n);return{backendNodeId:i,nodeId:i,frameId:'main'}")
	case "DOM.setFileInputFiles":
		return a.z3CDPFiles(b, params)
	case "CSS.getComputedStyleForNode":
		return run("const n=R.node(a.nodeId),s=getComputedStyle(n),o=[];for(let i=0;i<s.length;i++)o.push({name:s[i],value:s.getPropertyValue(s[i])});return{computedStyle:o}")
	case "CSS.getMatchedStylesForNode":
		return run("return R.matched(R.node(a.nodeId))")
	case "Overlay.highlightNode":
		return run("const n=R.target(a);R.highlight(R.rect(n),a.highlightConfig&&a.highlightConfig.contentColor);return{}")
	case "Overlay.highlightRect":
		return run("R.highlight({x:a.x,y:a.y,width:a.width,height:a.height},a.color);return{}")
	case "Overlay.hideHighlight":
		return run("R.highlight(null);return{}")
	case "Accessibility.getFullAXTree":
		return run("return{nodes:R.ax(a.depth)}")
	case "Page.addScriptToEvaluateOnNewDocument":
		src, _ := params["source"].(string)
		if b.tab == nil {
			return nil, true, errors.New("no tab")
		}
		if _, ok := p.(z3ScriptPage); !ok {
			return nil, true, errors.New("this page cannot take document start scripts")
		}
		z3EmuMu.Lock()
		z3ScriptN++
		id := strconv.Itoa(z3ScriptN)
		// An empty source is a script too; a space keeps its place.
		z3SetScript(b, id, src+"\n")
		z3EmuMu.Unlock()
		if params["runImmediately"] == true {
			_, _ = p.Eval("(()=>{\n" + src + "\n})()")
		}
		return map[string]any{"identifier": id}, true, nil
	case "Page.removeScriptToEvaluateOnNewDocument":
		id, _ := params["identifier"].(string)
		if b.tab == nil {
			return nil, true, errors.New("no tab")
		}
		z3EmuMu.Lock()
		defer z3EmuMu.Unlock()
		if _, ok := z3Scripts[b.tab.id][id]; !ok || id == "" {
			return nil, true, errors.New("Script not found")
		}
		z3SetScript(b, id, "")
		return map[string]any{}, true, nil
	case "Page.captureSnapshot":
		if f, _ := params["format"].(string); f != "" && f != "mhtml" {
			return nil, true, errors.New("Unsupported snapshot format")
		}
		data, err := brIabMHTML(b)
		if err != nil {
			return nil, true, err
		}
		return map[string]any{"data": string(data)}, true, nil
	case "Page.getFrameTree":
		return run("return{frameTree:{frame:{id:'main',loaderId:'main',url:location.href,domainAndRegistry:'',securityOrigin:location.origin,mimeType:document.contentType,adFrameStatus:{adFrameType:'none'},secureContextType:isSecureContext?'Secure':'InsecureScheme',crossOriginIsolatedContextType:crossOriginIsolated?'Isolated':'NotIsolated',gatedAPIFeatures:[]}}}")
	case "Page.stopLoading":
		if sp, ok := p.(z3StopPage); ok {
			sp.Stop()
		}
		return map[string]any{}, true, nil
	case "Page.bringToFront", "Page.startScreencast", "Page.stopScreencast", "Page.screencastFrameAck", "Page.setLifecycleEventsEnabled":
		// Screencast frames are events, which `alma iab cdp` does not pass on.
		return map[string]any{}, true, nil
	case "Network.setUserAgentOverride":
		zp, ok := p.(brIabZoomPage)
		if !ok {
			return nil, true, errors.New("this page cannot change its user agent")
		}
		ua, _ := params["userAgent"].(string)
		zp.SetUserAgent(ua)
		return map[string]any{}, true, nil
	case "Network.setCookie":
		if b.sess == nil {
			return nil, true, errors.New("no session")
		}
		c, err := z3CDPCookieOf(params, p.URL())
		if err != nil {
			return nil, true, err
		}
		if err := b.sess.Cookies.Set(c); err != nil {
			return map[string]any{"success": false}, true, nil
		}
		return map[string]any{"success": true}, true, nil
	case "Network.setCookies", "Storage.setCookies":
		if b.sess == nil {
			return nil, true, errors.New("no session")
		}
		arr, _ := params["cookies"].([]any)
		for _, v := range arr {
			m, _ := v.(map[string]any)
			c, err := z3CDPCookieOf(m, p.URL())
			if err != nil {
				return nil, true, err
			}
			if err := b.sess.Cookies.Set(c); err != nil {
				return nil, true, fmt.Errorf("Invalid cookie fields: %v", err)
			}
		}
		return map[string]any{}, true, nil
	case "Network.deleteCookies":
		if b.sess == nil {
			return nil, true, errors.New("no session")
		}
		name, _ := params["name"].(string)
		if name == "" {
			return nil, true, errors.New("Invalid parameters: name: string value expected")
		}
		f := mygo.CookieFilter{Name: name}
		f.URL, _ = params["url"].(string)
		dom, _ := params["domain"].(string)
		pth, _ := params["path"].(string)
		if f.URL == "" && dom == "" {
			return nil, true, errors.New("At least one of the url and domain needs to be specified")
		}
		cs, err := b.sess.Cookies.List(f)
		if err != nil {
			return nil, true, err
		}
		for _, c := range cs {
			if dom != "" && strings.TrimPrefix(c.Domain, ".") != strings.TrimPrefix(strings.ToLower(dom), ".") {
				continue
			}
			if pth != "" && c.Path != pth {
				continue
			}
			_ = b.sess.Cookies.Delete(c)
		}
		return map[string]any{}, true, nil
	case "Network.clearBrowserCookies", "Storage.clearCookies":
		if b.sess == nil {
			return nil, true, errors.New("no session")
		}
		return map[string]any{}, true, b.sess.Cookies.Clear()
	case "Browser.getVersion":
		ua, _ := brIabEval(p, "navigator.userAgent")
		s, _ := ua.(string)
		return map[string]any{"protocolVersion": "1.3", "product": "WebKit", "revision": "", "userAgent": s, "jsVersion": ""}, true, nil
	}
	return nil, false, nil
}

// z3CDPCookieOf is Network.CookieParam as a mygo cookie; pageURL is the
// URL when the cookie names neither one nor a domain.
func z3CDPCookieOf(m map[string]any, pageURL string) (mygo.Cookie, error) {
	c := mygo.Cookie{}
	c.Name, _ = m["name"].(string)
	c.Value, _ = m["value"].(string)
	if c.Name == "" {
		return c, errors.New("Invalid parameters: name: string value expected")
	}
	dom, _ := m["domain"].(string)
	c.Path, _ = m["path"].(string)
	c.Secure, _ = m["secure"].(bool)
	c.HTTPOnly, _ = m["httpOnly"].(bool)
	switch strings.ToLower(fmt.Sprint(m["sameSite"])) {
	case "strict":
		c.SameSite = mygo.CookieSameSiteStrict
	case "none":
		c.SameSite = mygo.CookieSameSiteNone
	case "lax":
		c.SameSite = mygo.CookieSameSiteLax
	}
	if e, ok := m["expires"].(float64); ok && e > 0 {
		c.Expires = time.Unix(int64(e), 0)
	}
	raw, _ := m["url"].(string)
	if raw == "" && dom == "" {
		raw = pageURL
	}
	if dom != "" {
		// Chrome's domain parameter makes a domain cookie.
		c.Domain = strings.ToLower(dom)
		if !strings.HasPrefix(c.Domain, ".") {
			c.Domain = "." + c.Domain
		}
	} else {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return c, errors.New("Invalid cookie fields")
		}
		c.Domain = strings.ToLower(u.Hostname())
		if c.Path == "" {
			// RFC 6265's default path: the URL's directory.
			if d := path.Dir(u.Path); u.Path != "" && strings.HasPrefix(u.Path, "/") && d != "." {
				c.Path = d
			} else {
				c.Path = "/"
			}
		}
	}
	if c.Path == "" {
		c.Path = "/"
	}
	return c, nil
}

// z3CDPFiles is DOM.setFileInputFiles: brIabUpload on the node, found by
// an attribute it gets for the moment.
func (a *App) z3CDPFiles(b brIabTarget, params map[string]any) (any, bool, error) {
	var files []string
	if arr, ok := params["files"].([]any); ok {
		for _, f := range arr {
			if s, ok := f.(string); ok {
				files = append(files, s)
			}
		}
	}
	tag := strconv.FormatInt(time.Now().UnixNano(), 36)
	if _, err := z3CDPRun(b.page, params, "const n=R.target(a);if(!(n instanceof HTMLInputElement)||n.type!=='file')throw new Error('Node is not a file input element');if(n.ownerDocument!==document)throw new Error('The file input is in another frame');n.setAttribute('data-z3-up',"+brIabJS(tag)+");return{}"); err != nil {
		return nil, true, err
	}
	sel := `[data-z3-up="` + tag + `"]`
	_, res := brIabUpload(b.page, sel, files)
	_, _ = brIabEval(b.page, "document.querySelectorAll("+brIabJS(sel)+").forEach(n=>n.removeAttribute('data-z3-up'))")
	if m, _ := res.(map[string]any); m != nil && m["success"] != true {
		return nil, true, fmt.Errorf("%v", m["error"])
	}
	return map[string]any{}, true, nil
}

// z3CDPTouch is Input.dispatchTouchEvent as the mouse's press, moves and
// release at the first touch point, which the touch emulation's script
// turns into touch events.
func z3CDPTouch(p brIabPage, params map[string]any) (any, bool, error) {
	if !z3CanInput(p) {
		return nil, false, nil
	}
	typ, _ := params["type"].(string)
	pts, _ := params["touchPoints"].([]any)
	var x, y float64
	if len(pts) > 0 {
		m, _ := pts[0].(map[string]any)
		x, y = z3Num(m, "x"), z3Num(m, "y")
	}
	mouse := map[string]any{"x": x, "y": y, "modifiers": params["modifiers"], "button": "left", "clickCount": float64(1)}
	switch typ {
	case "touchStart":
		if len(pts) == 0 {
			return nil, true, errors.New("TouchStart and TouchMove must have at least one touch point.")
		}
		z3TouchMu.Lock()
		z3TouchAt[p] = [2]float64{x, y}
		z3TouchMu.Unlock()
		if _, _, err := z3CDPInput(p, "Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": x, "y": y, "button": "none"}); err != nil {
			return nil, true, err
		}
		mouse["type"], mouse["buttons"] = "mousePressed", float64(1)
	case "touchMove":
		if len(pts) == 0 {
			return nil, true, errors.New("TouchStart and TouchMove must have at least one touch point.")
		}
		z3TouchMu.Lock()
		z3TouchAt[p] = [2]float64{x, y}
		z3TouchMu.Unlock()
		mouse["type"], mouse["buttons"] = "mouseMoved", float64(1)
	case "touchEnd", "touchCancel":
		z3TouchMu.Lock()
		at, ok := z3TouchAt[p]
		delete(z3TouchAt, p)
		z3TouchMu.Unlock()
		if !ok {
			return map[string]any{}, true, nil
		}
		mouse["type"], mouse["x"], mouse["y"] = "mouseReleased", at[0], at[1]
	default:
		return nil, true, fmt.Errorf("Unrecognized type: %s", typ)
	}
	_, _, err := z3CDPInput(p, "Input.dispatchMouseEvent", mouse)
	return map[string]any{}, true, err
}

// z3TouchAt is where each page's touch is down.
var (
	z3TouchMu sync.Mutex
	z3TouchAt = map[brIabPage][2]float64{}
)

// z3CDPLib makes the page's registry: node ids, remote objects and the
// DOM, CSS, overlay and accessibility helpers.
const z3CDPLib = `()=>{
const K=Symbol.for('alma.cdp');if(window[K])return window[K];const R=window[K]={};
const nodes=new Map(),ids=new WeakMap(),objs=new Map(),groups=new Map();let next=1,onext=1;
R.id=n=>{let i=ids.get(n);if(!i){i=next++;ids.set(n,i);nodes.set(i,new WeakRef(n))}return i};
R.node=i=>{const r=nodes.get(+i),n=r&&r.deref();if(!n)throw new Error('Could not find node with given id');return n};
R.keep=(v,g)=>{const id='z3.'+(onext++);objs.set(id,v);if(g){let s=groups.get(g);if(!s)groups.set(g,s=[]);s.push(id)}return id};
R.get=id=>{if(!objs.has(id))throw new Error('Could not find object with given id');return objs.get(id)};
R.release=id=>{objs.delete(id)};
R.releaseGroup=g=>{for(const id of groups.get(g)||[])objs.delete(id);groups.delete(g)};
R.target=a=>{if(a.objectId!=null){const v=R.get(a.objectId);if(!(v instanceof Node))throw new Error('Object id doesn\'t reference a Node');return v}const i=a.nodeId||a.backendNodeId;if(!i)throw new Error('Either nodeId, backendNodeId or objectId must be specified');return R.node(i)};
const sub=v=>{if(Array.isArray(v))return'array';if(v instanceof Node)return'node';if(v instanceof RegExp)return'regexp';if(v instanceof Date)return'date';if(v instanceof Map)return'map';if(v instanceof Set)return'set';if(v instanceof WeakMap)return'weakmap';if(v instanceof WeakSet)return'weakset';if(v instanceof Error)return'error';if(v instanceof Promise)return'promise';if(ArrayBuffer.isView(v)&&!(v instanceof DataView))return'typedarray';if(v instanceof ArrayBuffer)return'arraybuffer';if(v instanceof DataView)return'dataview'};
const cls=v=>{try{return(v.constructor&&v.constructor.name)||'Object'}catch(e){return'Object'}};
const desc=(v,s,t)=>{try{if(t==='function')return String(v);if(s==='node'){if(v.nodeType!==1)return v.nodeName;let d=v.nodeName.toLowerCase();if(v.id)d+='#'+v.id;if(typeof v.className==='string'&&v.className.trim())d+='.'+v.className.trim().split(/\s+/).join('.');return d}if(s==='array'||s==='typedarray')return cls(v)+'('+v.length+')';if(s==='error'){const h=String(v),st=String(v.stack||'');if(!st||st.startsWith(h))return st||h;return h+'\n'+st.split('\n').filter(l=>l&&l!=='@').map(l=>'    at '+l).join('\n')}if(s==='date'||s==='regexp')return String(v);if(s==='map'||s==='set')return cls(v)+'('+v.size+')';return cls(v)}catch(e){return'Object'}};
R.remote=(v,byValue,g)=>{const t=typeof v;
 if(v===undefined)return{type:'undefined'};
 if(v===null)return{type:'object',subtype:'null',value:null};
 if(t==='number'){if(Number.isNaN(v)||!isFinite(v)||Object.is(v,-0)){const u=Object.is(v,-0)?'-0':String(v);return{type:'number',unserializableValue:u,description:u}}return{type:'number',value:v,description:String(v)}}
 if(t==='bigint')return{type:'bigint',unserializableValue:v+'n',description:v+'n'};
 if(t==='string'||t==='boolean')return{type:t,value:v};
 if(t==='symbol')return{type:'symbol',description:String(v),objectId:R.keep(v,g)};
 const s=sub(v),o={type:t};if(s)o.subtype=s;o.className=t==='function'?'Function':cls(v);o.description=desc(v,s,t);
 if(byValue){if(t==='function'||s==='node')o.value={};else try{o.value=JSON.parse(JSON.stringify(v))}catch(e){throw new Error('Object couldn\'t be returned by value')}}else o.objectId=R.keep(v,g);
 return o};
R.thrown=e=>{const x=R.remote(e,false);return{result:x,exceptionDetails:{exceptionId:1,text:'Uncaught',lineNumber:0,columnNumber:0,exception:x}}};
R.arg=x=>{if(!x)return undefined;if('objectId' in x)return R.get(x.objectId);if('unserializableValue' in x){const u=x.unserializableValue;if(u==='-0')return -0;if(u==='NaN')return NaN;if(u==='Infinity')return Infinity;if(u==='-Infinity')return -Infinity;if(/n$/.test(u))return BigInt(u.slice(0,-1));throw new Error('Invalid unserializable value')}return x.value};
R.props=a=>{const o=R.get(a.objectId),out=[],seen=new Set();let p=o,own=true;
 while(p!=null){for(const k of Reflect.ownKeys(Object(p))){if(seen.has(k))continue;seen.add(k);const d=Object.getOwnPropertyDescriptor(p,k);if(!d)continue;if(a.accessorPropertiesOnly&&'value' in d)continue;const e={name:typeof k==='symbol'?String(k):k,configurable:d.configurable,enumerable:d.enumerable,isOwn:own};if('value' in d){e.value=R.remote(d.value,false,a.objectGroup);e.writable=d.writable}else{if(d.get)e.get=R.remote(d.get,false,a.objectGroup);if(d.set)e.set=R.remote(d.set,false,a.objectGroup)}if(typeof k==='symbol')e.symbol=R.remote(k,false,a.objectGroup);out.push(e)}if(a.ownProperties)break;p=Object.getPrototypeOf(p);own=false}
 const r={result:out};const pr=Object.getPrototypeOf(Object(o));if(a.ownProperties&&pr)r.internalProperties=[{name:'[[Prototype]]',value:R.remote(pr,false,a.objectGroup)}];return r};
const blank=n=>n.nodeType===3&&!/\S/.test(n.nodeValue);
const kids=n=>[...n.childNodes].filter(k=>!blank(k));
R.desc=(n,depth,pierce)=>{const i=R.id(n),t=n.nodeType;
 const d={nodeId:i,backendNodeId:i,nodeType:t,nodeName:n.nodeName,localName:n.localName||'',nodeValue:(t===3||t===4||t===7||t===8)?n.nodeValue:''};
 if(n.parentNode)d.parentId=R.id(n.parentNode);
 const ks=kids(n);d.childNodeCount=ks.length;
 if(t===1){d.attributes=[];for(const x of n.attributes)d.attributes.push(x.name,x.value)}
 if(t===9){d.documentURL=n.URL;d.baseURL=n.baseURI;d.xmlVersion='';d.compatibilityMode=n.compatMode==='BackCompat'?'QuirksMode':'NoQuirksMode'}
 if(t===10){d.publicId=n.publicId;d.systemId=n.systemId}
 if(t===11&&n.host){d.shadowRootType=n.mode==='closed'?'closed':'open'}
 const deeper=depth===-1?-1:depth-1;
 if(depth!==0){
  if(ks.length)d.children=ks.map(k=>R.desc(k,deeper,pierce));
  if(t===1&&n.shadowRoot)d.shadowRoots=[R.desc(n.shadowRoot,deeper,pierce)];
  if(t===1&&(n.tagName==='IFRAME'||n.tagName==='FRAME')){let cd=null;try{cd=n.contentDocument}catch(e){}if(cd&&pierce)d.contentDocument=R.desc(cd,deeper,pierce)}
 }
 if(t===1&&(n.tagName==='IFRAME'||n.tagName==='FRAME')){d.frameId='frame-'+i}
 return d};
R.html=n=>{if(n.nodeType===9){const dt=n.doctype?new XMLSerializer().serializeToString(n.doctype):'';return dt+(n.documentElement?n.documentElement.outerHTML:'')}if(n.nodeType===1)return n.outerHTML;if(n.nodeType===3)return n.nodeValue;return new XMLSerializer().serializeToString(n)};
const frameOff=w=>{let x=0,y=0;try{while(w&&w!==window&&w.frameElement){const f=w.frameElement,r=f.getBoundingClientRect();x+=r.left+f.clientLeft;y+=r.top+f.clientTop;w=w.parent}}catch(e){}return[x,y]};
R.rect=n=>{let r;if(n.nodeType===1)r=n.getBoundingClientRect();else{const g=n.ownerDocument.createRange();g.selectNodeContents(n);r=g.getBoundingClientRect()}const[ox,oy]=frameOff(n.ownerDocument.defaultView);return{x:r.left+ox,y:r.top+oy,width:r.width,height:r.height}};
const quad=(x,y,w,h)=>[x,y,x+w,y,x+w,y+h,x,y+h];
R.box=n=>{if(n.nodeType!==1&&n.nodeType!==3)throw new Error('Could not compute box model.');const r=R.rect(n);if(!r.width&&!r.height&&n.nodeType===1&&!n.getClientRects().length)throw new Error('Could not compute box model.');
 if(n.nodeType!==1){const q=quad(r.x,r.y,r.width,r.height);return{content:q,padding:q,border:q,margin:q,width:r.width,height:r.height}}
 const s=getComputedStyle(n),p=k=>parseFloat(s[k])||0;
 const b=[p('borderTopWidth'),p('borderRightWidth'),p('borderBottomWidth'),p('borderLeftWidth')],pd=[p('paddingTop'),p('paddingRight'),p('paddingBottom'),p('paddingLeft')],m=[p('marginTop'),p('marginRight'),p('marginBottom'),p('marginLeft')];
 const border=quad(r.x,r.y,r.width,r.height),padding=quad(r.x+b[3],r.y+b[0],r.width-b[1]-b[3],r.height-b[0]-b[2]),content=quad(r.x+b[3]+pd[3],r.y+b[0]+pd[0],r.width-b[1]-b[3]-pd[1]-pd[3],r.height-b[0]-b[2]-pd[0]-pd[2]),margin=quad(r.x-m[3],r.y-m[0],r.width+m[1]+m[3],r.height+m[0]+m[2]);
 return{content,padding,border,margin,width:Math.round(r.width),height:Math.round(r.height)}};
R.quads=n=>{let rs;if(n.nodeType===1)rs=[...n.getClientRects()];else{const g=n.ownerDocument.createRange();g.selectNodeContents(n);rs=[...g.getClientRects()]}const[ox,oy]=frameOff(n.ownerDocument.defaultView);return rs.filter(r=>r.width||r.height).map(r=>quad(r.left+ox,r.top+oy,r.width,r.height))};
R.highlight=(r,c)=>{const H=Symbol.for('alma.cdp.highlight');let el=window[H];if(!r){if(el){el.remove();window[H]=null}return}
 if(!el||!el.isConnected){el=document.createElement('div');el.setAttribute('aria-hidden','true');(document.body||document.documentElement).appendChild(el);window[H]=el}
 const col=c&&typeof c==='object'?'rgba('+(c.r|0)+','+(c.g|0)+','+(c.b|0)+','+(c.a==null?1:c.a)+')':'rgba(111,168,220,0.66)';
 el.style.cssText='position:fixed;pointer-events:none;z-index:2147483647;margin:0;padding:0;border:0;left:'+r.x+'px;top:'+r.y+'px;width:'+r.width+'px;height:'+r.height+'px;background:'+col};
const props=st=>{const o=[];for(let i=0;i<st.length;i++){const k=st[i];o.push({name:k,value:st.getPropertyValue(k),important:st.getPropertyPriority(k)==='important',implicit:false,text:k+': '+st.getPropertyValue(k)+';',disabled:false})}return{cssProperties:o,shorthandEntries:[]}};
R.matched=n=>{const out=[];
 const walk=(rules,origin)=>{for(const r of rules){if(r.media&&r.cssRules&&!(r instanceof CSSImportRule)){if(matchMedia(r.media.mediaText).matches)walk(r.cssRules,origin);continue}if(r.styleSheet){try{walk(r.styleSheet.cssRules,origin)}catch(e){}continue}if(typeof CSSSupportsRule!=='undefined'&&r instanceof CSSSupportsRule){if(CSS.supports(r.conditionText))walk(r.cssRules,origin);continue}
  if(r.selectorText){const sels=r.selectorText.split(/,(?![^(]*\))/).map(x=>x.trim());const hit=[];sels.forEach((s,i)=>{try{if(n.matches(s))hit.push(i)}catch(e){}});if(hit.length)out.push({rule:{selectorList:{selectors:sels.map(text=>({text})),text:r.selectorText},origin,style:props(r.style)},matchingSelectors:hit})}
  else if(r.cssRules){try{walk(r.cssRules,origin)}catch(e){}}}};
 for(const s of n.ownerDocument.styleSheets){if(s.disabled)continue;if(s.media&&s.media.length&&!matchMedia(s.media.mediaText).matches)continue;let rs;try{rs=s.cssRules}catch(e){continue}walk(rs,'regular')}
 const r={matchedCSSRules:out};if(n.style)r.inlineStyle=props(n.style);return r};
const ROLE={ARTICLE:'article',ASIDE:'complementary',BUTTON:'button',DATALIST:'listbox',DD:'definition',DETAILS:'group',DIALOG:'dialog',DT:'term',FIELDSET:'group',FIGURE:'figure',FORM:'form',H1:'heading',H2:'heading',H3:'heading',H4:'heading',H5:'heading',H6:'heading',HR:'separator',LI:'listitem',MAIN:'main',MENU:'list',METER:'meter',NAV:'navigation',OL:'list',OPTGROUP:'group',OPTION:'option',OUTPUT:'status',P:'paragraph',PROGRESS:'progressbar',SEARCH:'search',SUMMARY:'DisclosureTriangle',TABLE:'table',TBODY:'rowgroup',THEAD:'rowgroup',TFOOT:'rowgroup',TD:'cell',TEXTAREA:'textbox',TH:'columnheader',TR:'row',UL:'list',LABEL:'LabelText',BLOCKQUOTE:'blockquote',CODE:'code',EM:'emphasis',STRONG:'strong',SECTION:'section',TIME:'time',CAPTION:'caption',IFRAME:'Iframe',VIDEO:'video',AUDIO:'audio',CANVAS:'canvas',SVG:'image'};
const INPUT={button:'button',submit:'button',reset:'button',image:'button',checkbox:'checkbox',radio:'radio',range:'slider',number:'spinbutton',search:'searchbox',email:'textbox',tel:'textbox',url:'textbox',text:'textbox',password:'textbox',color:'ColorWell',date:'date',file:'button'};
const roleOf=n=>{const e=n.getAttribute('role');if(e)return e.trim().split(/\s+/)[0];const t=n.tagName;
 if(t==='A'||t==='AREA')return n.hasAttribute('href')?'link':'generic';if(t==='IMG')return n.getAttribute('alt')===''?'presentation':'image';if(t==='INPUT'){const ty=(n.type||'text').toLowerCase();if(ty==='hidden')return null;if(n.list&&(ty==='text'||ty==='search'||ty==='email'||ty==='tel'||ty==='url'))return'combobox';return INPUT[ty]||'textbox'}
 if(t==='SELECT')return n.multiple||n.size>1?'listbox':'combobox';if(t==='HEADER')return n.closest('article,aside,main,nav,section')?'generic':'banner';if(t==='FOOTER')return n.closest('article,aside,main,nav,section')?'generic':'contentinfo';
 if(t==='SECTION'&&(n.hasAttribute('aria-label')||n.hasAttribute('aria-labelledby')))return'region';return ROLE[t.toUpperCase()]||'generic'};
const FROMTEXT=new Set(['button','link','heading','cell','columnheader','rowheader','option','tab','menuitem','menuitemcheckbox','menuitemradio','checkbox','radio','switch','treeitem','tooltip','DisclosureTriangle','LabelText','term','row']);
const squash=s=>String(s||'').replace(/\s+/g,' ').trim();
const nameOf=(n,role)=>{const lb=n.getAttribute('aria-labelledby');if(lb){const s=lb.split(/\s+/).map(id=>{const e=n.ownerDocument.getElementById(id);return e?e.textContent:''}).join(' ');if(squash(s))return squash(s)}
 const al=n.getAttribute('aria-label');if(squash(al))return squash(al);
 if(n.labels&&n.labels.length){const s=[...n.labels].map(l=>l.textContent).join(' ');if(squash(s))return squash(s)}
 const t=n.tagName;if(t==='IMG'||t==='AREA'||(t==='INPUT'&&n.type==='image'))if(n.hasAttribute('alt'))return squash(n.getAttribute('alt'));
 if(t==='INPUT'&&(n.type==='button'||n.type==='submit'||n.type==='reset'))return squash(n.value||(n.type==='submit'?'Submit':n.type==='reset'?'Reset':''));
 if(t==='FIELDSET'){const l=n.querySelector(':scope>legend');if(l)return squash(l.textContent)}if(t==='TABLE'&&n.caption)return squash(n.caption.textContent);if(t==='FIGURE'){const c=n.querySelector(':scope>figcaption');if(c)return squash(c.textContent)}
 if(FROMTEXT.has(role))return squash(n.innerText!=null?n.innerText:n.textContent);
 if((t==='INPUT'||t==='TEXTAREA')&&n.placeholder)return squash(n.placeholder);
 return squash(n.getAttribute('title'))};
const SKIP=new Set(['HEAD','SCRIPT','STYLE','NOSCRIPT','TEMPLATE','META','LINK','TITLE']);
const hidden=n=>{if(n.getAttribute('aria-hidden')==='true'||n.hidden)return true;const s=getComputedStyle(n);return s.display==='none'||s.visibility==='hidden'};
R.ax=maxDepth=>{const out=[];
 const prop=(o,name,type,value)=>o.properties.push({name,value:{type,value}});
 const add=(n,parent,depth)=>{const i=R.id(n),o={nodeId:String(i),ignored:false,role:{type:'role',value:''},childIds:[],backendDOMNodeId:i};if(parent)o.parentId=parent.nodeId;out.push(o);
  if(n.nodeType===9){o.role.value='RootWebArea';o.name={type:'computedString',value:n.title||''};o.properties=[];prop(o,'focusable','booleanOrUndefined',true);if(n.hasFocus())prop(o,'focused','booleanOrUndefined',true)}
  else if(n.nodeType===3){o.role={type:'internalRole',value:'StaticText'};o.name={type:'computedString',value:squash(n.nodeValue)};return o}
  else{const role=roleOf(n);o.properties=[];if(!role||hidden(n)){o.ignored=true;o.ignoredReasons=[{name:'notRendered',value:{type:'boolean',value:true}}];o.role={type:'role',value:'none'};}else{o.role.value=role;const nm=nameOf(n,role);o.name={type:'computedString',value:nm};
   if(n.matches('a[href],button,input,select,textarea,[tabindex],[contenteditable=""],[contenteditable=true]')&&!n.disabled)prop(o,'focusable','booleanOrUndefined',true);if(n===n.ownerDocument.activeElement)prop(o,'focused','booleanOrUndefined',true);
   if(n.disabled)prop(o,'disabled','boolean',true);if(n.required)prop(o,'required','boolean',true);if(/^H[1-6]$/.test(n.tagName))prop(o,'level','integer',+n.tagName[1]);else if(n.hasAttribute('aria-level'))prop(o,'level','integer',+n.getAttribute('aria-level'));
   if(role==='checkbox'||role==='radio'||role==='switch'||role==='menuitemcheckbox'||role==='menuitemradio'){const c=n.hasAttribute('aria-checked')?n.getAttribute('aria-checked'):String(!!n.checked);prop(o,'checked','tristate',c)}
   if(n.hasAttribute('aria-expanded'))prop(o,'expanded','booleanOrUndefined',n.getAttribute('aria-expanded')==='true');else if(n.tagName==='DETAILS')prop(o,'expanded','booleanOrUndefined',n.open);
   if((n.tagName==='INPUT'||n.tagName==='TEXTAREA'||n.tagName==='SELECT')&&role!=='checkbox'&&role!=='radio'&&role!=='button')o.value={type:'string',value:n.type==='password'?'•'.repeat(n.value.length):String(n.value)};
   if(n.tagName==='A'&&n.href)prop(o,'url','string',n.href)}
   if(o.ignored)return o}
  if(maxDepth!=null&&maxDepth>=0&&depth>=maxDepth)return o;
  let cs=n.nodeType===9?(n.documentElement?[n.documentElement]:[]):kids(n);
  if(n.nodeType===1&&n.shadowRoot)cs=kids(n.shadowRoot);
  if(n.nodeType===1&&(n.tagName==='IFRAME'||n.tagName==='FRAME')){let cd=null;try{cd=n.contentDocument}catch(e){}cs=cd?[cd]:[]}
  for(const c of cs){if(c.nodeType!==1&&c.nodeType!==3&&c.nodeType!==9)continue;if(c.nodeType===1&&SKIP.has(c.tagName))continue;const k=add(c,o,depth+1);o.childIds.push(k.nodeId)}
  return o};
 add(document,null,0);return out};
return R}`
