package app

// c3HoPreload extends hoPreload (handoff_window.go) to the loads that are
// not one of its element attributes. Electron's protocol.handle answers
// every request of the handoff partition; mygo cannot handle http(s), so
// the page rewrites them to blob: URLs fetched through the E2E bridge:
//   - CSS url() in style attributes and <style> text (backgrounds,
//     @font-face, @import), also when set through element.style;
//   - srcset of <img> and <source>;
//   - src / poster set on elements that never join the document
//     (new Image(), new Audio(url), a preloading <video>).
//
// What is left: url() inside a tunnelled stylesheet that is relative to
// it, workers, and FontFace(…, 'url(…)') built from script.
const c3HoPreload = `
;(() => {
  const SENT = 'https://alma-e2e.local';
  const LOOP = /^https?:\/\/(localhost|127\.0\.0\.1|\[::1\])(:\d+)?\/api\//i;
  const isTunnel = s => typeof s === 'string' && (s.startsWith(SENT + '/') || LOOP.test(s));
  const blobs = new Map();
  const toBlob = s => {
    let p = blobs.get(s);
    if (!p) {
      p = window.fetch(s).then(r => { if (!r.ok) throw new Error('HTTP ' + r.status); return r.blob(); }).then(b => URL.createObjectURL(b));
      blobs.set(s, p);
      p.catch(() => blobs.delete(s));
    }
    return p;
  };
  const URLRE = /url\(\s*(['"]?)([^'")]+)\1\s*\)|@import\s+(['"])([^'"]+)\3/g;
  const cssURLs = css => {
    const out = new Set();
    for (const m of css.matchAll(URLRE)) {
      const u = (m[2] || m[4] || '').trim();
      if (isTunnel(u)) out.add(u);
    }
    return [...out];
  };
  const rewriteCSS = css => Promise.all(cssURLs(css).map(u => toBlob(u).then(b => [u, b], () => [u, null]))).then(pairs => {
    const map = new Map(pairs.filter(p => p[1]));
    return css.replace(URLRE, (all, q1, u1, q2, u2) => {
      const u = (u1 || u2 || '').trim();
      if (!map.has(u)) return all;
      return u1 !== undefined ? 'url("' + map.get(u) + '")' : '@import "' + map.get(u) + '"';
    });
  });
  const srcsetURLs = v => v.split(/,\s+/).map(c => c.trim().split(/\s+/)[0]).filter(isTunnel);
  const rewriteSrcset = v => Promise.all(srcsetURLs(v).map(u => toBlob(u).then(b => [u, b], () => [u, null]))).then(pairs => {
    const map = new Map(pairs.filter(p => p[1]));
    return v.split(/,\s+/).map(c => {
      const parts = c.trim().split(/\s+/);
      if (map.has(parts[0])) parts[0] = map.get(parts[0]);
      return parts.join(' ');
    }).join(', ');
  });
  const fixAttr = (el, a, find, rewrite) => {
    const v = el.getAttribute(a);
    if (!v || !find(v).length) return;
    rewrite(v).then(n => { if (n !== v && el.getAttribute(a) === v) el.setAttribute(a, n); }, () => {});
  };
  const fixStyleText = el => {
    const v = el.textContent;
    if (!v || !cssURLs(v).length) return;
    rewriteCSS(v).then(n => { if (n !== v && el.textContent === v) el.textContent = n; }, () => {});
  };
  const fix = el => {
    if (!(el instanceof Element)) return;
    if (el.hasAttribute('style')) fixAttr(el, 'style', cssURLs, rewriteCSS);
    if (el.hasAttribute('srcset')) fixAttr(el, 'srcset', srcsetURLs, rewriteSrcset);
    if (el.localName === 'style') fixStyleText(el);
  };
  const scan = n => {
    if (!(n instanceof Element)) return;
    fix(n);
    n.querySelectorAll('[style],[srcset],style').forEach(fix);
  };
  const start = () => {
    new MutationObserver(records => {
      for (const r of records) {
        if (r.type === 'attributes') fix(r.target);
        else if (r.type === 'characterData') { const p = r.target.parentElement; if (p && p.localName === 'style') fixStyleText(p); }
        else {
          if (r.target instanceof Element && r.target.localName === 'style') fixStyleText(r.target);
          r.addedNodes.forEach(scan);
        }
      }
    }).observe(document.documentElement, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ['style', 'srcset'] });
    scan(document.documentElement);
  };
  if (document.documentElement) start();
  else document.addEventListener('readystatechange', start, { once: true });
  // Elements outside the document: the attribute observer never sees them.
  const patch = (C, prop) => {
    const d = C && Object.getOwnPropertyDescriptor(C.prototype, prop);
    if (!d || !d.set || !d.get) return;
    Object.defineProperty(C.prototype, prop, {
      configurable: true,
      enumerable: d.enumerable,
      get() { return d.get.call(this); },
      set(v) {
        d.set.call(this, v);
        const s = String(v);
        if (!isTunnel(s) || this.isConnected) return;
        toBlob(s).then(u => { if (this.getAttribute(prop) === s) d.set.call(this, u); }, () => {});
      },
    });
  };
  patch(window.HTMLImageElement, 'src');
  patch(window.HTMLMediaElement, 'src');
  patch(window.HTMLSourceElement, 'src');
  patch(window.HTMLVideoElement, 'poster');
  const NativeAudio = window.Audio;
  if (NativeAudio) {
    const Audio = function (src) {
      const a = new NativeAudio();
      if (src !== undefined) a.src = src;
      return a;
    };
    Audio.prototype = NativeAudio.prototype;
    window.Audio = Audio;
  }
})();`
