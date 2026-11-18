(function () {
    // webSearch.ts googleSerpExtractor, run in the native app's web view
    // (the "scrape" host op). Keep the two in step.
    function collapse(value) {
        return (value == null ? '' : String(value)).replace(/\s+/g, ' ').trim();
    }
    var results = [];
    var seen = new Set();
    function isGoogleInternalUrl(url) {
        try {
            var host = new URL(url).hostname.toLowerCase();
            return host.includes('google.com') || host.includes('google.co.') || host.includes('gstatic.com');
        } catch (e) {
            return false;
        }
    }
    function resultUrl(href) {
        if (!href) return null;
        if (!isGoogleInternalUrl(href)) return href;
        try {
            var parsed = new URL(href);
            if (parsed.pathname === '/url') {
                var target = parsed.searchParams.get('q') || parsed.searchParams.get('url') || '';
                return /^https?:/i.test(target) && !isGoogleInternalUrl(target) ? target : null;
            }
            if (parsed.pathname === '/goto' && parsed.searchParams.get('url')) return href;
        } catch (e) {}
        return null;
    }
    function push(title, url, snippet) {
        if (!title || !url || seen.has(url)) return;
        seen.add(url);
        var r = { title: title, url: url };
        if (snippet) r.snippet = snippet;
        results.push(r);
    }
    document.querySelectorAll('#search .MjjYud').forEach(function (item) {
        var titleEl = item.querySelector('h3');
        var linkEl = item.querySelector('a');
        var descEl = item.querySelector('.VwiC3b');
        if (titleEl && linkEl) push(collapse(titleEl.textContent), resultUrl(linkEl.href), descEl ? collapse(descEl.textContent) : '');
    });
    if (results.length === 0) {
        document.querySelectorAll('div.g').forEach(function (result) {
            if (result.closest('[data-text-ad]') || result.closest('.commercial-unit-desktop-top')) return;
            var titleEl = result.querySelector('h3');
            if (!titleEl) return;
            var anchor = titleEl.closest('a') || result.querySelector('a[href^="http"]');
            if (!anchor) return;
            var descEl = result.querySelector('.VwiC3b, [data-sncf], [data-content-feature]');
            push(collapse(titleEl.textContent), resultUrl(anchor.href), descEl ? collapse(descEl.textContent) : '');
        });
    }
    if (results.length === 0) {
        document.querySelectorAll('h3').forEach(function (h3) {
            var container = h3.closest('div[class]') || h3.parentElement;
            if (!container) return;
            var anchor = h3.closest('a') || container.querySelector('a[href^="http"]');
            if (!anchor) return;
            push(collapse(h3.textContent), resultUrl(anchor.href), '');
        });
    }
    return results;
})()
