// Generates internal/jsurl/testdata/fixtures.json: Node's answers for the
// URL cases the Go port models. Run with domino's lib/URL.js beside it.
const DURL = require('./URL.js');
const bases = ['https://html.duckduckgo.com/html/?q=go', 'https://www.bing.com/search?q=a%20b', 'http://example.com',
  'http://example.com/a/b/c?x=1#f', 'https://h.test/dir/', 'about:blank', '/', 'https://user:pw@h.test:8080/p'];
const rels = ['', '#top', '?q=2', '/abs', 'rel', './rel', '../up', '../../../x', '/a/./b/../c', '//other.test/p',
  '//other.test', 'https://x.test', 'https://x.test/a/../b', 'javascript:void(0)', 'mailto:a@b.c', '  /trim  ',
  '/l/?uddg=https%3A%2F%2Fexample.org%2Fpage&rut=1', 'a/b/..', '.', '..', '/..', '/.', 'x#a\nb', 'p?x#y', 'http:rel',
  '//u:p@h:99/z', '//h:abc/z', 'a:b:c', '/%2e%2e/x', 'tel:+1', 'https://x.test?y', '///triple', 'g;x=1/../y'];
const resolve = [];
for (const b of bases) for (const r of rels) resolve.push({ base: b, rel: r, out: new DURL(b).resolve(r) });
const urls = ['https://Example.COM/A b?x=1 2#f g', 'https://example.com', 'http://example.com:80/', 'https://example.com:443',
  'http://example.com:8080/x', 'http://example.com:0080/', 'https://example.com:99999', 'https://example.com:12a',
  'https://ex ample.com/', 'HTTPS://www.Example.com/path', 'https://www.example.com.', 'http:\\\\example.com\\a\\b',
  'https:example.com/x', 'https:///x/y', '  https://e.com/  ', 'https://e.com/\ta\nb', 'https://e.com/a"<>`{}',
  "https://e.com/?q='\"<>`{}", 'https://e.com/#a"<>`{}', 'https://e.com/中文?中=文#中', 'https://192.168.1.1/x',
  'https://1.2.3/x', 'https://0x7f.1/', 'https://e_x.com/', 'https://e.com/?', 'https://e.com/#', 'https://e.com/a/./b',
  'https://e.com/a/../b', 'https://u@e.com/', 'https://[::1]/', 'https://xn--fiq228c.com/', 'https://e%41.com/',
  'https://例子.com/', 'mailto:x@y.z', 'javascript:void(0)', 'ftp://e.com/', 'file:///etc', 'not a url', '/relative',
  'https://', 'https://e.com:/x', 'https://e.com/a%2fb%zz', 'https://duckduckgo.com/l/?uddg=https%3A%2F%2Fa.test%2Fp%3Fx%3D1&rut=abc',
  'https://www.bing.com/ck/a?!&&p=abc&u=a1aHR0cHM6Ly9leGFtcGxlLm9yZy9wYWdl&ntb=1', 'https://e.com/?a=1&a=2&b=x+y&c=%E4%B8%AD&d=%ZZ&=e&f',
  'https://e.com/?u=%FF%FE', 'https://e.com/x^y', 'https://e.com/x|y', 'https://e.com/?x^y|z#^|'];
const parse = urls.map(input => {
  try {
    const u = new URL(input);
    const get = {};
    for (const k of ['uddg', 'u', 'a', 'b', 'c', 'd', '', 'f', 'q', 'x', '中']) { const v = u.searchParams.get(k); if (v !== null) get[k] = v; }
    return { input, ok: true, href: u.href, protocol: u.protocol, hostname: u.hostname, port: u.port, pathname: u.pathname, search: u.search, get };
  } catch { return { input, ok: false }; }
});
const dec = ['plain', 'a%20b', '%E4%B8%AD', '%', '%2', '%zz', '%FF', '%ED%A0%80', 'https%3A%2F%2Fx.test%2F%3Fa%3D1', '100%'].map(s => {
  try { return { s, ok: true, out: decodeURIComponent(s) }; } catch { return { s, ok: false }; }
});
const b64 = ['aHR0cHM6Ly9leGFtcGxlLm9yZy9wYWdl', 'aHR0cHM6Ly9leGFtcGxlLm9yZy8_cT0x', 'aHR0cHM6Ly_kuK3mlocuY29t', '5Lit5paH', 'YQ', 'YWI', 'YWJj'].map(s => ({ s, out: Buffer.from(s, 'base64url').toString('utf8') }));
process.stdout.write(JSON.stringify({ resolve, parse, decodeURIComponent: dec, base64url: b64 }, null, 1) + '\n');
