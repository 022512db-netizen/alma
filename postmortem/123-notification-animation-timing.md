# Postmortem: 原生通知入场退场动画与显示时序异常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-123 |
| **严重级别** | P2 - 高优先级（核心交互体验异常，功能可用但明显影响可感知质量） |
| **影响范围** | 所有使用 macOS 原生通知（toast）的用户，尤其是首次启动后的第一条通知、通知入场/退场动画、短消息布局、以及通知卡片上的拖拽关闭交互 |
| **发生时间** | 2026-05-08 00:48 ~ 2026-05-08 15:33 |
| **持续时间** | 约 14 小时 45 分钟 |
| **修复 Commits** | 5 个 |

## 事故描述

在 macOS 原生通知系统中，通知卡片的入场动画、退场动画、首次显示时序以及交互行为存在一组相互关联的问题。用户可观察到的现象包括：通知“毛玻璃卡片框架”先出现，而文字内容明显滞后；某些情况下动画几乎不可见，通知像“僵硬地”直接出现；关闭通知时，文本先消失而背景/毛玻璃层后消失，形成分裂感；首次启动应用后的第一条通知还可能出现“空白窗口先出现，1~2 秒后文本才弹出”的严重首帧闪烁；此外，用户横向拖拽通知时，WKWebView 会优先触发文本选择而不是拖拽关闭。

该问题并非单点缺陷，而是一个**跨层级动画与渲染时钟失配**问题：CSS 动画运行在 WKWebView 内部，窗口透明度和位置动画运行在 AppKit 原生层，两套时钟分别启动、分别合成；再叠加 WKWebView 在宿主窗口 `alphaValue=0` 时的不可见窗口合成优化、冷启动时 WebKit 进程和首帧合成未完成等因素，最终导致用户看到“框架、阴影、毛玻璃、文字、交互”之间不同步的视觉结果。问题影响通知系统的整体质感与可预测性，属于高频、强感知的 P2 体验事故。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-08 00:48 | fix(notifications): polish toast — silky entrance, button-label CTA, tighter card | `f1c1899a` |
| 2026-05-08 01:00 | fix(notifications): synchronise CSS + native entrance, shorter card | `c1a84ef1` |
| 2026-05-08 01:04 | fix(notifications): trigger CSS entrance from inline JS, add visible motion | `ce91f6ef` |
| 2026-05-08 01:12 | fix(notifications): drive entrance + exit animations from native side | `4dcda1fe` |
| 2026-05-08 15:33 | fix(notifications): kill first-toast empty-window flash + suppress text selection | `85843eb5` |

## 根因分析

### 核心问题：CSS 动画时钟与原生窗口动画时钟分离，且宿主窗口不可见时 WebKit 动画不可靠

本次事故的根因不是单纯的“参数调得不对”，而是架构层面对动画执行位置的选择不正确：

1. **卡片外框/毛玻璃/阴影** 属于原生 `NSWindow` / `NSVisualEffectView` 合成层；
2. **正文/标题/CTA** 属于 `WKWebView` 内部 DOM/CSS 合成层；
3. 两者分别由 **AppKit 动画** 和 **CSS 动画** 驱动；
4. `WKWebView` 在宿主窗口 `alphaValue=0` 时，CSS 动画即使“开始计时”，也未必真正按用户可见方式绘制；
5. 首次通知还会受到 WebKit 内容进程、GPU 进程、首帧提交尚未完成的影响。

因此，最初尝试通过“同步 duration/easing”修复问题并不充分；即使两边设置相同动画曲线，也不能保证它们在**同一时刻、同一可见阶段、同一合成平面**中开始和结束。

---

### 问题 1: 使用 CSS 驱动内容入场，而原生窗口单独淡入，导致“卡片先出现、文字后出现”

**文件**: `electron/native/alma-notifications/assets/toast.html`  
**文件**: `electron/native/alma-notifications/src/addon.mm`

**问题**：最初版本中，通知卡片的框架透明度由原生窗口 `alphaValue` 驱动，而内部 `.content` 通过 CSS keyframes 单独做位移/缩放/透明度动画。两者虽都意图表现“统一入场”，但实际开始时间不同：CSS 动画可能在 WKWebView 首帧时就启动，而原生动画是在 `'ready'` 事件到达 addon 后才开始。结果是用户看到毛玻璃框架先到位，文字晚几帧甚至更久才出现。

```typescript
// 问题代码
animation: alma-content-spring 360ms cubic-bezier(0.34, 1.56, 0.64, 1) backwards;

@keyframes alma-content-spring {
    from { transform: translateY(-18px) scale(0.6); }
    to   { transform: translateY(0) scale(1); }
}
```

```objective-c
// 问题代码
[NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
    ctx.duration = 0.08;
    win.animator.alphaValue = 1.0;
} completionHandler:nil];
```

**修复**：首先尝试统一两侧动画曲线和时长，将窗口 `alphaValue` 与 `.content` 的 opacity/translate/scale 调整为相同的 420ms 和 easing 曲线，使视觉上更一致。

```typescript
// 修复代码
animation: alma-content-enter 420ms cubic-bezier(0.22, 1, 0.36, 1) backwards;

@keyframes alma-content-enter {
    from {
        opacity: 0;
        transform: translateY(-6px) scale(0.985);
    }
    to {
        opacity: 1;
        transform: translateY(0) scale(1);
    }
}
```

```objective-c
// 修复代码
[NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
    ctx.duration = 0.42;
    ctx.timingFunction =
        [CAMediaTimingFunction functionWithControlPoints:0.22f :1.0f :0.36f :1.0f];
    win.animator.alphaValue = 1.0;
} completionHandler:nil];
```

**分析**：这是一次“视觉参数层”的修正，但并未解决根因。问题不是单纯 easing 不同，而是动画起点不在同一个可见时间基准上。

---

### 问题 2: CSS 动画在 WKWebView 首帧即启动，原生动画在 ready 事件后启动，导致两套时钟错位

**文件**: `electron/native/alma-notifications/assets/toast.html`  
**文件**: `electron/native/alma-notifications/src/addon.mm`

**问题**：后续定位确认，`.content` 的 CSS 动画由于 `backwards` fill-mode，会从 WebView 首次 paint 时就进入动画，而原生窗口的淡入直到 native 收到 `'ready'` 才开始。即使两者 duration 一样，起跑线不同，仍会出现“框先出，文后到”的错位。

```typescript
// 问题代码
.content {
    position: relative;
    height: 100%;
    display: flex;
    flex-direction: column;
    padding: 16px;
    box-sizing: border-box;
    transform-origin: top center;
    animation: alma-content-enter 420ms cubic-bezier(0.22, 1, 0.36, 1) backwards;
}
@keyframes alma-content-enter {
    from {
        opacity: 0;
        transform: translateY(-6px) scale(0.985);
    }
    to {
        opacity: 1;
        transform: translateY(0) scale(1);
    }
}
```

**修复**：将 `.content` 改为静态停留在动画起始态，只有在 native 侧通过 `evaluateJavaScript` 添加 `.entering` class 后才开始动画；同时 native 在同一 runloop tick 中启动窗口 alpha 动画，尽量让两个时钟同步起跑。

```typescript
// 修复代码
.content {
    position: relative;
    height: 100%;
    display: flex;
    flex-direction: column;
    padding: 16px;
    box-sizing: border-box;
    transform-origin: top center;
    opacity: 0;
    transform: translateY(-10px);
}
.content.entering {
    animation: alma-content-enter 500ms cubic-bezier(0.16, 1, 0.3, 1) forwards;
}
@keyframes alma-content-enter {
    to {
        opacity: 1;
        transform: translateY(0);
    }
}
```

```objective-c
// 修复代码
[win.webView evaluateJavaScript:
    @"document.querySelector('.content').classList.add('entering');"
    completionHandler:nil];
[NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
    ctx.duration = 0.5;
    ctx.timingFunction =
        [CAMediaTimingFunction functionWithControlPoints:0.16f :1.0f :0.3f :1.0f];
    win.animator.alphaValue = 1.0;
} completionHandler:nil];
```

**分析**：该修复开始从“统一参数”走向“统一触发时机”，方向正确，但仍受制于跨进程 `evaluateJavaScript` 调用延迟。也就是说，两个时钟更接近了，但仍不是原子级同步。

---

### 问题 3: 通过 native evaluateJavaScript 触发 CSS 动画仍存在额外队列延迟，导致“动画像没播”

**文件**: `electron/native/alma-notifications/assets/toast.html`  
**文件**: `electron/native/alma-notifications/src/addon.mm`

**问题**：将 class 注入放在 native 侧 `evaluateJavaScript` 后，虽然比自动启动更可控，但又引入了新的 IPC/跨层调度延迟。用户反馈通知出现仍然“很僵硬，没有动画”，本质是 class 添加到达页面时，窗口可能已经开始变得可见，导致动画的起始段被吞掉。

```objective-c
// 问题代码
[win.webView evaluateJavaScript:
    @"document.querySelector('.content').classList.add('entering');"
    completionHandler:nil];
[NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
    ctx.duration = 0.5;
    ctx.timingFunction =
        [CAMediaTimingFunction functionWithControlPoints:0.16f :1.0f :0.3f :1.0f];
    win.animator.alphaValue = 1.0;
} completionHandler:nil];
```

**修复**：将 `.entering` 的添加移回页面内联 JS，在发送 `'ready'` 事件之前就立即设置 class。这样 CSS 动画时钟在页面内部启动，native 在收到 `'ready'` 后立即开始窗口 alpha 动画，两者时间差缩小到近乎 1ms 级别。同时增大位移、加入轻微缩放，并延长时长，让动画更可见。

```typescript
// 修复代码
.content {
    position: relative;
    height: 100%;
    display: flex;
    flex-direction: column;
    padding: 16px;
    box-sizing: border-box;
    transform-origin: top center;
    opacity: 0;
    transform: translateY(-18px) scale(0.96);
}
.content.entering {
    animation: alma-content-enter 600ms cubic-bezier(0.16, 1, 0.3, 1) forwards;
}
@keyframes alma-content-enter {
    to {
        opacity: 1;
        transform: translateY(0) scale(1);
    }
}
```

```javascript
// 修复代码
var contentEl = document.querySelector('.content');
if (contentEl) contentEl.classList.add('entering');
Promise.resolve().then(function () { post('ready'); });
```

```objective-c
// 修复代码
[NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
    ctx.duration = 0.6;
    ctx.timingFunction =
        [CAMediaTimingFunction functionWithControlPoints:0.16f :1.0f :0.3f :1.0f];
    win.animator.alphaValue = 1.0;
} completionHandler:nil];
```

**分析**：这一步基本消除了“谁先触发”的问题，但仍没有解决更深的限制：**即使 CSS 动画已按时启动，宿主窗口不可见时，WKWebView 并不保证动画会被用户看到。**

---

### 问题 4: 在 `alphaValue=0` 的宿主窗口中依赖 CSS 动画，WebKit 可能已完成动画但用户完全看不到

**文件**: `electron/native/alma-notifications/assets/toast.html`  
**文件**: `electron/native/alma-notifications/src/addon.mm`  
**文件**: `electron/notifications-native-mac.ts`

**问题**：这是本次事故最关键的根因。CSS 动画运行在 WKWebView 内，而宿主 `NSWindow` 在 reveal 期间初始是 `alphaValue=0`。WebKit 在不可见窗口中可能会继续推进动画时钟，但不保证逐帧可视化提交。当窗口真正对用户可见时，CSS 动画可能已经过半甚至结束，于是用户感知到“没有动画，直接到终态”。

同时，退场时也存在合成层乘法效应：如果 CSS 把 `.card` 从 `opacity:1→0`，native 也把窗口 `alphaValue:1→0`，那么 WebView 内容的有效透明度是两者相乘，会比毛玻璃背景消失得更快，导致“文字先消失、背景后消失”。

```typescript
// 问题代码
.content.entering {
    animation: alma-content-enter 600ms cubic-bezier(0.16, 1, 0.3, 1) forwards;
}

.card.fading {
    animation: alma-card-fade-out 200ms cubic-bezier(0.4, 0, 1, 1) forwards;
}
.card.fading .content {
    animation: alma-content-slide-out 200ms cubic-bezier(0.4, 0, 1, 1) forwards;
}
@keyframes alma-card-fade-out {
    from { opacity: 1; }
    to   { opacity: 0; }
}
@keyframes alma-content-slide-out {
    from { transform: translateX(0); }
    to   { transform: translateX(440px); }
}
```

```javascript
// 问题代码
window.__toastFadeOut = function () {
    card.classList.add('fading');
};
```

```objective-c
// 问题代码
[win.webView evaluateJavaScript:@"window.__toastFadeOut && window.__toastFadeOut();"
               completionHandler:nil];
[NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
    ctx.duration = 0.2;
    win.animator.alphaValue = 0.0;
} completionHandler:nil];
```

**修复**：彻底放弃在 WKWebView 内做入场/退场动画，改为**全部由原生 AppKit 驱动整个 NSWindow 的 frame 和 alphaValue**。这样毛玻璃、阴影、WebView 内容在同一个 Cocoa 合成层中同步移动、同步淡入淡出，不再存在“框和文字不同步”或“文本先消失”的问题。TS 层的 `FADE_OUT_MS` 也同步改为 250ms，以等待原生退场动画完成后再 close。

```typescript
// 修复代码
.content {
    position: relative;
    height: 100%;
    display: flex;
    flex-direction: column;
    padding: 16px;
    box-sizing: border-box;
}
```

```objective-c
// 修复代码 - 入场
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
```

```objective-c
// 修复代码 - 退场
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
```

```typescript
// 修复代码
const FADE_OUT_MS = 250;
```

**分析**：这是本次事故的真正主修复。核心经验是：**跨合成层的同步动画不应依赖“看起来差不多同时启动”，而应统一到同一渲染层执行。**

---

### 问题 5: 首次通知冷启动时，WebKit 进程与首帧合成未完成，导致“空白窗口先出现、内容后到”

**文件**: `electron/native/alma-notifications/src/addon.mm`

**问题**：即使将动画都放到原生侧，首次通知仍可能出现“空白卡片先显示，文字 1~2 秒后才出来”。根因是 WebKit 冷启动成本：每个 toast 的 `WKWebView` 使用新的 `nonPersistentDataStore`，会触发内容进程、网络进程、GPU 进程重新准备。`'ready'` 仅表示页面脚本已执行到某个阶段，并不等于**首帧已完成提交**。因此 reveal 时窗口表面可能还没有真实内容。

```objective-c
// 问题代码
WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
cfg.websiteDataStore = [WKWebsiteDataStore nonPersistentDataStore];
WKWebView *w = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, 1, 1) configuration:cfg];
[w loadHTMLString:@"<!doctype html><meta charset=utf-8>" baseURL:nil];
dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.5 * NSEC_PER_SEC)),
               dispatch_get_main_queue(), ^{
                   [w stopLoading];
               });
```

```objective-c
// 问题代码
config.websiteDataStore      = [WKWebsiteDataStore nonPersistentDataStore];
```

```objective-c
// 问题代码
static void NativeReveal(NSString *toastId) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win) return;
        NSString *presentedId = [toastId copy];
        if (!web) {
            PerformRevealAnimation(win, presentedId);
            return;
        }
    });
}
```

**修复**：引入全局共享的 `WKWebsiteDataStore`，并保留一个生命周期贯穿全应用的预热 `WKWebView`。预热阶段使用 stub HTML，并通过 `takeSnapshotWithConfiguration` 强制 WebKit 完成一次真实首帧提交，确保后续通知复用同一套 WebContent/GPU/Networking 进程。真正 reveal 前，再次对该 toast 的 `WKWebView` 做 snapshot，以确保待显示窗口的表面已完成绘制，然后才执行原生 reveal 动画。

```objective-c
// 修复代码
static WKWebsiteDataStore *_sharedToastDataStore = nil;
static WKWebView *_prewarmWebView = nil;

static WKWebsiteDataStore *EnsureSharedDataStore(void) {
    if (!_sharedToastDataStore) {
        _sharedToastDataStore = [WKWebsiteDataStore nonPersistentDataStore];
    }
    return _sharedToastDataStore;
}
```

```objective-c
// 修复代码
static void NativePrewarm(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (_prewarmWebView) return;
        WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
        cfg.websiteDataStore = EnsureSharedDataStore();
        _prewarmWebView = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, 1, 1) configuration:cfg];
        [_prewarmWebView loadHTMLString:PrewarmHTML() baseURL:nil];
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.6 * NSEC_PER_SEC)),
                       dispatch_get_main_queue(), ^{
            if (!_prewarmWebView) return;
            WKSnapshotConfiguration *snapCfg = [[WKSnapshotConfiguration alloc] init];
            [_prewarmWebView takeSnapshotWithConfiguration:snapCfg
                                          completionHandler:^(NSImage *img, NSError *err) {
                (void)img; (void)err;
            }];
        });
    });
}
```

```objective-c
// 修复代码
config.websiteDataStore      = EnsureSharedDataStore();
```

```objective-c
// 修复代码
WKSnapshotConfiguration *snapCfg = [[WKSnapshotConfiguration alloc] init];
[web takeSnapshotWithConfiguration:snapCfg
                  completionHandler:^(NSImage *img, NSError *err) {
    (void)img; (void)err;
    if (_toastWindows[[presentedId copy]] != win) return;
    PerformRevealAnimation(win, presentedId);
}];
```

**分析**：这里暴露了另一个重要认知偏差：**“DOM ready” 不等于 “首帧可见”**。对于 WebKit 宿主视图，真正安全的可见性信号是绘制管线已提交，而本次通过 snapshot 这一副作用手段强制保证了这一点。

---

### 问题 6: 拖拽关闭被文本选择抢占，导致通知卡片交互不稳定

**文件**: `electron/native/alma-notifications/assets/toast.html`

**问题**：在通知标题或正文区域横向拖拽时，WKWebView 会尝试启动文本选择，导致 `.card` 上的拖拽关闭逻辑无法稳定触发。尤其在 Safari/WebKit 环境中，仅设置 `user-select: none` 不足以完全阻止选择行为。

```typescript
// 问题代码
* { margin: 0; padding: 0; box-sizing: border-box; }

html, body {
    background: transparent;
    height: 100%;
    overflow: hidden;
    user-select: none;
    cursor: default;
}
```

```javascript
// 问题代码
if (e.target.closest && e.target.closest('button')) return;
swipeStartX = e.clientX;
swipeLastDx = 0;
swipeDidDrag = false;
```

**修复**：在全局样式中加入 `-webkit-user-select: none`、`-webkit-touch-callout: none`、`-webkit-user-drag: none`，并在拖拽开始的 `mousedown` 中显式 `preventDefault()`，双重阻止 WebKit 的原生选择与拖拽行为。

```typescript
// 修复代码
* {
    margin: 0; padding: 0; box-sizing: border-box;
    -webkit-user-select: none;
    user-select: none;
    -webkit-touch-callout: none;
    -webkit-user-drag: none;
}
```

```javascript
// 修复代码
if (e.target.closest && e.target.closest('button')) return;
e.preventDefault();
swipeStartX = e.clientX;
swipeLastDx = 0;
swipeDidDrag = false;
```

**分析**：这是一个典型的 WebView 嵌入式交互问题。视觉已修复后，交互缺陷会变得更显眼，因此也需要在同一事故中补齐。

---

### 问题 7: 卡片尺寸与原生窗口容器尺寸多处定义，调优期间容易失配

**文件**: `electron/native/alma-notifications/assets/toast.html`  
**文件**: `electron/native/alma-notifications/src/addon.mm`  
**文件**: `electron/notifications-native-mac.ts`

**问题**：通知可见卡片高度同时存在于 HTML/CSS、原生 addon 常量、TypeScript wrapper 面板尺寸中。调优期间高度经历了 `110 → 115 → 110`，wrapper 的 `PANEL_HEIGHT` 也在 `180 ↔ 185` 间调整。如果这些值未同步，会造成毛玻璃层对齐错误、阴影被裁切、或底部缓冲空间不足。

```typescript
// 问题代码
height: 110px;
```

```objective-c
// 问题代码
static const CGFloat kCardHeight = 110.0;
```

```typescript
// 问题代码
const PANEL_HEIGHT = 180;
```

**修复**：在调优过程中同步更新三处值，最终统一回 110 / 180，并在注释中明确“必须匹配 addon.mm 中的 kCardHeight”。

```typescript
// 修复代码
height: 110px;
```

```objective-c
// 修复代码
static const CGFloat kCardHeight = 110.0;
```

```typescript
// 修复代码
const PANEL_HEIGHT = 180;
```

**分析**：这不是直接造成“时序异常”的根因，但它放大了视觉不协调，且说明当前通知系统存在跨语言常量重复定义的问题，维护风险较高。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `f1c1899a` | fix(notifications): polish toast — silky entrance, button-label CTA, tighter card |
| `c1a84ef1` | fix(notifications): synchronise CSS + native entrance, shorter card |
| `ce91f6ef` | fix(notifications): trigger CSS entrance from inline JS, add visible motion |
| `4dcda1fe` | fix(notifications): drive entrance + exit animations from native side |
| `85843eb5` | fix(notifications): kill first-toast empty-window flash + suppress text selection |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **入场动画异常** | 高 | 通知卡片可能“僵硬出现”，或毛玻璃/外框先出现，文字内容明显滞后 |
| **退场动画分裂** | 高 | 关闭通知时，文本先消失、背景后消失，视觉上像两个对象分别退出 |
| **首次通知空白闪烁** | 高 | 首次启动后的第一条通知可能先显示空白窗口，1~2 秒后内容才出现 |
| **布局观感不佳** | 中 | 短消息时卡片高度显得过高，CTA 与正文的相对位置不稳定，底部留白不自然 |
| **交互失败/误触** | 中 | 横向拖拽关闭通知时，可能触发文本选择而非 swipe dismiss |
| **一致性下降** | 中 | 不同机器、冷启动/热启动状态下通知表现不一致，降低用户对原生通知可靠性的信任 |

## 经验教训

### 1. 不要在不同合成层之间“猜测同步”，应尽量统一到同一动画执行层

本次问题最核心的经验是：当一个视觉对象由 `NSWindow`、`NSVisualEffectView`、`WKWebView` 三部分组成时，不应把其中一部分交给 CSS，另一部分交给 AppKit，再期望通过相同 duration 和 easing 获得一致结果。只要它们不在同一合成层，时钟、提交、可见性和透明度叠加就可能失配。

**行动项**: 建立通知动画设计规范：涉及窗口级透明度、位置、毛玻璃效果的动画必须优先由 native 统一驱动。

### 2. “ready” 不等于“用户可见”，首帧提交必须有明确保证

页面 JS 能执行、DOM 已构建，并不代表 WebKit 已将内容提交到最终可显示的 layer tree。对嵌入式 WebView 而言，首帧是否真正完成绘制需要额外验证。首次通知的空白闪烁正是把“脚本已准备好”误判成“内容已能显示”造成的。

**行动项**: 为所有 WebView 宿主 UI 建立可见性判定规范，必要时使用 snapshot / first-paint telemetry / compositor-ready 信号作为 reveal 前置条件。

### 3. 冷启动路径必须单独验证，预热策略应覆盖进程、缓存与合成管线

本次问题在热路径上不一定稳定重现，但在冷启动首条通知上非常明显，说明预热不仅要“加载一个 WebView”，还要真正触发 WebContent/GPU/首帧合成路径。仅创建对象或加载极简 HTML，并不能证明真实通知模板会无缝首显。

**行动项**: 增加“冷启动首条通知”专项测试，并将预热从“对象创建”升级为“完整模板近似渲染 + 首帧强制提交”。

### 4. WebView 内的原生交互冲突要做双重防御

文本选择、图片拖拽、默认手势行为常常会与自定义拖拽关闭冲突。仅靠 CSS 或仅靠 JS 通常都不够，尤其是在 WKWebView 这类宿主环境中，需要 CSS 与事件层同时约束。

**行动项**: 为 WebView 交互组件建立通用基线样式与事件模板，包括 `user-select`、`-webkit-user-drag`、`preventDefault()` 等防御配置。

## 预防措施

### 短期
- [ ] 为 macOS 原生通知增加冷启动/热启动两套集成测试，覆盖首条通知显示时序
- [ ] 为通知 reveal/dismiss 增加埋点，记录 `ready`、snapshot 完成、orderFront、presented 的时间差
- [ ] 增加视觉回归测试，验证入场/退场过程中框架、毛玻璃、正文是否同步
- [ ] 增加 swipe-to-dismiss 交互测试，确保标题/正文区域拖拽不会触发文本选择

### 长期
- [ ] 重构通知布局常量，消除 HTML / Objective-C++ / TypeScript 三处重复定义，改为单一配置源
- [ ] 建立 WebView 宿主组件的统一预热框架，覆盖数据存储、进程复用、首帧提交与资源缓存
- [ ] 为跨层动画制定架构原则：优先 native 一体化驱动，禁止窗口级与页面级动画混搭实现同一视觉效果
- [ ] 建立针对可访问性（Reduce Motion）与冷启动性能的专项验收清单

## 相关文档

- `electron/native/alma-notifications/assets/toast.html` - 通知卡片 HTML/CSS/内联交互脚本，包含 CTA 布局、动画样式、拖拽逻辑
- `electron/native/alma-notifications/src/addon.mm` - macOS 原生通知 addon，负责 WKWebView 创建、预热、窗口 reveal/dismiss 动画、snapshot 驱动首帧显示
- `electron/notifications-native-mac.ts` - Electron 侧 macOS 通知封装，负责面板尺寸、退场等待时长等封装逻辑