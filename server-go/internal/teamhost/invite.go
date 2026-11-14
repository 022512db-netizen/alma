package teamhost

import "strings"

// invitePage is host.ts invitePage(), byte for byte.
func invitePage(teamName string) string {
	if teamName == "" {
		teamName = "a team"
	}
	team := escapeHTML(teamName)
	return invitePage0 + team + invitePage1 + team + invitePage2
}

// escapeHTML is host.ts escapeHtml.
var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

func escapeHTML(s string) string { return htmlEscaper.Replace(s) }

const invitePage0 = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Join `

const invitePage1 = ` on Alma</title>
<style>
  :root { color-scheme: light dark; --fg: #1a1a1a; --muted: #737373; --line: #e5e5e5; --bg: #fff; --btn: #1a1a1a; --btn-fg: #fff; }
  @media (prefers-color-scheme: dark) { :root { --fg: #ececec; --muted: #8a8a8a; --line: #2a2a2a; --bg: #111; --btn: #ececec; --btn-fg: #111; } }
  * { box-sizing: border-box; }
  body { margin: 0; background: var(--bg); color: var(--fg); font: 15px/1.5 -apple-system, BlinkMacSystemFont, "Segoe UI", Helvetica, Arial, sans-serif; }
  main { max-width: 440px; margin: 0 auto; padding: 96px 24px 64px; }
  h1 { font-size: 22px; font-weight: 600; margin: 0 0 8px; letter-spacing: -0.01em; }
  p { margin: 0 0 20px; color: var(--muted); }
  code { display: block; padding: 10px 12px; border: 1px solid var(--line); border-radius: 8px; font: 12px/1.6 ui-monospace, SFMono-Regular, Menlo, monospace; word-break: break-all; color: var(--fg); }
  .actions { display: flex; align-items: center; gap: 14px; margin-top: 14px; }
  .open { display: inline-block; padding: 9px 14px; border-radius: 8px; background: var(--btn); color: var(--btn-fg); font-weight: 500; text-decoration: none; }
  button { padding: 0; border: 0; background: none; color: var(--muted); font: inherit; cursor: pointer; text-decoration: underline; text-underline-offset: 3px; }
  button:hover { color: var(--fg); }
  button:disabled { opacity: .6; cursor: default; text-decoration: none; }
  ol { margin: 28px 0 0; padding-left: 20px; color: var(--muted); }
  li { margin: 4px 0; }
  a { color: var(--fg); }
  .missing { display: none; }
</style>
</head>
<body>
<main>
  <h1>You’re invited to `

const invitePage2 = `</h1>
  <p>This is an invite to an Alma team. Open it in Alma and you are in.</p>
  <code id="link"></code>
  <div class="actions" id="actions">
    <a class="open" id="open" href="#">Open in Alma</a>
    <button id="copy" type="button">Copy invite link</button>
  </div>
  <p class="missing" id="missing">This link has no invite code — ask the organizer for a fresh one.</p>
  <ol>
    <li>Don’t have Alma? <a href="https://alma.now" rel="noopener">Get it at alma.now</a>, then open this page again.</li>
    <li>If nothing opens, copy the link and paste it under <strong>Team → Join a team</strong> in Alma.</li>
  </ol>
</main>
<script>
  (function () {
    var link = location.href;
    var code = location.hash.slice(1);
    var el = document.getElementById('link');
    var btn = document.getElementById('copy');
    if (!code) {
      el.style.display = 'none';
      document.getElementById('actions').style.display = 'none';
      document.getElementById('missing').style.display = 'block';
      return;
    }
    el.textContent = link;
    document.getElementById('open').href = 'alma://team/join?link=' + encodeURIComponent(link);
    btn.addEventListener('click', function () {
      var done = function () { btn.textContent = 'Copied'; btn.disabled = true; setTimeout(function () { btn.textContent = 'Copy invite link'; btn.disabled = false; }, 1600); };
      if (navigator.clipboard) navigator.clipboard.writeText(link).then(done, function () { selectLink(); });
      else selectLink();
    });
    function selectLink() { var r = document.createRange(); r.selectNodeContents(el); var s = getSelection(); s.removeAllRanges(); s.addRange(r); }
  })();
</script>
</body>
</html>`
