// The PAC helpers live in the global scope, where the script is run (an
// indirect eval), so its FindProxyForURL sees them on every macOS.
ObjC.import('Foundation');
var Host = $.NSClassFromString('NSHost');
function ipv4(list) {
	if (!list || list.isNil()) return null;
	for (var i = 0; i < list.count; i++) {
		var a = ObjC.unwrap(list.objectAtIndex(i));
		if (/^\d+\.\d+\.\d+\.\d+$/.test(a) && a.indexOf('127.') !== 0) return a;
	}
	for (var j = 0; j < list.count; j++) {
		var b = ObjC.unwrap(list.objectAtIndex(j));
		if (/^\d+\.\d+\.\d+\.\d+$/.test(b)) return b;
	}
	return null;
}
function dnsResolve(host) {
	if (/^\d+\.\d+\.\d+\.\d+$/.test(host)) return host;
	var h = Host.hostWithName(host);
	return h && !h.isNil() ? ipv4(h.addresses) : null;
}
function myIpAddress() { return ipv4(Host.currentHost.addresses) || '127.0.0.1'; }
function isPlainHostName(host) { return host.indexOf('.') < 0; }
function dnsDomainIs(host, domain) { return host.length >= domain.length && host.substring(host.length - domain.length) === domain; }
function localHostOrDomainIs(host, hostdom) { return host === hostdom || hostdom.lastIndexOf(host + '.', 0) === 0; }
function isResolvable(host) { return !!dnsResolve(host); }
function dnsDomainLevels(host) { return host.split('.').length - 1; }
function convert_addr(ip) { var b = ip.split('.'); return ((b[0] & 0xff) << 24) | ((b[1] & 0xff) << 16) | ((b[2] & 0xff) << 8) | (b[3] & 0xff); }
function isInNet(host, pattern, mask) {
	var ip = dnsResolve(host);
	if (!ip) return false;
	var m = convert_addr(mask);
	return (convert_addr(ip) & m) === (convert_addr(pattern) & m);
}
function shExpMatch(str, sh) {
	var re = new RegExp('^' + String(sh).replace(/[.+^${}()|[\]\\]/g, '\\$&').replace(/\*/g, '.*').replace(/\?/g, '.') + '$');
	return re.test(str);
}
var DAYS = ['SUN', 'MON', 'TUE', 'WED', 'THU', 'FRI', 'SAT'];
var MONTHS = ['JAN', 'FEB', 'MAR', 'APR', 'MAY', 'JUN', 'JUL', 'AUG', 'SEP', 'OCT', 'NOV', 'DEC'];
function gmtArgs(args) {
	var a = Array.prototype.slice.call(args);
	var gmt = a.length && a[a.length - 1] === 'GMT';
	if (gmt) a.pop();
	return { a: a, d: new Date(), gmt: gmt };
}
function inRange(v, lo, hi) { return lo <= hi ? v >= lo && v <= hi : v >= lo || v <= hi; }
function weekdayRange() {
	var g = gmtArgs(arguments);
	var day = g.gmt ? g.d.getUTCDay() : g.d.getDay();
	var lo = DAYS.indexOf(g.a[0]), hi = g.a.length > 1 ? DAYS.indexOf(g.a[1]) : lo;
	return lo >= 0 && hi >= 0 && inRange(day, lo, hi);
}
function timeRange() {
	var g = gmtArgs(arguments), a = g.a.map(Number);
	var h = g.gmt ? g.d.getUTCHours() : g.d.getHours();
	var m = g.gmt ? g.d.getUTCMinutes() : g.d.getMinutes();
	var s = g.gmt ? g.d.getUTCSeconds() : g.d.getSeconds();
	if (a.length === 1) return h === a[0];
	if (a.length === 2) return a[0] <= a[1] ? h >= a[0] && h < a[1] : h >= a[0] || h < a[1];
	var now = h * 3600 + m * 60 + s;
	if (a.length === 4) return inRange(now, a[0] * 3600 + a[1] * 60, a[2] * 3600 + a[3] * 60);
	if (a.length === 6) return inRange(now, a[0] * 3600 + a[1] * 60 + a[2], a[3] * 3600 + a[4] * 60 + a[5]);
	return false;
}
function dateRange() {
	var g = gmtArgs(arguments), a = g.a;
	var day = g.gmt ? g.d.getUTCDate() : g.d.getDate();
	var mon = g.gmt ? g.d.getUTCMonth() : g.d.getMonth();
	var year = g.gmt ? g.d.getUTCFullYear() : g.d.getFullYear();
	function val(x) {
		if (typeof x === 'string' && MONTHS.indexOf(x) >= 0) return { k: 'm', v: MONTHS.indexOf(x) };
		var n = Number(x);
		return n > 31 ? { k: 'y', v: n } : { k: 'd', v: n };
	}
	var v = a.map(val);
	function cur(k) { return k === 'm' ? mon : k === 'y' ? year : day; }
	if (v.length === 1) return cur(v[0].k) === v[0].v;
	if (v.length === 2) return inRange(cur(v[0].k), v[0].v, v[1].v);
	return true;
}

function run(argv) {
	var src = $.NSString.stringWithContentsOfFileEncodingError(argv[0], $.NSUTF8StringEncoding, null);
	if (!src || src.isNil()) throw new Error('no PAC script');
	var targets = JSON.parse(argv[1]);
	(0, eval)(String(ObjC.unwrap(src)));
	return JSON.stringify(targets.map(function (t) {
		try { return String(FindProxyForURL(t[0], t[1])); } catch (e) { return ''; }
	}));
}
