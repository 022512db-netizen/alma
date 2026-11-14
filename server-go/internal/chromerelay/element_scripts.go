// The page-side JavaScript of chromeRelayManager.ts's element tools (B71),
// copied verbatim from its template literals. Each is a template literal's text with its ${...} left in place; element.go fills them.

package chromerelay

const (
	jsElementFacts = `function (el) {
    const cs = getComputedStyle(el);
    const rect = el.getBoundingClientRect();
    let hiddenReason;
    // A node the page has replaced still answers questions, but it is no
    // longer part of the document — clicking it does nothing a user would
    // ever see. Say that, rather than reporting the incidental "opacity:0"
    // a detached node happens to compute to.
    if (el.isConnected === false) hiddenReason = 'detached: the page replaced or removed this element after it was read';
    else if (cs.display === 'none') hiddenReason = 'display:none';
    else if (cs.visibility === 'hidden' || cs.visibility === 'collapse') hiddenReason = 'visibility:' + cs.visibility;
    else if (Number(cs.opacity) === 0) hiddenReason = 'opacity:0';
    else if (rect.width === 0 || rect.height === 0) hiddenReason = 'zero-size';
    else if (el.hidden) hiddenReason = 'hidden attribute';
    else if (typeof el.checkVisibility === 'function' && !el.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })) hiddenReason = 'not rendered';
    if (!hiddenReason) {
        // The element's own styles say it is visible. That is not the same as
        // the user being able to reach it, and the difference needs the page,
        // not the element: something may be painted on top of it, or it may be
        // parked outside the document where no amount of scrolling helps.
        const docRight = rect.right + scrollX;
        const docBottom = rect.bottom + scrollY;
        if (docRight <= 0 || docBottom <= 0) {
            // Negative document coordinates cannot be scrolled to (the classic
            // left:-9999px screen-reader parking spot). Off the RIGHT or BOTTOM
            // is just "further down the page" and stays clickable.
            hiddenReason = 'parked outside the document at (' + Math.round(rect.left + scrollX) + ', ' + Math.round(rect.top + scrollY) + '), where scrolling cannot reach it';
        } else {
            // Hit test the click point — but only when the answer means
            // something. An element below the fold, or scrolled out of its
            // own container, is not under anything: it just needs the
            // scrollIntoView that clicking performs anyway.
            const cx = rect.left + rect.width / 2;
            const cy = rect.top + rect.height / 2;
            const inViewport = cx >= 0 && cy >= 0 && cx <= innerWidth && cy <= innerHeight;
            let clippedByScroller = false;
            for (let p = el.parentElement; p && !clippedByScroller; p = p.parentElement) {
                const ps = getComputedStyle(p);
                if (/(auto|scroll|hidden|clip)/.test(ps.overflow + ps.overflowX + ps.overflowY)) {
                    const pr = p.getBoundingClientRect();
                    if (rect.bottom <= pr.top || rect.top >= pr.bottom || rect.right <= pr.left || rect.left >= pr.right) clippedByScroller = true;
                }
            }
            if (inViewport && !clippedByScroller) {
                const onTop = document.elementFromPoint(cx, cy);
                if (onTop && onTop !== el && !el.contains(onTop) && !onTop.contains(el)) {
                    const who = onTop.tagName.toLowerCase() + (onTop.id ? '#' + onTop.id : onTop.className && typeof onTop.className === 'string' ? '.' + onTop.className.trim().split(/\s+/)[0] : '');
                    hiddenReason = 'covered at its click point by <' + who + '>';
                }
            }
        }
    }
    const tag = el.tagName ? el.tagName.toLowerCase() : '?';
    const editable = tag === 'input' || tag === 'textarea' || el.isContentEditable === true
        || el.getAttribute('contenteditable') === 'true' || el.getAttribute('role') === 'textbox';
    const facts = {
        tag: tag,
        visible: !hiddenReason,
        editable: editable,
    };
    if (hiddenReason) facts.hiddenReason = hiddenReason;
    if (el.id) facts.id = el.id;
    const text = (el.textContent || el.value || el.getAttribute('aria-label') || '').trim();
    if (text) facts.text = text.slice(0, 120);
    if (el.getAttribute && el.getAttribute('href')) facts.href = el.getAttribute('href');
    if (el.getAttribute && el.getAttribute('type')) facts.type = el.getAttribute('type');
    if (el.getAttribute && el.getAttribute('name')) facts.name = el.getAttribute('name');
    if (el.disabled === true) facts.disabled = true;
    if (el.readOnly === true) facts.readOnly = true;
    return facts;
}`
	jsFactsOnThis = `function () { return (${ELEMENT_FACTS_FN})(this); }`
	jsClickProbe  = `(function() {
                        const facts = ${ELEMENT_FACTS_FN};
                        const all = Array.from(document.querySelectorAll(${JSON.stringify(selector)}));
                        if (!all.length) return { matchCount: 0 };
                        const idx = ${index};
                        const el = all[idx];
                        if (!el) return { matchCount: all.length, outOfRange: true };
                        return { matchCount: all.length, matchedIndex: idx, facts: facts(el) };
                    })()`
	jsClickFn = `function () {
                this.scrollIntoView({ behavior: 'instant', block: 'center' });
                this.click();
                return true;
            }`
	jsClickBySelector = `(function() {
                        const el = document.querySelectorAll(${JSON.stringify(selector)})[${matchedIndex ?? 0}];
                        if (!el) return false;
                        el.scrollIntoView({ behavior: 'instant', block: 'center' });
                        el.click();
                        return true;
                    })()`
	jsTypeFacts = `(function() {
                            const el = document.querySelector(${JSON.stringify(selector)});
                            return el ? (${ELEMENT_FACTS_FN})(el) : null;
                        })()`
	jsTypeFocus = `(function() {
                    const el = document.querySelector(${JSON.stringify(selector)});
                    if (!el) return { success: false, error: 'Element not found: ' + ${JSON.stringify(selector)} };
                    el.focus();
                    el.scrollIntoView({ behavior: 'smooth', block: 'center' });
                    const isContentEditable = el.isContentEditable || el.getAttribute('contenteditable') === 'true' || el.getAttribute('role') === 'textbox';
                    const isInput = el.tagName === 'INPUT' || el.tagName === 'TEXTAREA';
                    return { success: true, isContentEditable, isInput };
                })()`
	jsTypeFocusRef = `function () { this.focus(); this.scrollIntoView({ behavior: 'instant', block: 'center' }); return true; }`
	jsTypeWriteRef = `function (text) {
                        const proto = this.tagName === 'TEXTAREA' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
                        const nativeSetter = Object.getOwnPropertyDescriptor(proto, 'value')?.set;
                        if (nativeSetter) nativeSetter.call(this, text);
                        else this.value = text;
                        this.dispatchEvent(new Event('input', { bubbles: true }));
                        this.dispatchEvent(new Event('change', { bubbles: true }));
                        return true;
                    }`
	jsTypeWrite = `(function() {
                        const el = document.querySelector(${JSON.stringify(selector)});
                        if (!el) return { success: false, error: 'Element vanished between the check and the write' };
                        // Use native setter to bypass React's controlled component override
                        const nativeSetter = Object.getOwnPropertyDescriptor(
                            el.tagName === 'TEXTAREA' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype,
                            'value'
                        )?.set;
                        if (nativeSetter) {
                            nativeSetter.call(el, ${JSON.stringify(text)});
                        } else {
                            el.value = ${JSON.stringify(text)};
                        }
                        el.dispatchEvent(new Event('input', { bubbles: true }));
                        el.dispatchEvent(new Event('change', { bubbles: true }));
                        return { success: true };
                    })()`
	jsTypeValueRef = `function () { return this.value !== undefined ? this.value : this.textContent; }`
	jsTypeValue    = `(function() {
                            const el = document.querySelector(${JSON.stringify(selector)});
                            if (!el) return null;
                            return el.value !== undefined ? el.value : el.textContent;
                        })()`
	jsReadArticle = `(function() {
                const Readability = window.Readability;
                if (typeof Readability !== 'function') return null;
                const MARK = 'data-alma-invisible';
                const marked = [];
                for (const el of document.body ? document.body.querySelectorAll('*') : []) {
                    const cs = getComputedStyle(el);
                    if (cs.display === 'none' || cs.visibility === 'hidden' || cs.visibility === 'collapse' || el.hidden) {
                        el.setAttribute(MARK, '1');
                        marked.push(el);
                    }
                }
                const clone = document.cloneNode(true);
                let pruned = 0;
                for (const el of clone.querySelectorAll('[' + MARK + ']')) {
                    el.remove();
                    pruned++;
                }
                for (const el of marked) el.removeAttribute(MARK);
                const reader = new Readability(clone);
                const parsed = reader.parse();
                if (!parsed) return null;
                return { title: parsed.title, content: parsed.content, prunedHiddenNodes: pruned };
            })()`
	jsReadFallback = `(function() {
                    const pick = () => {
                        const selectors = ['main', 'article', '[role="main"]', '.content', '#content', '.post', '.article'];
                        for (const sel of selectors) {
                            const el = document.querySelector(sel);
                            if (el && el.innerHTML.length > 500) return el;
                        }
                        return document.body;
                    };
                    const src = pick();
                    if (!src) return '';
                    const clone = src.cloneNode(true);
                    const live = src.querySelectorAll('*');
                    const copies = clone.querySelectorAll('*');
                    for (let i = live.length - 1; i >= 0; i--) {
                        const cs = getComputedStyle(live[i]);
                        if (cs.display === 'none' || cs.visibility === 'hidden' || cs.visibility === 'collapse' || live[i].hidden) {
                            copies[i] && copies[i].remove();
                        }
                    }
                    return clone.innerHTML;
                })()`
	jsDomProbe = `(function() {
                        const facts = ${ELEMENT_FACTS_FN};
                        const paths = ${JSON.stringify(paths)};
                        const out = {};
                        for (const p of paths) {
                            let el = null;
                            try { el = document.querySelector(p); } catch (e) { continue; }
                            if (!el) continue;
                            const f = facts(el);
                            if (!f.visible) out[p] = f.hiddenReason || 'not visible';
                        }
                        return out;
                    })()`
	jsDomFallback = `(function() {
                    const results = [];
                    const els = document.querySelectorAll('a, button, input, textarea, select, [role="button"], [role="link"], [onclick], [tabindex]');
                    els.forEach((el, i) => {
                        if (i >= 100) return;
                        const rect = el.getBoundingClientRect();
                        if (rect.width === 0 || rect.height === 0) return;
                        const text = (el.textContent || '').trim().substring(0, 60);
                        const tag = el.tagName.toLowerCase();
                        let sel = el.id ? '#' + el.id : (el.getAttribute('aria-label') ? tag + '[aria-label="' + el.getAttribute('aria-label') + '"]' : tag);
                        results.push(sel + (text ? ' "' + text + '"' : ''));
                    });
                    return results.join('\n');
                })()`
)
