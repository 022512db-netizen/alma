package app

import (
	"encoding/json"
	"fmt"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// bzSelPreload is electron/webview-preload.ts's selection reporter. An
// untrusted page cannot message the app, so its reports go to an in-page
// slot, window.__almaBzSel {id, seq, v}, that bzSelPoll reads.
const bzSelPreload = `(() => {
  if (window.__almaBzSel) return;
  const Q = { id: Math.random().toString(36).slice(2), seq: 0, v: null };
  Object.defineProperty(window, '__almaBzSel', { value: Q, enumerable: false });
  const MAX_TEXT = 20000;
  let last = null, raf = 0, selecting = false;
  function send(v) { Q.seq++; Q.v = v; }
  function currentSelection() {
    const sel = document.getSelection();
    if (!sel || sel.rangeCount === 0 || sel.isCollapsed) return null;
    const text = sel.toString().trim();
    if (!text) return null;
    const an = sel.anchorNode;
    const anchor = an instanceof Element ? an : an && an.parentElement;
    if (anchor && anchor.closest('input, textarea, [contenteditable=""], [contenteditable="true"]')) return null;
    const range = sel.getRangeAt(0);
    const rects = range.getClientRects();
    const first = rects.length > 0 ? rects[0] : range.getBoundingClientRect();
    const bounding = range.getBoundingClientRect();
    if (first.width === 0 && first.height === 0) return null;
    const rect = rects.length > 1
      ? { x: first.left, y: first.top, width: first.width, height: bounding.bottom - first.top }
      : { x: first.left, y: first.top, width: first.width, height: first.height };
    return { text: text.slice(0, MAX_TEXT), rect, viewport: { width: window.innerWidth, height: window.innerHeight } };
  }
  function report(force) {
    const next = currentSelection();
    const key = next ? JSON.stringify(next) : null;
    if (!force && key === last) return;
    last = key;
    send(next);
  }
  function scheduleReport() {
    if (raf) return;
    raf = requestAnimationFrame(() => { raf = 0; report(); });
  }
  document.addEventListener('mousedown', () => {
    selecting = true;
    if (last !== null) { last = null; send(null); }
  }, true);
  document.addEventListener('mouseup', () => { selecting = false; setTimeout(() => report(), 0); }, true);
  document.addEventListener('keyup', e => {
    if (e.shiftKey || e.key === 'Shift' || (e.key === 'a' && (e.metaKey || e.ctrlKey))) scheduleReport();
  }, true);
  document.addEventListener('selectionchange', () => {
    if (selecting) return;
    const sel = document.getSelection();
    if (!sel || sel.isCollapsed || sel.rangeCount === 0) scheduleReport();
  });
  document.addEventListener('scroll', () => scheduleReport(), true);
  window.addEventListener('resize', () => scheduleReport());
  window.addEventListener('pagehide', () => { last = null; send(null); });
})();`

// bzSelPollJS reads the slot when it changed since key ("id:seq"): null
// when it did not, "" when the page has no reporter (yet).
func bzSelPollJS(key string) string {
	k, _ := json.Marshal(key)
	return fmt.Sprintf(`(() => { const q = window.__almaBzSel; if (!q) return ''; const k = q.id + ':' + q.seq; if (k === %s) return null; return { key: k, v: q.v }; })()`, k)
}

// bzTranslatorCore is src/lib/inlineTranslation/core.ts as plain JS (the
// same function Electron serialises into the guest).
const bzTranslatorCore = `function (doc, options) {
  const ATTR = 'data-alma-translation';
  const SKIP = /^(PRE|CODE|SCRIPT|STYLE|TEXTAREA|INPUT|SVG|MATH|KBD|SAMP)$/;
  const INLINE = /^(inline|inline-block|inline-flex|inline-grid|contents|ruby|ruby-text)$/;
  const markClass = options && options.markClass ? options.markClass : '';
  const markStyle = options && options.markStyle ? options.markStyle : '';
  const revertTitle = options && options.revertTitle ? options.revertTitle : '';
  const jobs = new Map();
  let counter = 0;
  const win = doc.defaultView;
  function isSkipped(el) {
    while (el) {
      if (SKIP.test(el.tagName) || el.hasAttribute(ATTR) || el.getAttribute('translate') === 'no') return true;
      el = el.parentElement;
    }
    return false;
  }
  function blockOf(node) {
    let el = node.nodeType === 1 ? node : node.parentElement;
    while (el && el !== doc.body) {
      const display = win ? win.getComputedStyle(el).display : 'block';
      if (!INLINE.test(display)) return el;
      el = el.parentElement;
    }
    return el || doc.body;
  }
  function collect(range) {
    const root = range.commonAncestorContainer;
    const parts = [];
    const push = node => {
      if (isSkipped(node.parentElement)) return;
      const start = node === range.startContainer ? range.startOffset : 0;
      const end = node === range.endContainer ? range.endOffset : node.data.length;
      if (end <= start) return;
      if (!node.data.slice(start, end).trim()) return;
      parts.push({ node, start, end });
    };
    if (root.nodeType === 3) {
      push(root);
    } else {
      const walker = doc.createTreeWalker(root, 4);
      let current = walker.nextNode();
      while (current) {
        if (range.intersectsNode(current)) push(current);
        current = walker.nextNode();
      }
    }
    const segments = [];
    for (const part of parts) {
      const block = blockOf(part.node);
      const last = segments[segments.length - 1];
      const text = part.node.data.slice(part.start, part.end);
      if (last && last.block === block) { last.parts.push(part); last.text += text; }
      else segments.push({ block, parts: [part], text });
    }
    return segments.filter(s => s.text.trim().length > 0);
  }
  function revertJob(job) {
    for (const span of job.spans) if (span.parentNode) span.parentNode.removeChild(span);
    for (const r of job.restores) {
      for (const created of r.created) if (created.parentNode) created.parentNode.removeChild(created);
      if (r.base.isConnected) r.base.nodeValue = r.original;
    }
    job.spans = [];
    job.restores = [];
  }
  function makeSpan(jobId, text) {
    const span = doc.createElement('span');
    span.setAttribute(ATTR, jobId);
    if (markClass) span.className = markClass;
    if (markStyle) span.setAttribute('style', markStyle);
    if (revertTitle) span.title = revertTitle;
    span.textContent = text;
    return span;
  }
  const core = {
    prepare(range) {
      const segments = collect(range);
      if (!segments.length) return null;
      const jobId = 't' + Date.now().toString(36) + (++counter).toString(36);
      jobs.set(jobId, { segments, restores: [], spans: [], applied: false });
      return { jobId, segments: segments.map(s => s.text.replace(/\s+/g, ' ').trim()) };
    },
    apply(jobId, translations) {
      const job = jobs.get(jobId);
      if (!job || job.applied) return false;
      if (translations.length !== job.segments.length) return false;
      for (const s of job.segments) for (const p of s.parts) if (!p.node.isConnected) return false;
      job.applied = true;
      job.segments.forEach((segment, i) => {
        const translated = translations[i];
        let first = null;
        for (const part of segment.parts) {
          const base = part.node;
          const original = base.data;
          const created = [];
          let covered = base;
          if (part.start > 0) { covered = base.splitText(part.start); created.push(covered); }
          const coveredLength = part.end - part.start;
          if (coveredLength < covered.data.length) created.push(covered.splitText(coveredLength));
          covered.nodeValue = '';
          job.restores.push({ base, original, created });
          if (!first) first = covered;
        }
        if (first && first.parentNode) {
          const lead = /^\s/.test(segment.text) ? ' ' : '';
          const trail = /\s$/.test(segment.text) ? ' ' : '';
          const span = makeSpan(jobId, lead + translated + trail);
          first.parentNode.insertBefore(span, first);
          job.spans.push(span);
        }
      });
      return true;
    },
    revert(jobId) { const job = jobs.get(jobId); if (!job) return; revertJob(job); jobs.delete(jobId); },
    revertAll() { for (const [id, job] of jobs) { revertJob(job); jobs.delete(id); } },
    cancel(jobId) { const job = jobs.get(jobId); if (job && !job.applied) jobs.delete(jobId); },
    jobAt(node) {
      let el = node ? (node.nodeType === 1 ? node : node.parentElement) : null;
      while (el) {
        const id = el.getAttribute(ATTR);
        if (id) return jobs.has(id) ? id : null;
        el = el.parentElement;
      }
      return null;
    },
    bindRevertOnClick() {
      const onClick = e => {
        const selection = doc.getSelection();
        if (selection && !selection.isCollapsed) return;
        const id = core.jobAt(e.target);
        if (!id) return;
        e.preventDefault();
        e.stopPropagation();
        core.revert(id);
      };
      doc.addEventListener('click', onClick, true);
      return () => doc.removeEventListener('click', onClick, true);
    },
  };
  return core;
}`

// bzGuestMarkStyle is GUEST_MARK_STYLE.
const bzGuestMarkStyle = `text-decoration: underline dashed; text-decoration-color: color-mix(in srgb, currentColor 35%, transparent); text-underline-offset: 3px; text-decoration-thickness: 1px; cursor: pointer;`

// bzTranslatorJS is guestTranslatorScript(): the page's translator,
// made on first use.
func bzTranslatorJS() string {
	opts, _ := json.Marshal(map[string]string{"markStyle": bzGuestMarkStyle, "revertTitle": i18n.T("translate.clickToRevert", "Click to show the original")})
	return `(() => { if (!window.__almaTranslator) { window.__almaTranslator = (` + bzTranslatorCore + `)(document, ` + string(opts) + `); window.__almaTranslator.bindRevertOnClick(); } return window.__almaTranslator; })()`
}

func bzTranslatePrepareJS() string {
	return `(() => { const t = ` + bzTranslatorJS() + `; const s = document.getSelection(); if (!s || s.rangeCount === 0 || s.isCollapsed) return null; return t.prepare(s.getRangeAt(0)); })()`
}

func bzTranslateApplyJS(jobID string, translations []string) string {
	id, _ := json.Marshal(jobID)
	tr, _ := json.Marshal(translations)
	return `(() => { const t = ` + bzTranslatorJS() + `; const id = ` + string(id) + `; const ok = t.apply(id, ` + string(tr) + `); if (!ok) t.cancel(id); const s = document.getSelection(); if (s) s.removeAllRanges(); return ok; })()`
}

func bzTranslateCancelJS(jobID string) string {
	id, _ := json.Marshal(jobID)
	return `(() => { const t = ` + bzTranslatorJS() + `; t.cancel(` + string(id) + `); })()`
}
