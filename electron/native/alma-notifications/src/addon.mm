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
//   setEventCallback(fn)                     → fn(id, type) for ready/click/close/pause/resume

#import <Cocoa/Cocoa.h>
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
@property (strong) AlmaToastMessageHandler *handler;
@property (copy) NSString *toastId;
@end

@implementation AlmaToastWindow
- (BOOL)canBecomeKeyWindow   { return NO; }
- (BOOL)canBecomeMainWindow  { return NO; }
@end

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

        WKWebView *web = [[WKWebView alloc]
            initWithFrame:win.contentView.bounds
            configuration:config];
        web.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        web.wantsLayer       = YES;
        web.layer.backgroundColor = [[NSColor clearColor] CGColor];
        // Make the WebKit compositor transparent so window's clear bg shows
        // through. KVC-set: officially private but stable across recent
        // macOS. Wrap in @try so a future drop doesn't break us.
        @try { [web setValue:@NO forKey:@"drawsBackground"]; }
        @catch (NSException *e) { /* swallow */ }
        web.allowsBackForwardNavigationGestures = NO;

        win.webView = web;
        win.handler = h;

        [win.contentView addSubview:web];
        [_toastWindows setObject:win forKey:toastId];

        [web loadHTMLString:html baseURL:nil];
    });
}

static void NativeReveal(NSString *toastId) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win) return;
        [win orderFrontRegardless];
        // Snappy window-level fade — the CSS keyframe animation in
        // `toast.html` does the visible spring (scale + translateY +
        // blur over ~360ms), so a long native alpha fade here would
        // just blur its onset. 80ms keeps the empty unstyled window
        // off-screen long enough to avoid first-paint flash without
        // competing with the CSS animation.
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
            ctx.duration = 0.08;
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
        // Trigger the CSS slide-right + fade defined in `toast.html`. We
        // intentionally don't fade `alphaValue` on the native side — the
        // window stays at alpha 1 while the card translates off-screen,
        // so the user sees the card slide out cleanly. Native side then
        // closes the window once the CSS animation completes (gated by
        // FADE_OUT_MS in the TS wrapper).
        [win.webView evaluateJavaScript:@"window.__toastFadeOut && window.__toastFadeOut();"
                       completionHandler:nil];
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

// Diagnostic: read NSApp's current activation policy. Electron's `app` API
// only has a setter, no getter. Useful for proving whether the dock icon
// disappearing is caused by AppKit silently demoting us.
static Napi::Value JsGetActivationPolicy(const Napi::CallbackInfo &info) {
    Napi::Env env = info.Env();
    NSApplicationActivationPolicy p = [NSApp activationPolicy];
    const char *name = "unknown";
    switch (p) {
        case NSApplicationActivationPolicyRegular:    name = "regular";    break;
        case NSApplicationActivationPolicyAccessory:  name = "accessory";  break;
        case NSApplicationActivationPolicyProhibited: name = "prohibited"; break;
    }
    return Napi::String::New(env, name);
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
    exports.Set("getActivationPolicy", Napi::Function::New(env, JsGetActivationPolicy));
    exports.Set("show",             Napi::Function::New(env, JsShow));
    exports.Set("reveal",           Napi::Function::New(env, JsReveal));
    exports.Set("setBounds",        Napi::Function::New(env, JsSetBounds));
    exports.Set("beginDismiss",     Napi::Function::New(env, JsBeginDismiss));
    exports.Set("close",            Napi::Function::New(env, JsClose));
    exports.Set("setEventCallback", Napi::Function::New(env, JsSetEventCallback));
    return exports;
}

NODE_API_MODULE(alma_notifications, Init)
