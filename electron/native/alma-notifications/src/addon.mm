// Alma native notifications — direct AppKit/WebKit toast windows.
//
// Architecturally identical to Yansu's `toast_window_darwin.go`. We bypass
// Electron's BrowserWindow entirely and create plain NSWindow subclasses
// hosting WKWebView. The two AppKit ingredients Electron does not expose —
// `NSWindowCollectionBehaviorTransient` and `NSWindowCollectionBehaviorIgnoresCycle`
// — are what tell AppKit "this window is not part of the app's real UI",
// so it does not re-evaluate the activation policy when the toast appears
// in the background. Result: the dock icon stays visible.
//
// Public surface (called from JS via N-API):
//   prewarm()                                → warm WebKit subsystem
//   show({id, html, x, y, width, height})    → create + load (hidden)
//   reveal(id)                               → orderFrontRegardless + fade in
//   setBounds(id, {x, y, width, height})     → animate frame change
//   beginDismiss(id)                         → fade alpha to 0 (don't close)
//   close(id)                                → tear down + remove
//   setAppearance(id, mode)                  → flip NSVisualEffectView appearance + html data-theme
//   evaluate(id, code)                       → run arbitrary JS in the toast's WKWebView
//   setEventCallback(fn)                     → fn(id, type) for ready/click/close/pause/resume

#import <Cocoa/Cocoa.h>
#import <QuartzCore/QuartzCore.h>
#import <WebKit/WebKit.h>
#include <napi.h>
#include <string>

// ── Forward declaration ──────────────────────────────────────────────
// The TSF pointer is set via setEventCallback; nullptr means "no listener
// registered yet, drop events". We call it from WKScriptMessageHandler on
// the main thread, which is the same thread Node runs on in Electron's
// main process — but TSF gives us correct V8 scoping regardless.
static Napi::ThreadSafeFunction g_event_tsfn;

static void DispatchEventToJS(const std::string &id, const std::string &type) {
    if (!g_event_tsfn) return;
    auto *payload = new std::pair<std::string, std::string>(id, type);
    napi_status status = g_event_tsfn.NonBlockingCall(payload, [](Napi::Env env, Napi::Function js, std::pair<std::string, std::string> *p) {
        if (env != nullptr && js != nullptr) {
            js.Call({Napi::String::New(env, p->first), Napi::String::New(env, p->second)});
        }
        delete p;
    });
    if (status != napi_ok) {
        delete payload;
    }
}

// ── WKScriptMessageHandler bridging JS postMessage → DispatchEventToJS ──
@interface AlmaToastMessageHandler : NSObject <WKScriptMessageHandler>
@property (copy) NSString *toastId;
@end

@implementation AlmaToastMessageHandler
- (void)userContentController:(WKUserContentController *)uc
      didReceiveScriptMessage:(WKScriptMessage *)message {
    id body = message.body;
    NSString *type = nil;
    if ([body isKindOfClass:[NSDictionary class]]) {
        type = body[@"type"];
    }
    if (type == nil || self.toastId == nil) return;
    std::string idStr([self.toastId UTF8String]);
    std::string typeStr([type UTF8String]);
    DispatchEventToJS(idStr, typeStr);
}
@end

// ── The window class that does NOT play AppKit's key/main game ──────
// Inherits from NSPanel (not NSWindow) specifically so we can use
// `NSWindowStyleMaskNonactivatingPanel` — without it, clicking the
// toast (e.g. the ✕ button) brings Alma to the foreground because
// AppKit's default click-on-window behavior is to activate the
// owning app. NSPanel's nonactivating style suppresses that.
@class AlmaToastWebView;
@interface AlmaToastWindow : NSPanel {
    NSTimer *_cursorPollTimer;
    BOOL    _cursorInsideCard;
}
@property (strong) AlmaToastWebView *webView;
@property (strong) NSVisualEffectView *frostView;
@property (strong) AlmaToastMessageHandler *handler;
@property (copy) NSString *toastId;
/** The window's rest origin.x — i.e. where it sits when not being dragged.
    Used by swipe-to-dismiss to translate from the rest position rather
    than accumulating per-frame drift. Updated by NativeShow / SetBounds
    (rest-position changes) and read by NativeSwipeUpdate / Cancel. */
@property (assign) CGFloat restOriginX;
@end

// Card geometry inside the window (must match CARD_OFFSET_* + width in
// notifications-native-mac.ts AND `.card` `top` / `left` / `width` in
// toast.html). Hoisted above AlmaToastWindow's implementation so its
// click-through poll can compute the visible card's screen rect.
static const CGFloat kCardOffsetLeft = 28.0;
static const CGFloat kCardOffsetTopFromTop = 36.0;
static const CGFloat kCardWidth = 360.0;
static const CGFloat kCardHeight = 110.0;
static const CGFloat kCardCornerRadius = 18.0;

@implementation AlmaToastWindow
- (BOOL)canBecomeKeyWindow   { return NO; }
- (BOOL)canBecomeMainWindow  { return NO; }

// ── Click-through + hover detection at the window level ────────────
// The window's frame is LARGER than the visible card (extra width
// for the slide-out runway, extra height for shadow). Without
// click-through, those transparent regions still capture clicks —
// so users couldn't click on background apps near the toast. Fix:
// keep `ignoresMouseEvents=YES` whenever the cursor is outside the
// visible card rect, flip to NO only while it's inside. A 30 Hz
// poll drives the transition and ALSO doubles as the source of
// truth for hover state (CSS `:hover` and JS `mouseenter` are both
// gated by WebKit on non-key windows).

- (NSRect)cardScreenRect {
    NSRect win = self.frame;
    return NSMakeRect(
        win.origin.x + kCardOffsetLeft,
        // AppKit y grows up; the card's bottom edge is
        // (window top - top inset - card height).
        win.origin.y + win.size.height - kCardOffsetTopFromTop - kCardHeight,
        kCardWidth,
        kCardHeight);
}

- (void)startCursorPoll {
    if (_cursorPollTimer) return;
    // Run on common modes so the timer keeps firing during AppKit
    // animations (NSAnimationContext puts the run loop into
    // NSEventTrackingRunLoopMode briefly).
    NSTimer *t = [NSTimer timerWithTimeInterval:1.0 / 30.0
                                         target:self
                                       selector:@selector(updateCursorTracking)
                                       userInfo:nil
                                        repeats:YES];
    [[NSRunLoop mainRunLoop] addTimer:t forMode:NSRunLoopCommonModes];
    _cursorPollTimer = t;
}

- (void)stopCursorPoll {
    [_cursorPollTimer invalidate];
    _cursorPollTimer = nil;
}

- (void)updateCursorTracking {
    NSPoint screenPt = [NSEvent mouseLocation];
    BOOL inside = NSPointInRect(screenPt, [self cardScreenRect]);
    if (inside == _cursorInsideCard) return;
    _cursorInsideCard = inside;
    // Order matters: flip ignoresMouseEvents BEFORE evaluating JS so
    // any imminent click (within the next ~30ms) lands on the right
    // side of the gate.
    self.ignoresMouseEvents = !inside;
    // Use parent type WKWebView here so the compiler doesn't trip on
    // AlmaToastWebView's forward declaration; all the methods we call
    // are inherited from WKWebView / NSView.
    WKWebView *web = (WKWebView *)self.webView;
    if (!web) return;
    NSPoint winPt = [self convertPointFromScreen:screenPt];
    NSPoint viewPt = [web convertPoint:winPt fromView:nil];
    CGFloat clientY = web.bounds.size.height - viewPt.y;
    NSString *kind = inside ? @"enter" : @"leave";
    NSString *js = [NSString stringWithFormat:
        @"(function(){var fn=window.__almaHover; if(typeof fn==='function') fn('%@',%f,%f);})();",
        kind, (double)viewPt.x, (double)clientY];
    [web evaluateJavaScript:js completionHandler:nil];
}

- (void)dealloc {
    [self stopCursorPoll];
}
@end

// ── WKWebView subclass ───────────────────────────────────────────────
// Why a subclass at all? In a non-key window, WebKit's hover machinery
// short-circuits — CSS `:hover` and JS `mouseenter`/`mousemove` never
// fire. The window-level cursor-poll timer (see AlmaToastWindow
// startCursorPoll) is the source of truth for hover state; this view
// only needs to (a) accept first-click events and (b) dispatch
// per-move JS hover updates while the window's `ignoresMouseEvents`
// is NO so button hot-state stays responsive.
@interface AlmaToastWebView : WKWebView
@end

@implementation AlmaToastWebView

// `acceptsFirstMouse` lets the very first click on a non-key window
// register as a click instead of just activating the window. Without
// it, the user has to click twice — once to "wake" the toast, once
// to actually trigger the action.
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (void)mouseMoved:(NSEvent *)event {
    [super mouseMoved:event];
    // mouseMoved only fires while the host window's
    // `ignoresMouseEvents` is NO (window-level poll keeps that flipped
    // ON exactly when cursor is inside the visible card). We use it
    // for high-frequency hot-state dispatch on the ✕ and action
    // buttons; entry/leave detection lives at the window level.
    NSPoint viewPt = [self convertPoint:event.locationInWindow fromView:nil];
    CGFloat clientY = self.bounds.size.height - viewPt.y;
    NSString *js = [NSString stringWithFormat:
        @"(function(){var fn=window.__almaHover; if(typeof fn==='function') fn('move',%f,%f);})();",
        (double)viewPt.x,
        (double)clientY];
    [self evaluateJavaScript:js completionHandler:nil];
}

@end

// (Card geometry constants are defined above, before AlmaToastWindow's
// @implementation, so its click-through poll can use them.)

// ── Toast registry (id → window). Touched only on the main queue. ────
static NSMutableDictionary<NSString *, AlmaToastWindow *> *_toastWindows = nil;

static void EnsureRegistry(void) {
    if (!_toastWindows) _toastWindows = [[NSMutableDictionary alloc] init];
}

static void TeardownWindow(AlmaToastWindow *win) {
    if (!win) return;
    [win stopCursorPoll];
    WKWebView *web = win.webView;
    if (web) {
        WKUserContentController *uc = web.configuration.userContentController;
        [uc removeScriptMessageHandlerForName:@"toast"];
        [uc removeAllUserScripts];
        [web stopLoading];
        [web removeFromSuperview];
        win.webView = nil;
    }
    if (win.frostView) {
        [win.frostView removeFromSuperview];
        win.frostView = nil;
    }
    win.handler = nil;
    win.toastId = nil;
}

// ── Native operations (called from JS via N-API) ─────────────────────

static void NativePrewarm(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
        cfg.websiteDataStore = [WKWebsiteDataStore nonPersistentDataStore];
        WKWebView *w = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, 1, 1) configuration:cfg];
        [w loadHTMLString:@"<!doctype html><meta charset=utf-8>" baseURL:nil];
        // Hold briefly so the load can kick off, then release. This is
        // process warmup — not view reuse.
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.5 * NSEC_PER_SEC)),
                       dispatch_get_main_queue(), ^{
                           [w stopLoading];
                       });
    });
}

static void NativeShow(NSString *toastId, NSString *html, CGFloat x, CGFloat y, CGFloat width, CGFloat height) {
    dispatch_async(dispatch_get_main_queue(), ^{
        EnsureRegistry();

        NSRect frame = NSMakeRect(x, y, width, height);
        AlmaToastWindow *win = [[AlmaToastWindow alloc]
            initWithContentRect:frame
            styleMask:(NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel)
            backing:NSBackingStoreBuffered
            defer:NO];
        // Belt-and-suspenders: NSPanel's nonactivating semantics
        // depend on this style mask AND `worksWhenModal` being honored,
        // and on `becomesKeyOnlyIfNeeded` so that hover-related event
        // routing doesn't try to make the panel key. We never let it
        // become key (canBecomeKeyWindow=NO above) but the YES here
        // tells AppKit not to even attempt the activation handshake
        // on click.
        win.becomesKeyOnlyIfNeeded = YES;
        win.worksWhenModal         = YES;
        win.toastId             = toastId;
        win.restOriginX         = x;
        win.opaque              = NO;
        win.backgroundColor     = [NSColor clearColor];
        win.hasShadow           = NO;
        win.level               = NSStatusWindowLevel;
        // Start ignoring mouse events — the visible card is much
        // smaller than the window's frame (the rest is shadow buffer
        // + slide-out runway). The window-level cursor poll
        // (startCursorPoll) flips this back to NO when the cursor
        // enters the card's screen rect, and back to YES on leave.
        // This makes clicks in the transparent regions pass through
        // to background apps.
        win.ignoresMouseEvents  = YES;
        // The four flags that match Yansu — Transient + IgnoresCycle are
        // the ones Electron does not expose, and the reason this whole
        // native module exists. They tell AppKit to keep this window out
        // of activation-policy bookkeeping.
        win.collectionBehavior  = NSWindowCollectionBehaviorCanJoinAllSpaces
                                | NSWindowCollectionBehaviorFullScreenAuxiliary
                                | NSWindowCollectionBehaviorTransient
                                | NSWindowCollectionBehaviorIgnoresCycle;
        win.releasedWhenClosed  = NO;
        win.alphaValue          = 0.0;
        win.movable             = NO;
        // The cursor-polling timer (startCursorPoll) is the source of
        // truth for hover state — but while ignoresMouseEvents=NO
        // (cursor inside card), AppKit ALSO delivers mouseMoved
        // events to the WKWebView. AlmaToastWebView's mouseMoved:
        // override uses those for high-frequency hot-state dispatch
        // on the action / dismiss / clear-all buttons, which is
        // smoother than only the 30Hz poll. Without this flag,
        // mouseMoved is suppressed for non-key windows and we'd be
        // stuck with poll-only hot-state.
        win.acceptsMouseMovedEvents = YES;

        WKWebViewConfiguration *config = [[WKWebViewConfiguration alloc] init];
        WKUserContentController *uc    = [[WKUserContentController alloc] init];

        AlmaToastMessageHandler *h = [[AlmaToastMessageHandler alloc] init];
        h.toastId = toastId;
        [uc addScriptMessageHandler:h name:@"toast"];
        config.userContentController = uc;
        config.websiteDataStore      = [WKWebsiteDataStore nonPersistentDataStore];
        // Allow the toast's Web Audio chime to play without a prior user
        // gesture. WKWebView's default policy
        // (`WKAudiovisualMediaTypeAll`) blocks AudioContext until the
        // user clicks the page, which never happens for a toast. Setting
        // this to 0 mirrors Electron's `autoplayPolicy:
        // 'no-user-gesture-required'` used on the BrowserWindow path.
        config.mediaTypesRequiringUserActionForPlayback = 0;

        // Build the frosted background as a real NSVisualEffectView so we
        // get macOS-native vibrancy that's stable over time. WKWebView's
        // `backdrop-filter: blur(...)` works for the first frame but
        // WebKit stops re-sampling the backdrop after a moment, leaving
        // a flat translucent rectangle. The visual effect view is
        // continuously refreshed by the WindowServer.
        NSRect winBounds = win.contentView.bounds;
        NSRect cardFrame = NSMakeRect(
            kCardOffsetLeft,
            // AppKit y grows up; convert "distance from window top to
            // card top" + "card height" into AppKit y.
            winBounds.size.height - kCardOffsetTopFromTop - kCardHeight,
            kCardWidth,
            kCardHeight);
        NSVisualEffectView *frost = [[NSVisualEffectView alloc] initWithFrame:cardFrame];
        // `Popover` is the modern (10.14+) material macOS uses for
        // popovers and Notification Center cards. Unlike the legacy
        // `HUDWindow` (which is hard-coded dark), this material adapts
        // to the view's `appearance` — Aqua for light, DarkAqua for
        // dark — so flipping appearance via `setAppearance` is enough
        // to retheme the frost.
        frost.material      = NSVisualEffectMaterialPopover;
        frost.blendingMode  = NSVisualEffectBlendingModeBehindWindow;
        frost.state         = NSVisualEffectStateActive;
        frost.wantsLayer    = YES;
        frost.layer.cornerRadius = kCardCornerRadius;
        frost.layer.masksToBounds = YES;
        // (No saturation boost: NSVisualEffectView's render path
        // bypasses `layer.backgroundFilters`, so the CIColorControls
        // approach used by web `backdrop-saturate` doesn't translate.
        // The Popover material's built-in vibrancy is the next-best
        // approximation — and on a small toast card the difference
        // from saturate(1.6) is visually marginal.)
        // Don't autoresize — card stays at fixed offset from window top.
        frost.autoresizingMask = NSViewMinYMargin;
        [win.contentView addSubview:frost];
        win.frostView = frost;

        AlmaToastWebView *web = [[AlmaToastWebView alloc]
            initWithFrame:winBounds
            configuration:config];
        web.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        web.wantsLayer       = YES;
        web.layer.backgroundColor = [[NSColor clearColor] CGColor];
        // Make the WebKit compositor transparent so the visual effect
        // view below shows through. KVC-set: officially private but
        // stable across recent macOS. Wrap in @try so a future drop
        // doesn't break us.
        @try { [web setValue:@NO forKey:@"drawsBackground"]; }
        @catch (NSException *e) { /* swallow */ }
        web.allowsBackForwardNavigationGestures = NO;

        win.webView = web;
        win.handler = h;

        // Add WKWebView ABOVE the frost so its content (text, icon, css
        // shadow ring) renders on top of the vibrancy.
        [win.contentView addSubview:web];

        [_toastWindows setObject:win forKey:toastId];

        // Begin polling cursor position for click-through + hover. The
        // window starts ignoring mouse events; the poll flips it on
        // when the cursor enters the visible card rect.
        [win startCursorPoll];

        [web loadHTMLString:html baseURL:nil];
    });
}

static void NativeReveal(NSString *toastId) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win) return;
        // Slide-down + fade-in entrance, animated entirely on the
        // native side. We snap the window 18px above its target
        // (AppKit y grows up; +18 = visually higher), then animate
        // the frame back down to rest WHILE alphaValue 0 → 1 over
        // 600ms with easeOutQuint. AppKit composites the
        // NSVisualEffectView frost AND the WKWebView together as
        // window-level layers, so they slide + fade in lockstep —
        // no race with CSS clocks, no "frame appears before text"
        // gap, no stiff jumps.
        NSRect rest = win.frame;
        NSRect start = NSMakeRect(rest.origin.x,
                                  rest.origin.y + 18.0,
                                  rest.size.width,
                                  rest.size.height);
        [win setFrame:start display:NO];
        [win orderFrontRegardless];
        NSString *presentedId = [toastId copy];
        // Honor the macOS Reduce Motion accessibility setting — skip
        // the slide-in + fade and snap to the final state. (CSS in
        // toast.html honors the same setting via @media for the
        // content micro-spring.)
        if ([[NSWorkspace sharedWorkspace] accessibilityDisplayShouldReduceMotion]) {
            [win setFrame:rest display:YES];
            win.alphaValue = 1.0;
            std::string idStr([presentedId UTF8String]);
            DispatchEventToJS(idStr, "presented");
            return;
        }
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
            ctx.duration = 0.6;
            ctx.timingFunction =
                [CAMediaTimingFunction functionWithControlPoints:0.16f :1.0f :0.3f :1.0f];
            [win.animator setFrame:rest display:YES];
            win.animator.alphaValue = 1.0;
        } completionHandler:^{
            // Fire the `presented` event AFTER the entrance settles —
            // mirrors the BrowserWindow path's "presented at 95%"
            // signal. Used by callers that want to gate analytics or
            // sound on actual visibility, not just queueing.
            std::string idStr([presentedId UTF8String]);
            DispatchEventToJS(idStr, "presented");
        }];
    });
}

static void NativeSetBounds(NSString *toastId, CGFloat x, CGFloat y, CGFloat width, CGFloat height) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win) return;
        win.restOriginX = x;
        NSRect target = NSMakeRect(x, y, width, height);
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
            ctx.duration = 0.20;
            [win.animator setFrame:target display:YES];
        } completionHandler:nil];
    });
}

// ── Swipe-to-dismiss native helpers ──────────────────────────────────
// JS captures mousedown/move/up on `.card` (see toast.html) and
// streams the cumulative `dx` here. We translate the WHOLE window
// (frame.origin.x = restX + dx) so the frost + content move together.
// JS decides on release whether to commit (calls beginDismiss with
// the accumulated dx as starting offset, native then continues the
// slide further) or cancel (springs back to rest).

static void NativeSwipeUpdate(NSString *toastId, CGFloat dx) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win) return;
        NSRect cur = win.frame;
        // No animation — must track the drag finger 1:1.
        [win setFrame:NSMakeRect(win.restOriginX + dx, cur.origin.y, cur.size.width, cur.size.height) display:YES];
    });
}

static void NativeSwipeCancel(NSString *toastId) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win) return;
        NSRect cur = win.frame;
        NSRect rest = NSMakeRect(win.restOriginX, cur.origin.y, cur.size.width, cur.size.height);
        // Spring-back: subtle overshoot at the end so it feels alive.
        // Control points 0.34, 1.56, 0.64, 1.0 = a mild bouncy curve.
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
            ctx.duration = 0.30;
            ctx.timingFunction =
                [CAMediaTimingFunction functionWithControlPoints:0.34f :1.56f :0.64f :1.0f];
            [win.animator setFrame:rest display:YES];
        } completionHandler:nil];
    });
}

// ── Per-toast queue-count broadcast (drives the Clear All hover pill) ─
// The TS layer calls this with `count` = number of pending notifications
// behind THIS visible toast, so that toast's HTML can decide whether
// the Clear All button should show (count > 0). The button stays
// hidden until the cursor is over the card (data-hover="1").
static void NativeSetQueueCount(NSString *toastId, NSInteger count) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win || !win.webView) return;
        NSString *js = [NSString stringWithFormat:
            @"(function(){var c=document.getElementById('card');"
             "if(c){c.setAttribute('data-queue-count', '%ld');}})();",
            (long)count];
        [win.webView evaluateJavaScript:js completionHandler:nil];
    });
}

static void NativeBeginDismiss(NSString *toastId) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win) return;
        // Freeze hover state during the exit animation: stop the
        // cursor poll so it can't flip ignoresMouseEvents back ON
        // mid-slide (which would let the user click a sliding-away
        // toast and trigger nested events).
        [win stopCursorPoll];
        win.ignoresMouseEvents = YES;
        // Slide + fade-out exit. Animate the WHOLE window so the frost
        // and the WKWebView content move together. The slide direction
        // continues whatever direction the swipe-to-dismiss had
        // already established: if the window currently sits to the
        // LEFT of its rest origin (a left-swipe drag committed),
        // continue sliding LEFT; otherwise default to right (the
        // pre-swipe behavior, used for ✕ click and auto-dismiss).
        // Without this, a left-swipe dismissal would visibly snap the
        // card back rightward then continue past rest.
        NSRect cur = win.frame;
        CGFloat swipeOffset = cur.origin.x - win.restOriginX;
        CGFloat slideAmount = (swipeOffset < -1.0) ? -80.0 : 80.0;
        NSRect target = NSMakeRect(cur.origin.x + slideAmount,
                                   cur.origin.y,
                                   cur.size.width,
                                   cur.size.height);
        if ([[NSWorkspace sharedWorkspace] accessibilityDisplayShouldReduceMotion]) {
            // Skip the slide; just fade. Even with Reduce Motion on,
            // an instant disappear feels jarring, so we keep a fast
            // alpha fade.
            [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
                ctx.duration = 0.18;
                win.animator.alphaValue = 0.0;
            } completionHandler:nil];
            return;
        }
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
            ctx.duration = 0.25;
            ctx.timingFunction =
                [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseIn];
            [win.animator setFrame:target display:YES];
            win.animator.alphaValue = 0.0;
        } completionHandler:nil];
    });
}

static void NativeSetAppearance(NSString *toastId, NSString *mode) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win) return;
        NSAppearance *appearance = nil;
        NSString *modeAttr = nil;
        if ([mode isEqualToString:@"dark"]) {
            appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
            modeAttr = @"dark";
        } else {
            appearance = [NSAppearance appearanceNamed:NSAppearanceNameAqua];
            modeAttr = @"light";
        }
        if (win.frostView) {
            win.frostView.appearance = appearance;
        }
        win.appearance = appearance;
        // Also flip the WKWebView's `<html data-theme="...">` so the CSS
        // tokens in toast.html switch in lock-step with the visual
        // effect view's material.
        NSString *js = [NSString stringWithFormat:
            @"document.documentElement.setAttribute('data-theme', '%@');",
            modeAttr];
        [win.webView evaluateJavaScript:js completionHandler:nil];
    });
}

// Inject arbitrary JS into a toast's WKWebView. Used by the TS theme
// bridge to push CSS custom-property updates (e.g. when Alma switches
// themes the toast's `--primary` etc. need to update live).
static void NativeEvaluate(NSString *toastId, NSString *code) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win || !win.webView) return;
        [win.webView evaluateJavaScript:code completionHandler:nil];
    });
}

static void NativeClose(NSString *toastId) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win) return;
        TeardownWindow(win);
        [win orderOut:nil];
        [win close];
        [_toastWindows removeObjectForKey:toastId];
    });
}

// ── N-API glue ───────────────────────────────────────────────────────

static Napi::Value JsPrewarm(const Napi::CallbackInfo &info) {
    NativePrewarm();
    return info.Env().Undefined();
}

static Napi::Value JsShow(const Napi::CallbackInfo &info) {
    Napi::Env env = info.Env();
    if (info.Length() < 1 || !info[0].IsObject()) {
        Napi::TypeError::New(env, "show(opts) requires an options object").ThrowAsJavaScriptException();
        return env.Undefined();
    }
    Napi::Object opts = info[0].As<Napi::Object>();
    std::string id    = opts.Get("id").As<Napi::String>().Utf8Value();
    std::string html  = opts.Get("html").As<Napi::String>().Utf8Value();
    double x          = opts.Get("x").As<Napi::Number>().DoubleValue();
    double y          = opts.Get("y").As<Napi::Number>().DoubleValue();
    double width      = opts.Get("width").As<Napi::Number>().DoubleValue();
    double height     = opts.Get("height").As<Napi::Number>().DoubleValue();

    NSString *nsId   = [NSString stringWithUTF8String:id.c_str()];
    NSString *nsHtml = [NSString stringWithUTF8String:html.c_str()];
    NativeShow(nsId, nsHtml, (CGFloat)x, (CGFloat)y, (CGFloat)width, (CGFloat)height);
    return env.Undefined();
}

static Napi::Value JsReveal(const Napi::CallbackInfo &info) {
    Napi::Env env = info.Env();
    if (info.Length() < 1 || !info[0].IsString()) {
        Napi::TypeError::New(env, "reveal(id) requires a string id").ThrowAsJavaScriptException();
        return env.Undefined();
    }
    std::string id = info[0].As<Napi::String>().Utf8Value();
    NSString *nsId = [NSString stringWithUTF8String:id.c_str()];
    NativeReveal(nsId);
    return env.Undefined();
}

static Napi::Value JsSetBounds(const Napi::CallbackInfo &info) {
    Napi::Env env = info.Env();
    if (info.Length() < 2 || !info[0].IsString() || !info[1].IsObject()) {
        Napi::TypeError::New(env, "setBounds(id, opts) requires (string, object)").ThrowAsJavaScriptException();
        return env.Undefined();
    }
    std::string id = info[0].As<Napi::String>().Utf8Value();
    Napi::Object opts = info[1].As<Napi::Object>();
    double x      = opts.Get("x").As<Napi::Number>().DoubleValue();
    double y      = opts.Get("y").As<Napi::Number>().DoubleValue();
    double width  = opts.Get("width").As<Napi::Number>().DoubleValue();
    double height = opts.Get("height").As<Napi::Number>().DoubleValue();

    NSString *nsId = [NSString stringWithUTF8String:id.c_str()];
    NativeSetBounds(nsId, (CGFloat)x, (CGFloat)y, (CGFloat)width, (CGFloat)height);
    return env.Undefined();
}

static Napi::Value JsBeginDismiss(const Napi::CallbackInfo &info) {
    Napi::Env env = info.Env();
    if (info.Length() < 1 || !info[0].IsString()) {
        Napi::TypeError::New(env, "beginDismiss(id) requires a string id").ThrowAsJavaScriptException();
        return env.Undefined();
    }
    std::string id = info[0].As<Napi::String>().Utf8Value();
    NSString *nsId = [NSString stringWithUTF8String:id.c_str()];
    NativeBeginDismiss(nsId);
    return env.Undefined();
}

static Napi::Value JsSwipeUpdate(const Napi::CallbackInfo &info) {
    Napi::Env env = info.Env();
    if (info.Length() < 2 || !info[0].IsString() || !info[1].IsNumber()) {
        Napi::TypeError::New(env, "swipeUpdate(id, dx) requires (string, number)").ThrowAsJavaScriptException();
        return env.Undefined();
    }
    std::string id = info[0].As<Napi::String>().Utf8Value();
    double dx = info[1].As<Napi::Number>().DoubleValue();
    NSString *nsId = [NSString stringWithUTF8String:id.c_str()];
    NativeSwipeUpdate(nsId, (CGFloat)dx);
    return env.Undefined();
}

static Napi::Value JsSwipeCancel(const Napi::CallbackInfo &info) {
    Napi::Env env = info.Env();
    if (info.Length() < 1 || !info[0].IsString()) {
        Napi::TypeError::New(env, "swipeCancel(id) requires a string id").ThrowAsJavaScriptException();
        return env.Undefined();
    }
    std::string id = info[0].As<Napi::String>().Utf8Value();
    NSString *nsId = [NSString stringWithUTF8String:id.c_str()];
    NativeSwipeCancel(nsId);
    return env.Undefined();
}

static Napi::Value JsSetQueueCount(const Napi::CallbackInfo &info) {
    Napi::Env env = info.Env();
    if (info.Length() < 2 || !info[0].IsString() || !info[1].IsNumber()) {
        Napi::TypeError::New(env, "setQueueCount(id, count) requires (string, number)").ThrowAsJavaScriptException();
        return env.Undefined();
    }
    std::string id = info[0].As<Napi::String>().Utf8Value();
    int64_t count = info[1].As<Napi::Number>().Int64Value();
    NSString *nsId = [NSString stringWithUTF8String:id.c_str()];
    NativeSetQueueCount(nsId, (NSInteger)count);
    return env.Undefined();
}

static Napi::Value JsSetAppearance(const Napi::CallbackInfo &info) {
    Napi::Env env = info.Env();
    if (info.Length() < 2 || !info[0].IsString() || !info[1].IsString()) {
        Napi::TypeError::New(env, "setAppearance(id, mode) requires (string, string)").ThrowAsJavaScriptException();
        return env.Undefined();
    }
    std::string id   = info[0].As<Napi::String>().Utf8Value();
    std::string mode = info[1].As<Napi::String>().Utf8Value();
    NSString *nsId   = [NSString stringWithUTF8String:id.c_str()];
    NSString *nsMode = [NSString stringWithUTF8String:mode.c_str()];
    NativeSetAppearance(nsId, nsMode);
    return env.Undefined();
}

static Napi::Value JsEvaluate(const Napi::CallbackInfo &info) {
    Napi::Env env = info.Env();
    if (info.Length() < 2 || !info[0].IsString() || !info[1].IsString()) {
        Napi::TypeError::New(env, "evaluate(id, code) requires (string, string)").ThrowAsJavaScriptException();
        return env.Undefined();
    }
    std::string id   = info[0].As<Napi::String>().Utf8Value();
    std::string code = info[1].As<Napi::String>().Utf8Value();
    NSString *nsId   = [NSString stringWithUTF8String:id.c_str()];
    NSString *nsCode = [NSString stringWithUTF8String:code.c_str()];
    NativeEvaluate(nsId, nsCode);
    return env.Undefined();
}

static Napi::Value JsClose(const Napi::CallbackInfo &info) {
    Napi::Env env = info.Env();
    if (info.Length() < 1 || !info[0].IsString()) {
        Napi::TypeError::New(env, "close(id) requires a string id").ThrowAsJavaScriptException();
        return env.Undefined();
    }
    std::string id = info[0].As<Napi::String>().Utf8Value();
    NSString *nsId = [NSString stringWithUTF8String:id.c_str()];
    NativeClose(nsId);
    return env.Undefined();
}

static Napi::Value JsSetEventCallback(const Napi::CallbackInfo &info) {
    Napi::Env env = info.Env();
    if (info.Length() < 1) {
        Napi::TypeError::New(env, "setEventCallback(fn) requires a function (or null)").ThrowAsJavaScriptException();
        return env.Undefined();
    }
    if (info[0].IsNull() || info[0].IsUndefined()) {
        if (g_event_tsfn) {
            g_event_tsfn.Release();
            g_event_tsfn = Napi::ThreadSafeFunction();
        }
        return env.Undefined();
    }
    if (!info[0].IsFunction()) {
        Napi::TypeError::New(env, "setEventCallback(fn) requires a function").ThrowAsJavaScriptException();
        return env.Undefined();
    }
    if (g_event_tsfn) {
        g_event_tsfn.Release();
    }
    g_event_tsfn = Napi::ThreadSafeFunction::New(
        env,
        info[0].As<Napi::Function>(),
        "alma_notifications_event",
        0,  // unlimited queue
        1   // initial thread count
    );
    return env.Undefined();
}

static Napi::Object Init(Napi::Env env, Napi::Object exports) {
    exports.Set("prewarm",          Napi::Function::New(env, JsPrewarm));
    exports.Set("show",             Napi::Function::New(env, JsShow));
    exports.Set("reveal",           Napi::Function::New(env, JsReveal));
    exports.Set("setBounds",        Napi::Function::New(env, JsSetBounds));
    exports.Set("beginDismiss",     Napi::Function::New(env, JsBeginDismiss));
    exports.Set("setAppearance",    Napi::Function::New(env, JsSetAppearance));
    exports.Set("evaluate",         Napi::Function::New(env, JsEvaluate));
    exports.Set("close",            Napi::Function::New(env, JsClose));
    exports.Set("setEventCallback", Napi::Function::New(env, JsSetEventCallback));
    exports.Set("swipeUpdate",      Napi::Function::New(env, JsSwipeUpdate));
    exports.Set("swipeCancel",      Napi::Function::New(env, JsSwipeCancel));
    exports.Set("setQueueCount",    Napi::Function::New(env, JsSetQueueCount));
    return exports;
}

NODE_API_MODULE(alma_notifications, Init)
