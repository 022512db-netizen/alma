package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// c3HoHarness loads a page in Playwright's Chromium with the handoff
// preload and checks that CSS url(), srcset and detached media of the
// tunnel end up as blob: URLs.
const c3HoHarness = `
const { chromium } = require('playwright');
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
(async () => {
  const b = await chromium.launch();
  try {
    const p = await b.newPage();
    const seen = [];
    await p.route('https://alma-e2e.local/**', r => { seen.push(r.request().url()); r.fulfill({ status: 200, contentType: 'image/png', body: png, headers: { 'access-control-allow-origin': '*' } }); });
    await p.route('http://app.test/**', r => r.fulfill({ contentType: 'text/html', body:
      '<html><head><style>.x{background:url("https://alma-e2e.local/api/a.png")}</style></head><body>' +
      '<div id=d style="background-image:url(https://alma-e2e.local/api/b.png)"></div>' +
      '<img id=i srcset="https://alma-e2e.local/api/c.png 1x, https://alma-e2e.local/api/d.png 2x"></body></html>' }));
    await p.addInitScript({ path: process.argv[2] });
    // The renderer's E2E bridge takes over fetch; the preload then sends
    // loopback /api/ through it (to the sentinel host here).
    await p.addInitScript(() => { const f = window.fetch; window.fetch = function (i, o) { return f.call(this, i, o); }; });
    await p.goto('http://app.test/');
    await p.evaluate(() => {
      window.__img = new Image(); window.__img.src = 'https://alma-e2e.local/api/e.png';
      window.__au = new Audio('http://127.0.0.1:23001/api/f.png');
      const e = document.createElement('span'); e.id = 's'; document.body.appendChild(e);
      e.style.backgroundImage = 'url(https://alma-e2e.local/api/g.png)';
    });
    await p.waitForFunction(() => {
      const ok = s => typeof s === 'string' && s.includes('blob:') && !s.includes('alma-e2e.local') && !s.includes('127.0.0.1');
      return ok(document.querySelector('style').textContent) && ok(document.getElementById('d').getAttribute('style')) &&
        ok(document.getElementById('i').getAttribute('srcset')) && ok(window.__img.getAttribute('src')) &&
        ok(window.__au.getAttribute('src')) && ok(document.getElementById('s').getAttribute('style')) &&
        window.__au instanceof HTMLAudioElement;
    }, null, { timeout: 5000 }).catch(async e => {
      console.error(await p.evaluate(() => JSON.stringify([document.querySelector('style').textContent, document.getElementById('d').getAttribute('style'),
        document.getElementById('i').getAttribute('srcset'), window.__img.getAttribute('src'), window.__au.getAttribute('src'), document.getElementById('s').getAttribute('style')])));
      throw e;
    });
    console.log('OK ' + seen.length);
  } finally { await b.close(); }
})().catch(e => { console.error(String(e)); process.exit(1); });
`

func TestC3HandoffPreload(t *testing.T) {
	if os.Getenv("C3_PLAYWRIGHT") == "" {
		t.Skip("set C3_PLAYWRIGHT=1 (needs node + playwright)")
	}
	dir := t.TempDir()
	pre := filepath.Join(dir, "preload.js")
	js := filepath.Join(dir, "harness.js")
	if err := os.WriteFile(pre, []byte(hoPreload+c3HoPreload), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(js, []byte(c3HoHarness), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", js, pre).CombinedOutput()
	if err != nil || !strings.HasPrefix(string(out), "OK") {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// hoIMEHarness: in WebKit and Chromium, the Enter that WebKit sends after
// it ended a composition (keyCode 229, isComposing false) never reaches the
// page's handlers; a plain Enter and a key typed into the composition do.
const hoIMEHarness = `
const pw = require('playwright');
(async () => {
  for (const name of ['webkit', 'chromium']) {
    const b = await pw[name].launch();
    try {
      const p = await b.newPage();
      await p.addInitScript({ path: process.argv[2] });
      await p.route('http://app.test/**', r => r.fulfill({ contentType: 'text/html', body: '<textarea id=t></textarea>' }));
      await p.goto('http://app.test/');
      const got = await p.evaluate(() => {
        const seen = [];
        document.getElementById('t').addEventListener('keydown', e => seen.push(e.key + ':' + e.keyCode));
        const send = (key, code, keyCode, isComposing) => {
          const e = new KeyboardEvent('keydown', { key, code, bubbles: true, cancelable: true, isComposing });
          Object.defineProperty(e, 'keyCode', { get: () => keyCode });
          document.getElementById('t').dispatchEvent(e);
        };
        send('Enter', 'Enter', 229, false); // WebKit: the Return that picks a candidate
        send('Escape', 'Escape', 229, false);
        send('n', 'KeyN', 229, true); // typed into the composition
        send('Enter', 'Enter', 13, false); // Send
        return seen.join(',');
      });
      if (got !== 'n:229,Enter:13') throw new Error(name + ': ' + got);
    } finally { await b.close(); }
  }
  console.log('OK');
})().catch(e => { console.error(String(e)); process.exit(1); });
`

func TestHoIMEPreload(t *testing.T) {
	if os.Getenv("C3_PLAYWRIGHT") == "" {
		t.Skip("set C3_PLAYWRIGHT=1 (needs node + playwright)")
	}
	dir := t.TempDir()
	pre := filepath.Join(dir, "preload.js")
	js := filepath.Join(dir, "harness.js")
	if err := os.WriteFile(pre, []byte(hoPreload+c3HoPreload+hoIMEPreload), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(js, []byte(hoIMEHarness), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", js, pre).CombinedOutput()
	if err != nil || !strings.HasPrefix(string(out), "OK") {
		t.Fatalf("%v\n%s", err, out)
	}
}
