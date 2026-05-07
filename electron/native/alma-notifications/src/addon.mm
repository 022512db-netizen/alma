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
@interface AlmaToastWindow : NSWindow
@property (strong) WKWebView *webView;
@property (strong) NSVisualEffectView *frostView;
@property (strong) AlmaToastMessageHandler *handler;
@property (copy) NSString *toastId;
@end

@implementation AlmaToastWindow
- (BOOL)canBecomeKeyWindow   { return NO; }
- (BOOL)canBecomeMainWindow  { return NO; }
@end

// Card geometry inside the window (must match CARD_OFFSET_* + width in
// notifications-native-mac.ts AND `.card` `top` / `left` / `width` in
// toast.html). The card height is approximate — the frost view is sized
// once at create; CSS auto-sizes the .card content above it. Mismatches
// just leave the frost extending slightly past the card or vice versa.
static const CGFloat kCardOffsetLeft = 28.0;
static const CGFloat kCardOffsetTopFromTop = 36.0; // distance from window TOP to card top
static const CGFloat kCardWidth  = 360.0;
static const CGFloat kCardHeight = 110.0;
static const CGFloat kCardCornerRadius = 18.0;

// ── Toast registry (id → window). Touched only on the main queue. ────
static NSMutableDictionary<NSString *, AlmaToastWindow *> *_toastWindows = nil;

static void EnsureRegistry(void) {
    if (!_toastWindows) _toastWindows = [[NSMutableDictionary alloc] init];
}

static void TeardownWindow(AlmaToastWindow *win) {
    if (!win) return;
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
            styleMask:NSWindowStyleMaskBorderless
            backing:NSBackingStoreBuffered
            defer:NO];
        win.toastId             = toastId;
        win.opaque              = NO;
        win.backgroundColor     = [NSColor clearColor];
        win.hasShadow           = NO;
        win.level               = NSStatusWindowLevel;
        win.ignoresMouseEvents  = NO;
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
        // Don't autoresize — card stays at fixed offset from window top.
        frost.autoresizingMask = NSViewMinYMargin;
        [win.contentView addSubview:frost];
        win.frostView = frost;

        WKWebView *web = [[WKWebView alloc]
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
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
            ctx.duration = 0.6;
            ctx.timingFunction =
                [CAMediaTimingFunction functionWithControlPoints:0.16f :1.0f :0.3f :1.0f];
            [win.animator setFrame:rest display:YES];
            win.animator.alphaValue = 1.0;
        } completionHandler:nil];
    });
}

static void NativeSetBounds(NSString *toastId, CGFloat x, CGFloat y, CGFloat width, CGFloat height) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win) return;
        NSRect target = NSMakeRect(x, y, width, height);
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
            ctx.duration = 0.20;
            [win.animator setFrame:target display:YES];
        } completionHandler:nil];
    });
}

static void NativeBeginDismiss(NSString *toastId) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win) return;
        // Slide-right + fade-out exit. Same reasoning as the entrance
        // — animate the WHOLE window so the frost and the WKWebView
        // content move together. Previously the CSS animated
        // `translateX` on `.card` while the native side faded the
        // window alpha; the alpha fade made the content's effective
        // opacity (window_alpha × css_opacity) drop faster than the
        // frost's, which the user perceived as "text disappears
        // first, frost lingers". Animating the window itself avoids
        // that compositing math entirely.
        NSRect cur = win.frame;
        NSRect target = NSMakeRect(cur.origin.x + 80.0,
                                   cur.origin.y,
                                   cur.size.width,
                                   cur.size.height);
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
    return exports;
}

NODE_API_MODULE(alma_notifications, Init)
