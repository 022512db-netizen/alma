#!/bin/sh
# Regenerate server-go/contract/ROUTES.md: every HTTP route and WebSocket
# endpoint the Node server registers, with the contract tests covering it.
#
#   sh server-go/scripts/routes.sh            # write ROUTES.md
#   sh server-go/scripts/routes.sh --check    # exit 1 if ROUTES.md is stale
#
# Sources scanned (non-test .ts under electron/):
#   - HTTP: `app.get|post|put|delete|patch|all(` and `this.app.…(` calls
#     whose first argument is a string, template literal, array of strings
#     or a constant (resolved from `const NAME = '…'` in electron/ and
#     src/); path-scoped `app.use('/path', …)` mounts appear as method USE.
#     electron/team/host.ts is the Team host's own server (another port):
#     its rows are in group team-host.
#   - WebSocket: `path === '/ws/…'`, `path.startsWith('/ws/…')`,
#     `pathname === '/ws/…'` (and the same against a constant) in the
#     connection/upgrade handlers. A startsWith match is listed as
#     /ws/prefix/:rest.
#
# Coverage: a contract test declares each route it exercises with a comment
# in its body:
#     // route: GET /api/threads/:id
#     // route: WS /ws/threads
# (method + path exactly as in the table). The covered-by column lists the
# Test functions containing such comments. Unknown routes in comments are
# reported on stderr (a typo, or a route that left the server).
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
out=$repo/server-go/contract/ROUTES.md
check=0
[ "${1:-}" = --check ] && check=1
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT

cd "$repo"
find electron -name '*.ts' ! -name '*.test.ts' ! -name '*.d.ts' ! -path '*/__tests__/*' | LC_ALL=C sort >"$tmp.files"
find electron src -name '*.ts' ! -name '*.test.ts' | LC_ALL=C sort >"$tmp.consts"
ls server-go/contract/*_test.go 2>/dev/null >"$tmp.tests" || true

perl -e '
use strict; use warnings;
my ($filesList, $constList, $testList) = @ARGV;
sub slurp { my $f = shift; open(my $h, "<", $f) or die "$f: $!"; local $/; my $s = <$h>; close $h; return $s; }
sub lines { my $f = shift; open(my $h, "<", $f) or die; my @l = map { chomp; $_ } <$h>; close $h; return @l; }

# Constants: const NAME = "…" / `…` (no interpolation).
my (%const, %constArr);
for my $f (lines($constList)) {
    my $s = slurp($f);
    while ($s =~ /\bconst\s+([A-Z][A-Z0-9_]*)\s*(?::\s*string\s*)?=\s*([\x27"`])([^\x27"`\$\n]*)\2/g) {
        $const{$1} //= $3;
    }
    # Array constants: const NAME = [ "…", … ].
    while ($s =~ /\bconst\s+([A-Z][A-Z0-9_]*)\s*(?::[^=]*)?=\s*\[([^\]]*)\]/g) {
        my ($n, $in) = ($1, $2); my @p;
        while ($in =~ /([\x27"])([^\x27"]*)\1/g) { push @p, $2; }
        $constArr{$n} //= \@p if @p;
    }
}
sub resolveTpl {
    my $p = shift;
    $p =~ s/\$\{([A-Za-z_][A-Za-z0-9_]*)\}/exists $const{$1} ? $const{$1} : ":$1"/ge;
    $p =~ s/\$\{[^}]*\}/:expr/g;
    return $p;
}
# Parse the first argument of a call starting at $s (text after "(").
sub firstArg {
    my $s = shift;
    $s =~ s/^\s+//;
    if ($s =~ /^([\x27"])((?:\\.|(?!\1).)*)\1/s) { return ([$2], 1); }
    if ($s =~ /^`([^`]*)`/s) { return ([resolveTpl($1)], 1); }
    if ($s =~ /^\[([^\]]*)\]/s) {
        my $in = $1; my @p;
        while ($in =~ /([\x27"`])([^\x27"`]*)\1/g) { push @p, resolveTpl($2); }
        return (\@p, 1) if @p;
        return ([], 0);
    }
    if ($s =~ /^([A-Z][A-Z0-9_]*)\b/) {
        return ([$const{$1}], 1) if exists $const{$1};
        return ($constArr{$1}, 1) if exists $constArr{$1};
        return (["<$1>"], 1);
    }
    return ([], 0);
}

my @routes; my %seen;
sub add {
    my ($m, $p, $file, $line) = @_;
    my $key = "$m $p";
    if ($seen{$key}) { $seen{$key}{dups}++; return; }
    my $r = { method => $m, path => $p, src => "$file:$line", dups => 0 };
    $seen{$key} = $r; push @routes, $r;
}
sub groupOf {
    my ($p, $file) = @_;
    return "team-host" if $file =~ m{electron/team/host\.ts};
    return "ws" if $p =~ m{^/ws/};
    my @seg = grep { length } split m{/}, $p;
    return "root" unless @seg;
    return "catch-all" if $p eq "/api/*";
    return $seg[0] eq "api" ? ($seg[1] // "api") : $seg[0];
}

for my $f (lines($filesList)) {
    my $s = slurp($f);
    # HTTP verbs.
    while ($s =~ /(?<![A-Za-z0-9_])(?:this\.)?(?:app|router|expressApp)\.(get|post|put|delete|patch|all|use)\(/g) {
        my ($verb, $pos) = (uc $1, pos($s));
        my $line = 1 + (substr($s, 0, $pos) =~ tr/\n//);
        my ($paths, $ok) = firstArg(substr($s, $pos, 2000));
        next unless $ok;
        for my $p (@$paths) {
            next unless defined $p && $p =~ m{^[/<]};
            $p =~ s{\{\*path\}$}{*}; # express 5 catch-all
            add($verb, $p, $f, $line);
        }
    }
    # WebSockets.
    while ($s =~ /\b(?:path|pathname|url\.pathname)\s*(===|\.startsWith\()\s*(?:([\x27"`])(\/ws\/[^\x27"`]*)\2|([A-Z][A-Z0-9_]*))/g) {
        my ($op, $lit, $cn, $pos) = ($1, $3, $4, pos($s));
        my $p = defined $lit ? $lit : $const{$cn};
        next unless defined $p && $p =~ m{^/ws/};
        my $line = 1 + (substr($s, 0, $pos) =~ tr/\n//);
        if ($op ne "===") { $p =~ s{/?$}{/:rest}; }
        add("WS", $p, $f, $line);
    }
    # A prefix constant matched with startsWith on a URL (herdr-remote).
    while ($s =~ /url\.pathname\.startsWith\(([A-Z][A-Z0-9_]*)\)/g) {
        my ($cn, $pos) = ($1, pos($s));
        next unless exists $const{$cn};
        my $line = 1 + (substr($s, 0, $pos) =~ tr/\n//);
        (my $p = $const{$cn}) =~ s{/?$}{/:rest};
        add("WS", $p, $f, $line);
    }
}

# A path-scoped middleware (USE) on a path that has its own routes is not
# an endpoint of its own.
my %hasRoute = map { $_->{path} => 1 } grep { $_->{method} ne "USE" && $_->{method} ne "WS" } @routes;
@routes = grep { $_->{method} ne "USE" || !$hasRoute{$_->{path}} } @routes;
# The private bridge of the Go server into Node (/__alma_go/*, behind a
# per-launch secret) is not part of the API.
@routes = grep { $_->{path} !~ m{^/__alma_go/} } @routes;
%seen = map { ("$_->{method} $_->{path}" => $_) } @routes;

# Coverage from // route: comments.
my %cov; my @unknown;
for my $tf (lines($testList)) {
    my $func = "";
    my $n = 0;
    for my $l (split /\n/, slurp($tf)) {
        $n++;
        $func = $1 if $l =~ /^func\s+(Test\w+)/;
        if ($l =~ m{^\s*//\s*route:\s*([A-Z]+)\s+(/\S*)\s*$}) {
            my $key = "$1 $2";
            if (!$seen{$key}) { push @unknown, "$tf:$n: $key"; next; }
            $cov{$key}{$func || "?"} = 1;
        }
    }
}
print STDERR "routes.sh: unknown route in comment: $_\n" for @unknown;

my $order = sub { my $r = shift; ($r->{method} eq "WS" ? "1" : "0") . groupOf($r->{path}, $r->{src}) . " " . $r->{path} . " " . $r->{method} };
@routes = sort { $order->($a) cmp $order->($b) } @routes;
my ($total, $covered, %gt, %gc) = (0, 0);
for my $r (@routes) {
    my $g = groupOf($r->{path}, $r->{src});
    $total++; $gt{$g}++;
    if ($cov{"$r->{method} $r->{path}"}) { $covered++; $gc{$g}++; }
}
my $http = grep { $_->{method} ne "WS" } @routes;
my $ws = $total - $http;
print "# Node server route inventory\n\n";
print "Generated by `server-go/scripts/routes.sh` from electron/**/*.ts — do not edit by hand.\n";
print "Covered-by lists the contract tests (server-go/contract) that declare the route with a\n";
print "`// route: METHOD /path` comment. Regenerate after adding tests or routes.\n\n";
printf "**%d routes (%d HTTP, %d WebSocket), %d covered (%.0f%%).**\n\n", $total, $http, $ws, $covered, $total ? 100 * $covered / $total : 0;
print "| group | routes | covered |\n|---|---:|---:|\n";
for my $g (sort keys %gt) { printf "| %s | %d | %d |\n", $g, $gt{$g}, $gc{$g} // 0; }
print "\n| method | path | group | source | covered-by |\n|---|---|---|---|---|\n";
for my $r (@routes) {
    my $g = groupOf($r->{path}, $r->{src});
    my $c = join(", ", sort keys %{ $cov{"$r->{method} $r->{path}"} // {} });
    my $src = $r->{src} . ($r->{dups} ? " (+$r->{dups})" : "");
    (my $p = $r->{path}) =~ s/\|/\\|/g;
    print "| $r->{method} | `$p` | $g | $src | $c |\n";
}
# Routes that stay in Node by design: they call into code the JS plugin host
# runs, forward to a live Electron BrowserWindow (B98), run JS chat runtime code (B96),
# or answer a live bot bridge in-memory state (B95).
my @bound = (
    ["GET", "/api/plugins/ui-host", "returns the host\x27s live UI state (status bar items, webviews) that plugin code keeps"],
    ["POST", "/api/plugins/respond", "resolves a pending input box/quick pick promise inside a running plugin"],
    ["GET", "/api/plugins/commands", "lists the commands activated plugins registered at runtime"],
    ["POST", "/api/plugins/execute-command", "runs a registered command handler in the plugin host"],
    ["POST", "/api/plugins/progress/cancel", "cancels a withProgress token held by plugin code"],
    ["POST", "/api/plugins/statusbar/execute", "runs a status bar item\x27s command in the plugin host"],
    ["GET", "/api/pip/frame", "reads the PiP stack\x27s BrowserWindow frame (pipStack)"],
    ["GET", "/api/pip/state", "reads the state of the PiP BrowserWindows Node owns"],
    ["POST", "/api/pip/present", "shows a PiP BrowserWindow"],
    ["POST", "/api/pip/invalidate", "repaints a PiP BrowserWindow"],
    ["POST", "/api/pip/hide", "hides a PiP BrowserWindow"],
    ["POST", "/api/pip/computer-use-activity", "drives the computer-use PiP BrowserWindow"],
    ["POST", "/api/pip/move", "moves a PiP BrowserWindow"],
    ["POST", "/api/iab/pip/:action", "opens/closes the preview PiP BrowserWindow around a bound webview"],
    ["GET", "/iab-rtc-bridge", "the page Node\x27s hidden bridge BrowserWindow loads, with its per-run token, for Node\x27s /ws/iab-rtc-bridge"],
    ["POST", "/api/iab/clipboard", "reads and writes the Electron clipboard"],
    ["POST", "/api/iab/fetch", "fetches in the native app\x27s hidden web views (the scrape host op), else over HTTP"],
    ["GET", "/api/plugin-themes", "lists the themes activated plugins contributed to the JS theme registry (B96)"],
    ["GET", "/api/plugin-themes/:id", "reads one theme from that runtime registry (B96)"],
    ["POST", "/api/plugin-themes/:id/apply", "applies a registry theme to every Electron window through IPC (B96)"],
    ["POST", "/api/plugin-themes/clear", "clears the applied plugin theme in every Electron window through IPC (B96)"],
    ["GET", "/api/plugin-sign-in/prompts", "lists sign-in prompts a running plugin is awaiting (promise resolvers in remoteSignIn.ts) (B96)"],
    ["POST", "/api/plugin-sign-in/prompts/:id/complete", "resolves a running plugin\x27s pending sign-in promise (B96)"],
    ["POST", "/api/plugin-sign-in/prompts/:id/cancel", "rejects a running plugin\x27s pending sign-in promise (B96)"],
    ["GET", "/api/tools/list", "lists the JS tool objects (built-ins, MCP, plugin and skill tools) the chat runtime builds (B96)"],
    ["POST", "/api/tools/invoke", "runs a JS tool\x27s execute() with its hooks and PTC session (B96)"],
    ["GET", "/api/feishu/status", "answers the live Feishu/Lark bridge\x27s getStatus (event consumer, health checks) (B95); Go\x27s own when the bot runs in Go (G21a)"],
    ["GET", "/api/weixin/status", "answers the live WeChat bridge\x27s getStatus (getupdates loop, login) (B95)"],
);
print "\n## Runtime-bound routes\n\n";
print "These stay in Node: they execute plugin or tool code, read state that only the JS plugin host, the chat runtime or a live bot bridge holds,\n";
print "or forward to a live Electron BrowserWindow (PiP windows, the in-app browser\x27s helper windows, the clipboard).\n";
print "Plugin management (install, uninstall, enable/disable, settings, permissions, updates, refresh) is in Go (B94).\n\n";
print "| method | path | why |\n|---|---|---|\n";
print "| $_->[0] | `$_->[1]` | $_->[2] |\n" for @bound;
' "$tmp.files" "$tmp.consts" "$tmp.tests" >"$tmp"
rm -f "$tmp.files" "$tmp.consts" "$tmp.tests"

if [ $check = 1 ]; then
	if ! cmp -s "$tmp" "$out"; then
		echo "ROUTES.md is stale: run sh server-go/scripts/routes.sh"
		exit 1
	fi
	exit 0
fi
cp "$tmp" "$out"
sed -n '/^\*\*/p' "$out"
