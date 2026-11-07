package app

// Emulation on WebKit, which has none of CDP's: the device scale factor
// and screen of Emulation.setDeviceMetricsOverride (`alma iab viewport`,
// whose CSS size br_iab_viewport.go gives the view), touch emulation
// (Emulation.setTouchEmulationEnabled, which origin's viewport turns on
// with mobile) and Emulation.setEmulatedMedia. A script every document
// runs at its start, in every frame (mygo's Page.SetExtraScripts), tells
// the page what Chrome's emulation does: devicePixelRatio and screen,
// maxTouchPoints, ontouchstart and touch events for the mouse's presses,
// the media type and features in its style sheets' media queries and
// matchMedia. The document showing gets it at once.

import (
	"encoding/json"
	"sort"
	"strings"
	"sync"
)

// z3Emu is a tab's emulation.
type z3Emu struct {
	DSF      float64           `json:"dsf,omitempty"`
	Screen   []float64         `json:"screen,omitempty"`
	Touch    bool              `json:"touch,omitempty"`
	MaxTouch int               `json:"maxTouch,omitempty"`
	Media    string            `json:"media,omitempty"`
	Features map[string]string `json:"features,omitempty"`
}

func (e z3Emu) empty() bool {
	return e.DSF == 0 && len(e.Screen) == 0 && !e.Touch && e.Media == "" && len(e.Features) == 0
}

var (
	z3EmuMu sync.Mutex
	z3Emus  = map[string]*z3Emu{} // tab id
	// z3Scripts is each tab's document start scripts: the emulation's
	// (key "") and those of Page.addScriptToEvaluateOnNewDocument.
	z3Scripts = map[string]map[string]string{}
	z3ScriptN int
)

// z3ScriptPage is a page taking document start scripts.
type z3ScriptPage interface{ SetExtraScripts(sources []string) }

func (p brIabView) SetExtraScripts(sources []string) { p.v.Page().SetExtraScripts(sources) }

// z3SetScript sets (src "" removes) the tab's document start script id
// and gives the page the tab's scripts, the emulation's first, then the
// others in the order they came. Under z3EmuMu.
func z3SetScript(b brIabTarget, id, src string) {
	sp, ok := b.page.(z3ScriptPage)
	if !ok || b.tab == nil {
		return
	}
	m := z3Scripts[b.tab.id]
	if m == nil {
		m = map[string]string{}
		z3Scripts[b.tab.id] = m
	}
	if src == "" {
		delete(m, id)
	} else {
		m[id] = src
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) < len(keys[j]) // "" first, then 1 < 10
		}
		return keys[i] < keys[j]
	})
	srcs := make([]string, 0, len(keys))
	for _, k := range keys {
		srcs = append(srcs, m[k])
	}
	if len(m) == 0 {
		delete(z3Scripts, b.tab.id)
	}
	sp.SetExtraScripts(srcs)
}

// z3Emulate changes the tab's emulation with fn and tells the page.
func z3Emulate(b brIabTarget, fn func(e *z3Emu)) error {
	if _, ok := b.page.(z3ScriptPage); !ok || b.tab == nil {
		return nil
	}
	z3EmuMu.Lock()
	e := z3Emus[b.tab.id]
	had := e != nil
	if e == nil {
		e = &z3Emu{}
	}
	next := *e
	next.Features = map[string]string{}
	for k, v := range e.Features {
		next.Features[k] = v
	}
	fn(&next)
	if !had && next.empty() {
		z3EmuMu.Unlock()
		return nil // the page has nothing to undo
	}
	cfg, _ := json.Marshal(next)
	src := strings.Replace(z3EmuJS, "__CFG__", string(cfg), 1)
	if next.empty() {
		delete(z3Emus, b.tab.id)
		z3SetScript(b, "", "")
	} else {
		z3Emus[b.tab.id] = &next
		z3SetScript(b, "", src)
	}
	z3EmuMu.Unlock()
	_, err := b.page.Eval(src)
	return err
}

// z3EmuViewport is brIabViewport's on WebKit: origin's device scale
// factor (deviceScaleFactor, else 3 for mobile and 1), its screen of the
// viewport's size, and touch emulation with mobile.
func z3EmuViewport(b brIabTarget, body map[string]any, width, height float64) {
	dsf := brIabNum(body, "deviceScaleFactor", 0)
	mobile := body["mobile"] == true
	if dsf == 0 {
		dsf = 1
		if mobile {
			dsf = 3
		}
	}
	_ = z3Emulate(b, func(e *z3Emu) {
		e.DSF, e.Screen = dsf, []float64{width, height}
		e.Touch, e.MaxTouch = mobile, 0
		if mobile {
			e.MaxTouch = 5
		}
	})
}

// z3EmuClearViewport is brIabClearViewport's on WebKit.
func z3EmuClearViewport(b brIabTarget) {
	_ = z3Emulate(b, func(e *z3Emu) {
		e.DSF, e.Screen, e.Touch, e.MaxTouch = 0, nil, false, 0
	})
}

// z3CDPEmulation answers the Emulation methods WebKit has no other way to.
func z3CDPEmulation(b brIabTarget, method string, params map[string]any) (any, bool, error) {
	switch method {
	case "Emulation.setTouchEmulationEnabled":
		on := params["enabled"] == true
		n := int(z3Num(params, "maxTouchPoints"))
		if n == 0 {
			n = 1
		}
		return map[string]any{}, true, z3Emulate(b, func(e *z3Emu) { e.Touch, e.MaxTouch = on, n })
	case "Emulation.setEmitTouchEventsForMouse":
		on := params["enabled"] == true
		return map[string]any{}, true, z3Emulate(b, func(e *z3Emu) {
			e.Touch = on
			if on && e.MaxTouch == 0 {
				e.MaxTouch = 1
			}
		})
	case "Emulation.setEmulatedMedia":
		media, _ := params["media"].(string)
		feats := map[string]string{}
		if arr, ok := params["features"].([]any); ok {
			for _, f := range arr {
				m, _ := f.(map[string]any)
				name, _ := m["name"].(string)
				value, _ := m["value"].(string)
				if name != "" && value != "" {
					feats[strings.ToLower(name)] = strings.ToLower(value)
				}
			}
		}
		return map[string]any{}, true, z3Emulate(b, func(e *z3Emu) { e.Media, e.Features = strings.ToLower(media), feats })
	case "Emulation.setScriptExecutionDisabled", "Emulation.setFocusEmulationEnabled",
		"Emulation.setDefaultBackgroundColorOverride", "Emulation.setScrollbarsHidden":
		return nil, false, nil
	}
	return nil, false, nil
}

// z3EmuJS is the emulation script; __CFG__ is the z3Emu.
const z3EmuJS = `(()=>{
const K=Symbol.for('alma.emulation');
const st=window[K]||(window[K]={});
st.cfg=__CFG__;
if(st.apply){st.apply();return}
const nav=navigator,scr=window.screen;
const own=(o,k)=>Object.getOwnPropertyDescriptor(o,k);
const def=(o,k,get)=>{try{Object.defineProperty(o,k,{get,configurable:true})}catch(e){}};
const und=(o,k)=>{try{delete o[k]}catch(e){}};
const dprDesc=own(window,'devicePixelRatio');
const omm=window.matchMedia&&window.matchMedia.bind(window);
const T='(min-width:0px)',F='(min-width:100000000px)';
const off=new Set(['none','no-preference','0']);
const num=s=>{s=String(s).trim().toLowerCase();let m=s.match(/^([\d.]+)\s*(dppx|x|dpi|dpcm)?$/);if(!m)return NaN;let v=+m[1];if(m[2]==='dpi')v/=96;if(m[2]==='dpcm')v=v*2.54/96;return v};
function rewrite(q){
 const c=st.cfg;let s=String(q);
 if(c.media){s=s.replace(/(^|,)(\s*(?:only\s+|not\s+)?)(screen|print)\b/gi,(m,a,b,t)=>a+b+(t.toLowerCase()===c.media?'all':'speech'))}
 const feats=Object.assign({},c.features||{});
 if(c.touch){feats.pointer=feats.pointer||'coarse';feats['any-pointer']=feats['any-pointer']||'coarse';feats.hover=feats.hover||'none';feats['any-hover']=feats['any-hover']||'none'}
 s=s.replace(/\(\s*([a-z-]+)\s*(?::\s*([^)]*?))?\s*\)/gi,(m,name,val)=>{
  name=name.toLowerCase();
  if(c.dsf){
   const r=name.replace(/^-webkit-/,'').replace(/^(min-|max-)/,'');const p=(name.match(/(min|max)-/)||[])[1];
   if(r==='device-pixel-ratio'||r==='resolution'){if(val===undefined)return T;const v=num(val);if(isNaN(v))return m;return (p==='min'?c.dsf>=v:p==='max'?c.dsf<=v:c.dsf===v)?T:F}
  }
  if(!(name in feats))return m;
  const want=feats[name];
  if(val===undefined)return off.has(want)?F:T;
  return val.trim().toLowerCase()===want?T:F});
 return s}
st.rewrite=rewrite;
const orig=new WeakMap();
function fix(media){if(!media)return;let o=orig.get(media);if(o===undefined){o=media.mediaText;orig.set(media,o)}const n=rewrite(o);if(media.mediaText!==n)try{media.mediaText=n}catch(e){}}
function walk(rules){if(!rules)return;for(const r of rules){if(r.media)fix(r.media);if(r.styleSheet)sheet(r.styleSheet);let rs;try{rs=r.cssRules}catch(e){}if(rs)walk(rs)}}
function sheet(s){if(s.media&&s.media.length)fix(s.media);let rs;try{rs=s.cssRules}catch(e){return}walk(rs)}
function sheets(){try{for(const s of document.styleSheets)sheet(s)}catch(e){}}
let queued=false;
function later(){if(queued)return;queued=true;Promise.resolve().then(()=>{queued=false;sheets()})}
const touchOn=()=>!!st.cfg.touch;
const NTouch=window.Touch,NTouchEvent=window.TouchEvent;
const FTouch=class Touch{constructor(i){Object.assign(this,i)}};
const FTouchEvent=class TouchEvent extends UIEvent{constructor(t,i){super(t,i);i=i||{};this.touches=i.touches||[];this.targetTouches=i.targetTouches||[];this.changedTouches=i.changedTouches||[];this.altKey=!!i.altKey;this.ctrlKey=!!i.ctrlKey;this.metaKey=!!i.metaKey;this.shiftKey=!!i.shiftKey}};
const PTouch=NTouch||FTouch,PTouchEvent=NTouchEvent||FTouchEvent;
// An engine's own Touch and TouchEvent can refuse the emulated points.
const mk=(N,F,a,b)=>{try{return b===undefined?new N(a):new N(a,b)}catch(e){return b===undefined?new F(a):new F(a,b)}};
const val=(o,k,v)=>{try{Object.defineProperty(o,k,{value:v,writable:true,configurable:true})}catch(e){}};
let start=null,cancelled=false;
function touch(type,e,target){
 const t=mk(PTouch,FTouch,{identifier:1,target,clientX:e.clientX,clientY:e.clientY,pageX:e.pageX,pageY:e.pageY,screenX:e.screenX,screenY:e.screenY,radiusX:1,radiusY:1,rotationAngle:0,force:1});
 const T=t instanceof FTouch?FTouchEvent:PTouchEvent;
 const live=type==='touchend'?[]:[t];
 const ev=mk(T,FTouchEvent,type,{bubbles:true,cancelable:true,composed:true,view:window,touches:live,targetTouches:live,changedTouches:[t],altKey:e.altKey,ctrlKey:e.ctrlKey,metaKey:e.metaKey,shiftKey:e.shiftKey});
 return !target.dispatchEvent(ev)}
const stop=e=>{e.stopImmediatePropagation();e.preventDefault()};
addEventListener('mousedown',e=>{if(!touchOn()||!e.isTrusted||e.button!==0)return;start=e.target;cancelled=touch('touchstart',e,start);if(cancelled)stop(e)},true);
addEventListener('mousemove',e=>{if(!touchOn()||!e.isTrusted||!start)return;if(touch('touchmove',e,start)||cancelled)stop(e)},true);
addEventListener('mouseup',e=>{if(!touchOn()||!e.isTrusted||!start||e.button!==0)return;const s=start;start=null;if(touch('touchend',e,s))cancelled=true;if(cancelled)stop(e)},true);
addEventListener('click',e=>{if(!touchOn()||!e.isTrusted||!cancelled)return;cancelled=false;stop(e)},true);
st.apply=function(){
 const c=st.cfg;
 if(c.dsf)def(window,'devicePixelRatio',()=>st.cfg.dsf);else if(dprDesc)Object.defineProperty(window,'devicePixelRatio',dprDesc);else und(window,'devicePixelRatio');
 if(c.screen&&c.screen.length===2){for(const[k,i]of[['width',0],['height',1],['availWidth',0],['availHeight',1]])def(scr,k,()=>st.cfg.screen?st.cfg.screen[i]:0)}else for(const k of['width','height','availWidth','availHeight'])und(scr,k);
 if(c.touch){def(nav,'maxTouchPoints',()=>st.cfg.maxTouch||1);
  if(!('ontouchstart' in window)){for(const k of['ontouchstart','ontouchmove','ontouchend','ontouchcancel'])val(window,k,null);st.ots=1}
  if(!NTouch){val(window,'Touch',PTouch);st.pt=1}if(!NTouchEvent){val(window,'TouchEvent',PTouchEvent);st.pte=1}}
 else{und(nav,'maxTouchPoints');
  if(st.ots){for(const k of['ontouchstart','ontouchmove','ontouchend','ontouchcancel'])und(window,k);st.ots=0}
  if(st.pt){und(window,'Touch');st.pt=0}if(st.pte){und(window,'TouchEvent');st.pte=0}}
 sheets()};
if(omm){const mm=function matchMedia(q){return omm(rewrite(q))};try{Object.defineProperty(window,'matchMedia',{value:mm,writable:true,configurable:true})}catch(e){}}
new MutationObserver(later).observe(document,{subtree:true,childList:true,attributes:true,attributeFilter:['media','href','rel']});
addEventListener('load',e=>{const t=e.target;if(t&&(t.tagName==='LINK'||t.tagName==='STYLE'))later()},true);
addEventListener('DOMContentLoaded',later);
st.apply();
})()`
