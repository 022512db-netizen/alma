(() => {
  if (window.__almaIab) return true;

  const IMPLICIT_ROLE = {
    A: 'link', BUTTON: 'button', INPUT_text: 'textbox', INPUT_search: 'searchbox',
    INPUT_checkbox: 'checkbox', INPUT_radio: 'radio', INPUT_submit: 'button',
    INPUT_button: 'button', TEXTAREA: 'textbox', SELECT: 'combobox', IMG: 'img',
    H1: 'heading', H2: 'heading', H3: 'heading', H4: 'heading', H5: 'heading', H6: 'heading',
    NAV: 'navigation', MAIN: 'main', HEADER: 'banner', FOOTER: 'contentinfo',
    UL: 'list', OL: 'list', LI: 'listitem', TABLE: 'table'
  };

  function implicitRole(el) {
    if (el.hasAttribute('role')) return el.getAttribute('role');
    if (el.tagName === 'INPUT') return IMPLICIT_ROLE['INPUT_' + (el.getAttribute('type') || 'text')] || 'textbox';
    return IMPLICIT_ROLE[el.tagName] || null;
  }

  function accName(el) {
    const al = el.getAttribute('aria-label');
    if (al) return al.trim();
    const lb = el.getAttribute('aria-labelledby');
    if (lb) {
      const t = lb.split(/\s+/).map(id => { const n = document.getElementById(id); return n ? n.textContent : ''; }).join(' ').trim();
      if (t) return t;
    }
    if (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT') {
      if (el.id) { const l = document.querySelector('label[for="' + CSS.escape(el.id) + '"]'); if (l) return l.textContent.trim(); }
      const wrap = el.closest('label'); if (wrap) return wrap.textContent.trim();
      if (el.getAttribute('placeholder')) return el.getAttribute('placeholder').trim();
    }
    if (el.tagName === 'IMG') return (el.getAttribute('alt') || '').trim();
    return (el.textContent || '').trim().replace(/\s+/g, ' ');
  }

  function isVisible(el) {
    if (!el || !el.getClientRects) return false;
    if (el.getClientRects().length === 0) return false;
    const s = getComputedStyle(el);
    return s.visibility !== 'hidden' && s.display !== 'none' && s.opacity !== '0';
  }

  function matchText(matcher, actual, exact) {
    if (matcher == null) return true;
    actual = (actual || '').trim().replace(/\s+/g, ' ');
    if (matcher && typeof matcher === 'object' && matcher.__regex) {
      try { return new RegExp(matcher.source, matcher.flags || '').test(actual); } catch (e) { return false; }
    }
    const m = String(matcher).trim().replace(/\s+/g, ' ');
    return exact ? actual === m : actual.toLowerCase().includes(m.toLowerCase());
  }

  function rootList() { return [document]; }

  function queryAll(scopes, selector) {
    const out = [];
    for (const s of scopes) { try { out.push(...s.querySelectorAll(selector)); } catch (e) {} }
    return out;
  }

  function applyStep(els, step) {
    const a = step.args || [];
    switch (step.m) {
      case 'locator': return queryAll(els.length ? els : rootList(), a[0]);
      case 'getByRole': {
        const role = a[0]; const opts = a[1] || {};
        const scope = els.length ? els : [document.documentElement];
        const all = [];
        for (const sc of scope) all.push(...sc.querySelectorAll('*'));
        return all.filter(el => implicitRole(el) === role && (opts.name == null || matchText(opts.name, accName(el), opts.exact)));
      }
      case 'getByText': {
        const scope = els.length ? els : [document.documentElement];
        const all = []; for (const sc of scope) all.push(...sc.querySelectorAll('*'));
        return all.filter(el => el.children.length === 0 || el.matches('button,a,label,span,p,h1,h2,h3,h4,h5,h6,li,td,th,div')).filter(el => matchText(a[0], el.textContent, (a[1]||{}).exact));
      }
      case 'getByLabel': {
        const scope = els.length ? els : [document.documentElement];
        const all = []; for (const sc of scope) all.push(...sc.querySelectorAll('input,textarea,select,[role=textbox],[role=combobox]'));
        return all.filter(el => matchText(a[0], accName(el), (a[1]||{}).exact));
      }
      case 'getByPlaceholder': {
        const scope = els.length ? els : [document.documentElement];
        const all = []; for (const sc of scope) all.push(...sc.querySelectorAll('[placeholder]'));
        return all.filter(el => matchText(a[0], el.getAttribute('placeholder'), (a[1]||{}).exact));
      }
      case 'getByTestId': {
        const scope = els.length ? els : rootList();
        return queryAll(scope, '[data-testid="' + CSS.escape(String(a[0])) + '"]');
      }
      case 'filter': {
        const opts = a[0] || {};
        return els.filter(el => opts.hasText == null || matchText(opts.hasText, el.textContent, false));
      }
      case 'first': return els.slice(0, 1);
      case 'last': return els.slice(-1);
      case 'nth': return els.slice(a[0], a[0] + 1);
      case 'visible': return els.filter(isVisible);
      default: return els;
    }
  }

  function resolve(steps) {
    let els = [];
    for (const step of steps) els = applyStep(els, step);
    return els;
  }

  function setNativeValue(el, value) {
    const proto = el.tagName === 'TEXTAREA' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    const setter = Object.getOwnPropertyDescriptor(proto, 'value');
    if (setter && setter.set) setter.set.call(el, value); else el.value = value;
    el.dispatchEvent(new Event('input', { bubbles: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
  }

  async function doAction(els, action) {
    const a = action.args || [];
    const first = els[0];
    const needEl = ['click','dblclick','fill','type','press','check','uncheck','selectOption','textContent','innerText','getAttribute','isVisible','isEnabled','boundingBox','scrollIntoView','hover'];
    if (needEl.includes(action.m)) {
      if (!first) return { success: false, error: 'Locator resolved to 0 elements' };
    }
    switch (action.m) {
      case 'count': return { success: true, value: els.length };
      case 'click': first.scrollIntoView({ block: 'center' }); first.click(); return { success: true };
      case 'dblclick': first.scrollIntoView({ block: 'center' }); first.dispatchEvent(new MouseEvent('dblclick', { bubbles: true })); return { success: true };
      case 'hover': first.dispatchEvent(new MouseEvent('mouseover', { bubbles: true })); return { success: true };
      case 'fill': first.focus(); if (first.isContentEditable) { first.textContent = a[0]; first.dispatchEvent(new InputEvent('input', { bubbles: true })); } else { setNativeValue(first, a[0]); } return { success: true };
      case 'type': first.focus(); for (const ch of String(a[0])) { if (!first.isContentEditable) setNativeValue(first, (first.value||'') + ch); } return { success: true };
      case 'press': {
        first.focus();
        const key = a[0];
        const opts = { key, code: key, bubbles: true };
        first.dispatchEvent(new KeyboardEvent('keydown', opts));
        first.dispatchEvent(new KeyboardEvent('keyup', opts));
        if (key === 'Enter' && first.form && typeof first.form.requestSubmit === 'function') { try { first.form.requestSubmit(); } catch (e) {} }
        return { success: true };
      }
      case 'check': if (!first.checked) first.click(); return { success: true };
      case 'uncheck': if (first.checked) first.click(); return { success: true };
      case 'selectOption': { const v = a[0]; first.value = (v && v.value != null) ? v.value : v; first.dispatchEvent(new Event('change', { bubbles: true })); return { success: true }; }
      case 'textContent': return { success: true, value: first.textContent };
      case 'innerText': return { success: true, value: first.innerText };
      case 'getAttribute': return { success: true, value: first.getAttribute(a[0]) };
      case 'isVisible': return { success: true, value: isVisible(first) };
      case 'isEnabled': return { success: true, value: !first.disabled };
      case 'scrollIntoView': first.scrollIntoView({ block: 'center' }); return { success: true };
      case 'boundingBox': { const r = first.getBoundingClientRect(); return { success: true, value: { x: r.x, y: r.y, width: r.width, height: r.height } }; }
      case 'waitFor': {
        const state = (a[0] && a[0].state) || 'visible';
        const timeout = (a[0] && a[0].timeoutMs) || 5000;
        const start = Date.now();
        // steps are captured by the caller via re-resolve below
        return { success: true, value: { deferred: true, state, timeout, start } };
      }
      default: return { success: false, error: 'Unknown action: ' + action.m };
    }
  }

  async function run(json) {
    let parsed; try { parsed = JSON.parse(json); } catch (e) { return { success: false, error: 'bad payload' }; }
    const { steps, action } = parsed;
    // waitFor polls a re-resolution of the locator.
    if (action.m === 'waitFor') {
      const opts = (action.args && action.args[0]) || {};
      const state = opts.state || 'visible';
      const timeout = opts.timeoutMs || 5000;
      const start = Date.now();
      while (Date.now() - start < timeout) {
        const els = resolve(steps);
        const el = els[0];
        const ok = state === 'attached' ? !!el : state === 'detached' ? !el : state === 'hidden' ? (!el || !isVisible(el)) : (!!el && isVisible(el));
        if (ok) return { success: true };
        await new Promise(r => setTimeout(r, 100));
      }
      return { success: false, error: 'waitFor(' + state + ') timed out' };
    }
    const els = resolve(steps).filter(e => e && e.nodeType === 1);
    return doAction(els, action);
  }

  function snapshot() {
    const sel = 'a,button,input,textarea,select,[role=button],[role=link],[role=textbox],[role=checkbox],[role=tab],[onclick],summary';
    const els = [...document.querySelectorAll(sel)].filter(isVisible).slice(0, 200);
    return els.map((el, i) => {
      const r = el.getBoundingClientRect();
      return {
        ref: 'e' + (i + 1),
        role: implicitRole(el),
        name: accName(el).slice(0, 120),
        tag: el.tagName.toLowerCase(),
        type: el.getAttribute('type') || undefined,
        box: { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) }
      };
    });
  }

  window.__almaIab = { run, snapshot, resolve, version: 1 };
  return true;
})()