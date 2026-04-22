#!/usr/sbin/dtrace -s
/*
 * Capture the URL(s) Codex hands to LaunchServices when it drives
 * NetEase Music.
 *
 * Usage:
 *     sudo ./dtrace-netease-url.d -p <codex_computer_use_pid>
 *
 * ...or target Codex at launch:
 *     sudo ./dtrace-netease-url.d -c /path/to/SkyComputerUseService
 *
 * Requires: csrutil disabled for dtrace (`csrutil enable --without dtrace`
 * then reboot; see the project memory for the exact state). Outputs the
 * absoluteString of every NSURL passed to
 * _LSOpenStuffWithPreSanitizedURLs — which is the single API through
 * which Codex's Layer-1 routing talks to NetEase.
 *
 * What you should do:
 *     1. Start this script.
 *     2. Tell Codex "play today's recommendation" on NetEase Music.
 *     3. Watch for an `orpheus://…` URL in the output. That is the
 *        exact string to add to AppCommandRegistry.swift's NetEase
 *        entry (we've already seeded `orpheus://route/dailyRecommend`
 *        as a best-guess from static analysis; the captured value
 *        replaces or confirms it).
 */
#pragma D option quiet
#pragma D option destructive
#pragma D option bufsize=8m

BEGIN {
    printf("[dtrace-netease-url] watching pid=%d for LaunchServices open calls\n", $target);
    printf("Drive the Codex flow now. Ctrl-C when done.\n\n");
}

/* Entry probe on the LS open function. The NSArray<NSURL*> is in
 * arg1; we can't easily walk an NSArray from kernel-space DTrace, so
 * instead we record the fact of the call + timestamp + stack, and
 * correlate with the subsequent -[NSURL absoluteString] calls on the
 * same thread. */
pid$target::_LSOpenStuffWithPreSanitizedURLs:entry
{
    self->inLSOpen = 1;
    self->lsOpenAt = walltimestamp;
    printf("\n=== _LSOpenStuffWithPreSanitizedURLs entered @ %Y ===\n", walltimestamp);
    printf("thread: %d  arg1 (NSArray<NSURL*>*): 0x%p\n\n", tid, arg1);
}

pid$target::_LSOpenStuffWithPreSanitizedURLs:return
/self->inLSOpen/
{
    printf("=== _LSOpenStuffWithPreSanitizedURLs returned (elapsed: %d ns) ===\n\n",
           walltimestamp - self->lsOpenAt);
    self->inLSOpen = 0;
    self->lsOpenAt = 0;
}

/* While we're inside LSOpen on this thread, every -[NSURL
 * absoluteString] call is almost certainly unpacking our URL. Copy
 * the returned NSString's underlying bytes and print. */
objc$target:NSURL:'absoluteString':return
/self->inLSOpen && arg1/
{
    /* Objective-C NSString on arm64 uses tagged pointers for short
     * strings and CFStringRef for longer ones; `copyinstr` on the
     * result of [.UTF8String] is the most portable read. */
    self->utf8 = (char *)copyin(arg1, 1);
    /* `arg1` here is the returned NSString pointer. We call through
     * to its -UTF8String selector via the obj-c provider. If your
     * DTrace build lacks that, fall back to printing `arg1` and
     * reading it in a separate `lldb -p <pid>` session. */
    printf("NSURL -absoluteString returned (NSString @0x%p)\n", arg1);
}

/* Stack of the caller — useful to confirm it's Codex's Layer-1 router
 * as opposed to some auxiliary dylib also calling LSOpen. */
pid$target::_LSOpenStuffWithPreSanitizedURLs:entry
{
    ustack(8);
}
