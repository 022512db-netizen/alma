// Google Drive through the signed-in drive.google.com tab: the page's own
// session (SAPISIDHASH) and API key, so no OAuth app and no token to store.
// One expression (iab eval takes an expression): alma iab eval "$(cat scripts/drive.js)('ls')"
(async function drive(cmd, arg, opt) {
    opt = opt || {};
    if (location.hostname !== 'drive.google.com') {
        return 'Open https://drive.google.com in this tab first (alma iab goto https://drive.google.com/drive/my-drive).';
    }
    const sapisid = (document.cookie.match(/(?:^|; )SAPISID=([^;]+)/) || [])[1];
    if (!sapisid) return 'Not signed in to Google in this browser: ask the user to sign in at drive.google.com.';
    const authUser = (location.pathname.match(/\/u\/(\d+)\//) || [])[1] || '0';
    const headers = async () => {
        const ts = Math.floor(Date.now() / 1000);
        const d = await crypto.subtle.digest('SHA-1', new TextEncoder().encode(ts + ' ' + sapisid + ' https://drive.google.com'));
        const hex = [...new Uint8Array(d)].map((b) => b.toString(16).padStart(2, '0')).join('');
        return { Authorization: 'SAPISIDHASH ' + ts + '_' + hex, 'X-Goog-AuthUser': authUser };
    };
    const base = 'https://clients6.google.com/drive/v3/';
    const call = async (key, path, params) => {
        const u = new URL(base + path);
        for (const [k, v] of Object.entries(params || {})) if (v !== undefined && v !== '') u.searchParams.set(k, v);
        u.searchParams.set('key', key);
        const r = await fetch(u, { headers: await headers(), credentials: 'include' });
        return { ok: r.ok, status: r.status, body: await r.json().catch(() => ({})) };
    };
    // The page carries several API keys; only some may call the Drive API.
    let key = window.__almaDriveKey;
    if (!key) {
        const keys = [...new Set(document.documentElement.innerHTML.match(/AIza[0-9A-Za-z_-]{35}/g) || [])];
        for (const k of keys) {
            if ((await call(k, 'about', { fields: 'user' })).ok) { key = k; break; }
        }
        if (!key) return 'Drive did not accept any of the page\'s keys: reload drive.google.com and try again.';
        window.__almaDriveKey = key;
    }
    const FILE = 'id,name,mimeType,size,modifiedTime,parents,webViewLink,trashed,resourceKey';
    const FIELDS = 'nextPageToken,files(' + FILE + ')';
    const all = { supportsAllDrives: true, includeItemsFromAllDrives: true };
    const esc = (s) => String(s).replace(/\\/g, '\\\\').replace(/'/g, "\\'");
    const list = async (q, orderBy) => {
        const r = await call(key, 'files', { ...all, q, orderBy, pageSize: opt.limit || 100, pageToken: opt.page, fields: FIELDS, corpora: 'allDrives' });
        if (!r.ok) return 'Drive error ' + r.status + ': ' + JSON.stringify(r.body.error || r.body).slice(0, 300);
        return { files: (r.body.files || []).map(row), next: r.body.nextPageToken };
    };
    const row = (f) => ({ id: f.id, name: f.name, type: f.mimeType.replace('application/vnd.google-apps.', 'google-'), size: f.size ? +f.size : undefined, modified: f.modifiedTime, parents: f.parents, link: f.webViewLink });
    // Where a file's bytes come from, for `alma iab download <url> --out <path>`.
    const download = (f, format) => {
        const m = f.mimeType;
        const g = { 'application/vnd.google-apps.document': ['document', format || 'md'], 'application/vnd.google-apps.spreadsheet': ['spreadsheets', format || 'xlsx'], 'application/vnd.google-apps.presentation': ['presentation', format || 'pptx'], 'application/vnd.google-apps.drawing': ['drawings', format || 'png'] }[m];
        if (g) return g[0] === 'drawings' ? 'https://docs.google.com/drawings/d/' + f.id + '/export/' + g[1] : 'https://docs.google.com/' + g[0] + '/d/' + f.id + '/export?format=' + g[1];
        if (m.startsWith('application/vnd.google-apps.')) return null; // folders, forms, shortcuts: nothing to download
        return 'https://drive.usercontent.google.com/download?id=' + f.id + '&export=download&confirm=t&authuser=' + authUser + (f.resourceKey ? '&resourcekey=' + f.resourceKey : '');
    };
    switch (cmd) {
        case 'ls': {
            const id = arg || 'root';
            return list("'" + esc(id) + "' in parents and trashed = false", 'folder,name');
        }
        case 'search': // matches names and the text inside documents and PDFs
            return list("fullText contains '" + esc(arg) + "' and trashed = false" + (opt.type ? " and mimeType = '" + esc(opt.type) + "'" : ''));
        case 'name':
            return list("name contains '" + esc(arg) + "' and trashed = false", 'modifiedTime desc');
        case 'recent':
            return list('trashed = false', 'recency desc');
        case 'q': // a raw Drive query, e.g. "modifiedTime > '2026-11-01T00:00:00' and mimeType = 'application/pdf'"
            return list(arg, opt.orderBy);
        case 'info':
        case 'url': {
            const r = await call(key, 'files/' + encodeURIComponent(arg), { ...all, fields: FILE + ',shortcutDetails' });
            if (!r.ok) return 'Drive error ' + r.status + ': ' + JSON.stringify(r.body.error || r.body).slice(0, 300);
            let f = r.body;
            if (f.shortcutDetails) return drive(cmd, f.shortcutDetails.targetId, opt);
            return { ...row(f), download: download(f, opt.format) };
        }
        case 'changes': { // incremental sync: no token → a start token; a token → what changed since, and the next token
            if (!arg) {
                const r = await call(key, 'changes/startPageToken', all);
                return r.ok ? { token: r.body.startPageToken } : 'Drive error ' + r.status;
            }
            const out = [];
            let token = arg;
            for (;;) {
                const r = await call(key, 'changes', { ...all, pageToken: token, pageSize: 1000, fields: 'nextPageToken,newStartPageToken,changes(fileId,removed,file(' + FILE + '))' });
                if (!r.ok) return 'Drive error ' + r.status + ': ' + JSON.stringify(r.body.error || r.body).slice(0, 300);
                for (const c of r.body.changes || []) out.push(c.removed || !c.file ? { id: c.fileId, removed: true } : { ...row(c.file), removed: c.file.trashed || undefined });
                if (r.body.newStartPageToken) return { changes: out, token: r.body.newStartPageToken };
                token = r.body.nextPageToken;
            }
        }
        default:
            return 'Commands: ls [folderId], search <text>, name <text>, recent, q <query>, info <id>, url <id> [{format}], changes [token]';
    }
})
