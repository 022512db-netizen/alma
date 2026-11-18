import { readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { MAIN_CONTENT_HTML_SCRIPT, READ_DOM_SCRIPT } from './nativeIabBrowser';

// The Go turn runs BrowserRead and BrowserReadDom itself in the native app's
// server (server-go/internal/turns/native_browser.go) with a copy of these
// page scripts. UPDATE_BROWSER_SCRIPTS=1 rewrites it.
const file = path.join(__dirname, '../../server-go/internal/turns/browser_scripts.json');

describe('Browser page scripts (Go copy)', () => {
    it('matches the Go copy', () => {
        const want = JSON.stringify({ mainContent: MAIN_CONTENT_HTML_SCRIPT, readDom: READ_DOM_SCRIPT }, null, 1) + '\n';
        if (process.env.UPDATE_BROWSER_SCRIPTS === '1') writeFileSync(file, want);
        expect(readFileSync(file, 'utf8')).toBe(want);
    });
});
