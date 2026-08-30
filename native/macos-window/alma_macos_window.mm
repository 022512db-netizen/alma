// alma-macos-window: the few AppKit knobs Electron does not expose.
//
// Why: Alma draws its own traffic lights (DOM) but wants the SYSTEM behaviour
// of the real ones — Sequoia/Tahoe's zoom-button tiling popover, right-click
// arrangement, native close/minimize/zoom. The native buttons therefore stay
// exactly under the DOM balls and become fully transparent: AppKit hit-tests
// ignore alphaValue (only isHidden), so the invisible buttons still receive
// the mouse while the DOM provides the visuals.
//
// Built as a prebuilt universal N-API addon (see build.sh); N-API is ABI
// stable so it survives Electron upgrades without a rebuild.
#include <stddef.h>
#include <stdint.h>
#include <node_api.h>
#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>

static NSWindow* WindowFromHandle(napi_env env, napi_value buf) {
    void* data = nullptr;
    size_t len = 0;
    if (napi_get_buffer_info(env, buf, &data, &len) != napi_ok || len < sizeof(void*)) return nil;
    NSView* view = *(NSView* __unsafe_unretained*)data;  // Electron: getNativeWindowHandle() is an NSView* on macOS
    return view ? view.window : nil;
}

static const NSWindowButton kButtons[] = {NSWindowCloseButton, NSWindowMiniaturizeButton, NSWindowZoomButton};

// setStandardButtonsAlpha(handle: Buffer, alpha: number): boolean
static napi_value SetStandardButtonsAlpha(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    double alpha = 1.0;
    if (argc > 1) napi_get_value_double(env, argv[1], &alpha);
    bool ok = false;
    NSWindow* w = argc > 0 ? WindowFromHandle(env, argv[0]) : nil;
    if (w) {
        for (NSWindowButton kind : kButtons) {
            NSButton* b = [w standardWindowButton:kind];
            if (b) {
                b.alphaValue = alpha;
                ok = true;
            }
        }
    }
    napi_value result;
    napi_get_boolean(env, ok, &result);
    return result;
}

// standardButtonFrames(handle: Buffer): {x,y,width,height}[] in window
// content coordinates from the TOP-left (the DOM's coordinate system), so the
// renderer can pixel-align its balls with whatever AppKit actually laid out.
static napi_value StandardButtonFrames(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    napi_value arr;
    napi_create_array(env, &arr);
    NSWindow* w = argc > 0 ? WindowFromHandle(env, argv[0]) : nil;
    if (!w) return arr;
    NSView* content = w.contentView;
    uint32_t i = 0;
    for (NSWindowButton kind : kButtons) {
        NSButton* b = [w standardWindowButton:kind];
        if (!b) continue;
        NSRect r = [b convertRect:b.bounds toView:nil];  // window base coords (bottom-left origin)
        CGFloat winH = w.frame.size.height;
        (void)content;
        napi_value obj, v;
        napi_create_object(env, &obj);
        napi_create_double(env, r.origin.x, &v);
        napi_set_named_property(env, obj, "x", v);
        napi_create_double(env, winH - r.origin.y - r.size.height, &v);
        napi_set_named_property(env, obj, "y", v);
        napi_create_double(env, r.size.width, &v);
        napi_set_named_property(env, obj, "width", v);
        napi_create_double(env, r.size.height, &v);
        napi_set_named_property(env, obj, "height", v);
        napi_set_element(env, arr, i++, obj);
    }
    return arr;
}

// setStandardButtonFrames(handle: Buffer, rects: {x,y,width,height}[]):
// boolean — move/resize the three buttons to the given content-coordinate
// rects (TOP-left origin), i.e. exactly onto the DOM-drawn balls, whatever
// size the renderer's density setting gives them. Electron's own
// WindowButtonsProxy re-lays the buttons out on resize, so the caller
// re-applies after such events.
static napi_value SetStandardButtonFrames(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    bool ok = false;
    NSWindow* w = argc > 0 ? WindowFromHandle(env, argv[0]) : nil;
    bool isArray = false;
    if (w && argc > 1 && napi_is_array(env, argv[1], &isArray) == napi_ok && isArray) {
        uint32_t n = 0;
        napi_get_array_length(env, argv[1], &n);
        CGFloat winH = w.frame.size.height;
        for (uint32_t i = 0; i < n && i < 3; i++) {
            napi_value obj;
            napi_get_element(env, argv[1], i, &obj);
            double x = 0, y = 0, width = 0, height = 0;
            napi_value v;
            if (napi_get_named_property(env, obj, "x", &v) == napi_ok) napi_get_value_double(env, v, &x);
            if (napi_get_named_property(env, obj, "y", &v) == napi_ok) napi_get_value_double(env, v, &y);
            if (napi_get_named_property(env, obj, "width", &v) == napi_ok) napi_get_value_double(env, v, &width);
            if (napi_get_named_property(env, obj, "height", &v) == napi_ok) napi_get_value_double(env, v, &height);
            if (width <= 0 || height <= 0) continue;
            NSButton* b = [w standardWindowButton:kButtons[i]];
            if (!b || !b.superview) continue;
            NSRect base = NSMakeRect(x, winH - y - height, width, height);  // window base coords
            NSRect inSuper = [b.superview convertRect:base fromView:nil];
            [b setFrame:inSuper];
            ok = true;
        }
    }
    napi_value result;
    napi_get_boolean(env, ok, &result);
    return result;
}

// isMouseOverStandardButtons(handle: Buffer): boolean — true while the cursor
// is inside any of the three buttons (AppKit's own group-hover trigger area),
// so the DOM can mirror the native "glyphs appear on hover" behaviour.
static napi_value IsMouseOverStandardButtons(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    bool over = false;
    NSWindow* w = argc > 0 ? WindowFromHandle(env, argv[0]) : nil;
    if (w && w.isVisible) {
        NSPoint p = [w mouseLocationOutsideOfEventStream];
        for (NSWindowButton kind : kButtons) {
            NSButton* b = [w standardWindowButton:kind];
            if (!b || b.isHidden) continue;
            NSRect r = [b convertRect:b.bounds toView:nil];
            if (NSPointInRect(p, NSInsetRect(r, -1, -1))) {
                over = true;
                break;
            }
        }
    }
    napi_value result;
    napi_get_boolean(env, over, &result);
    return result;
}

// showTilingMenu(handle: Buffer, x: number, y: number): boolean — pops the
// window's own tiling menu (the one behind the zoom button's popover;
// private -[NSWindow _windowTilingMenu]) at a point given in content
// coordinates from the TOP-left. Lets a right-click on the DOM-drawn green
// ball open the genuine system menu even where AppKit itself has no
// right-click affordance. Fails soft (false) if the private method is gone.
static napi_value ShowTilingMenu(napi_env env, napi_callback_info info) {
    size_t argc = 3;
    napi_value argv[3];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    bool ok = false;
    NSWindow* w = argc > 0 ? WindowFromHandle(env, argv[0]) : nil;
    double x = 0, y = 0;
    if (argc > 1) napi_get_value_double(env, argv[1], &x);
    if (argc > 2) napi_get_value_double(env, argv[2], &y);
    SEL sel = NSSelectorFromString(@"_windowTilingMenu");
    if (w && [w respondsToSelector:sel]) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Warc-performSelector-leaks"
        NSMenu* menu = [w performSelector:sel];
#pragma clang diagnostic pop
        NSView* content = w.contentView;
        if ([menu isKindOfClass:[NSMenu class]] && content) {
            NSPoint p = NSMakePoint(x, content.bounds.size.height - y);  // flip to AppKit's bottom-left origin
            if (content.isFlipped) p.y = y;
            // Deferred so the JS turn that handled the right-click finishes
            // before AppKit runs its (modal) menu tracking loop.
            dispatch_async(dispatch_get_main_queue(), ^{
                [menu popUpMenuPositioningItem:nil atLocation:p inView:content];
            });
            ok = true;
        }
    }
    napi_value result;
    napi_get_boolean(env, ok, &result);
    return result;
}

// installRightClickTilingMenu(handle: Buffer): boolean — a local event
// monitor that turns a right-click on any of the (transparent) standard
// buttons into the window's tiling menu, popped at the click. Guarantees the
// "right-click the green ball → system arrangement menu" contract on every
// macOS version instead of depending on whether AppKit itself binds the
// secondary click. Left clicks and hover still reach the real buttons.
static NSMutableDictionary<NSValue*, id>* gRightClickMonitors = nil;

static napi_value InstallRightClickTilingMenu(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    NSWindow* w = argc > 0 ? WindowFromHandle(env, argv[0]) : nil;
    bool ok = false;
    if (w) {
        if (!gRightClickMonitors) gRightClickMonitors = [NSMutableDictionary dictionary];
        NSValue* key = [NSValue valueWithNonretainedObject:w];
        if (gRightClickMonitors[key]) {
            ok = true;
        } else {
            __weak NSWindow* weakWindow = w;
            id monitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskRightMouseDown
                                                               handler:^NSEvent*(NSEvent* event) {
                                                                   NSWindow* win = weakWindow;
                                                                   if (!win || event.window != win) return event;
                                                                   NSPoint p = event.locationInWindow;
                                                                   for (NSWindowButton kind : kButtons) {
                                                                       NSButton* b = [win standardWindowButton:kind];
                                                                       if (!b || b.isHidden) continue;
                                                                       if (!NSPointInRect(p, [b convertRect:b.bounds toView:nil])) continue;
                                                                       SEL sel = NSSelectorFromString(@"_windowTilingMenu");
                                                                       if (![win respondsToSelector:sel]) return event;
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Warc-performSelector-leaks"
                                                                       NSMenu* menu = [win performSelector:sel];
#pragma clang diagnostic pop
                                                                       NSView* content = win.contentView;
                                                                       if (![menu isKindOfClass:[NSMenu class]] || !content) return event;
                                                                       NSPoint cp = [content convertPoint:p fromView:nil];
                                                                       dispatch_async(dispatch_get_main_queue(), ^{
                                                                           [menu popUpMenuPositioningItem:nil atLocation:cp inView:content];
                                                                       });
                                                                       return nil;  // swallowed: the menu is the response
                                                                   }
                                                                   return event;
                                                               }];
            if (monitor) {
                gRightClickMonitors[key] = monitor;
                ok = true;
            }
        }
    }
    napi_value result;
    napi_get_boolean(env, ok, &result);
    return result;
}

// removeRightClickTilingMenu(handle: Buffer): void
static napi_value RemoveRightClickTilingMenu(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    NSWindow* w = argc > 0 ? WindowFromHandle(env, argv[0]) : nil;
    if (w && gRightClickMonitors) {
        NSValue* key = [NSValue valueWithNonretainedObject:w];
        id monitor = gRightClickMonitors[key];
        if (monitor) {
            [NSEvent removeMonitor:monitor];
            [gRightClickMonitors removeObjectForKey:key];
        }
    }
    napi_value undef;
    napi_get_undefined(env, &undef);
    return undef;
}

static napi_value Init(napi_env env, napi_value exports) {
    napi_property_descriptor props[] = {
        {"setStandardButtonsAlpha", nullptr, SetStandardButtonsAlpha, nullptr, nullptr, nullptr, napi_enumerable, nullptr},
        {"standardButtonFrames", nullptr, StandardButtonFrames, nullptr, nullptr, nullptr, napi_enumerable, nullptr},
        {"setStandardButtonFrames", nullptr, SetStandardButtonFrames, nullptr, nullptr, nullptr, napi_enumerable, nullptr},
        {"isMouseOverStandardButtons", nullptr, IsMouseOverStandardButtons, nullptr, nullptr, nullptr, napi_enumerable, nullptr},
        {"showTilingMenu", nullptr, ShowTilingMenu, nullptr, nullptr, nullptr, napi_enumerable, nullptr},
        {"installRightClickTilingMenu", nullptr, InstallRightClickTilingMenu, nullptr, nullptr, nullptr, napi_enumerable, nullptr},
        {"removeRightClickTilingMenu", nullptr, RemoveRightClickTilingMenu, nullptr, nullptr, nullptr, napi_enumerable, nullptr},
    };
    napi_define_properties(env, exports, sizeof(props) / sizeof(props[0]), props);
    return exports;
}

NAPI_MODULE(alma_macos_window, Init)
