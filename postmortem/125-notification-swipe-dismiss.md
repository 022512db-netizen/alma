# Postmortem: 原生通知手势关闭交互问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-125 |
| **严重级别** | P3 - 中等（交互体验与可用性问题） |
| **影响范围** | macOS 原生通知（toast）功能的所有用户，尤其是首次收到通知、使用手势滑动关闭通知、或在通知正文文本区域上进行拖拽操作的用户 |
| **发生时间** | 2026-05-08 15:13 ~ 2026-05-08 15:33 |
| **持续时间** | 约 20 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故涉及 macOS 原生通知组件的多个交互缺陷，集中表现为“通知滑动关闭行为不自然”和“首次通知展示存在空白闪现”。具体来说：

1. **左滑关闭方向错误**：当用户将通知卡片向左拖动并越过关闭阈值后，原生关闭动画仍固定向右继续执行，导致卡片在消失前出现明显的“先向右弹回、再滑走”的违和感。
2. **缺少关闭阈值视觉反馈**：用户拖动通知时，界面没有明确提示何时已达到“松手即可关闭”的阈值，导致手势反馈弱、交互不确定。
3. **文本选择抢占拖拽手势**：当用户从通知标题或正文文本区域开始拖动时，WKWebView 会优先触发文本选择，而不是将事件交给卡片的滑动关闭逻辑，导致手势关闭失败或表现不稳定。
4. **首次通知空白闪现**：应用冷启动后第一次展示原生通知时，通知窗口可能先显示一个空白毛玻璃容器，1~2 秒后文字内容才出现，形成明显的“空卡片闪现”。

该问题不涉及数据安全或数据错误，但直接影响原生通知的可用性、视觉一致性和交互可信度。由于通知是高频、即时的 UI 反馈渠道，即使问题范围局限于特定平台和特定路径，也会显著影响用户对产品质量的感知。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-08 15:13 | 修复滑动关闭方向错误，增加滑动越阈值视觉提示，并清理无效的饱和度滤镜实现 | `4fbaa3f9` |
| 2026-05-08 15:33 | 修复首次通知空白窗口闪现，抑制文本选择对滑动手势的干扰 | `be38ab5e` |

## 根因分析

### 核心问题：原生窗口动画、Web 内容渲染与 WebKit 默认交互之间缺少统一的状态协调

此次事故并非单点错误，而是多个实现假设在真实用户交互下发生冲突：

- 原生关闭动画假设“所有关闭都应向右滑出”，没有考虑手势拖拽已经建立的方向状态。
- Web 层通知内容已“ready”并不等同于 WebKit 合成管线已经完成首次绘制，导致窗口可以先显示、内容后到达。
- 通知卡片的拖拽关闭逻辑建立在容器级鼠标事件上，但正文文本节点仍保留了 WebKit 的默认文本选择行为，导致事件被浏览器默认交互截获。
- 对视觉效果的部分实现依赖了 `NSVisualEffectView` 并不真正生效的渲染路径（`layer.backgroundFilters`），说明对原生视图与 Web/CSS 渲染模型之间的差异评估不足。

以下为具体问题拆解。

---

### 问题 1: 关闭动画未继承手势方向，导致左滑关闭时出现反向回弹

**文件**: `electron/native/alma-notifications/src/addon.mm`

**问题**：  
`NativeBeginDismiss` 在执行关闭动画时，无论用户之前是向左还是向右拖动通知卡片，都会固定将窗口向右移动 `80px`。这意味着如果用户已经把卡片拖到“rest origin”的左侧，并触发关闭，后续原生动画会先把卡片向右拉回，再继续淡出，从视觉上形成明显的“反向抽动”。

```typescript
// 问题代码
NSRect cur = win.frame;
NSRect target = NSMakeRect(cur.origin.x + 80.0,
                           cur.origin.y,
                           cur.size.width,
                           cur.size.height);
```

**修复**：  
修复后，关闭逻辑会读取当前窗口相对于 `restOriginX` 的位移，判断手势实际建立的关闭方向：

- 如果窗口已被拖到 `restOriginX` 左侧，则继续向左滑出；
- 否则保持原有的向右滑出逻辑（适用于点击关闭按钮、自动消失等非手势场景）。

这使原生关闭动画与用户拖拽路径保持一致，消除了方向反转造成的视觉违和。

```typescript
// 修复代码
NSRect cur = win.frame;
CGFloat swipeOffset = cur.origin.x - win.restOriginX;
CGFloat slideAmount = (swipeOffset < -1.0) ? -80.0 : 80.0;
NSRect target = NSMakeRect(cur.origin.x + slideAmount,
                           cur.origin.y,
                           cur.size.width,
                           cur.size.height);
```

---

### 问题 2: 滑动关闭缺少越阈值反馈，用户无法判断何时“已武装”为可关闭状态

**文件**: `electron/native/alma-notifications/assets/toast.html`

**问题**：  
在拖拽通知卡片时，前端逻辑会持续计算水平偏移 `dx`，但在越过关闭阈值 `SWIPE_COMMIT_PX` 后，界面没有任何显式反馈，用户只能凭经验判断“是否已经拖够距离”。这使得交互确认感较弱，尤其在短距离拖动与轻量动画的组合下更明显。

原实现只有位移计算和桥接消息上报，没有视觉“armed”状态：

```typescript
// 问题代码
var dx = e.clientX - swipeStartX;
swipeLastDx = dx;
if (Math.abs(dx) > 5) swipeDidDrag = true;
// Round to integer to keep the bridge string short.
post('swipe:' + Math.round(dx));
```

以及结束时也没有专门清理越阈值视觉状态：

```typescript
// 问题代码
function onSwipeEnd() {
    if (swipeStartX === null) return;
    swipeStartX = null;
    if (swipeDidDrag) {
        if (Math.abs(swipeLastDx) > SWIPE_COMMIT_PX) {
            post('swipe-dismiss');
```

**修复**：  
修复增加了一个显式的 `data-swipe-armed` 状态：

- 当 `|dx| > SWIPE_COMMIT_PX` 时，给 `.card` 设置 `data-swipe-armed="1"`；
- 未越阈值时移除该属性；
- 在 `swipeEnd` 时无论是否关闭都清理该状态；
- CSS 层对该状态下的 `.progress` 使用更强烈的 destructive 色彩，向用户明确表示“再松手就会关闭”。

```typescript
// 修复代码
var dx = e.clientX - swipeStartX;
swipeLastDx = dx;
if (Math.abs(dx) > 5) swipeDidDrag = true;
// Visual threshold cue: progress bar tints destructive
// once we've crossed the commit distance.
if (Math.abs(dx) > SWIPE_COMMIT_PX) {
    card.setAttribute('data-swipe-armed', '1');
} else {
    card.removeAttribute('data-swipe-armed');
}
// Round to integer to keep the bridge string short.
post('swipe:' + Math.round(dx));
```

```typescript
// 修复代码
function onSwipeEnd() {
    if (swipeStartX === null) return;
    swipeStartX = null;
    card.removeAttribute('data-swipe-armed');
    if (swipeDidDrag) {
        if (Math.abs(swipeLastDx) > SWIPE_COMMIT_PX) {
            post('swipe-dismiss');
```

```typescript
// 修复代码
.card[data-swipe-armed="1"] .progress {
    opacity: 0.36;
    background: var(--destructive, #d4423a);
}
```

---

### 问题 3: 文本节点默认可选择，导致滑动手势被 WebKit 的文本选择行为抢占

**文件**: `electron/native/alma-notifications/assets/toast.html`

**问题**：  
通知卡片的滑动关闭交互依赖 `.card` 容器上的鼠标拖拽逻辑。但标题、正文等文本区域处于 WKWebView 的标准文档流中，WebKit 默认允许文本选择。当用户从这些区域按下并横向拖动时，浏览器优先启动文本选择而非卡片滑动，表现为：

- 无法稳定触发 swipe dismiss；
- 某些情况下出现文本高亮或选择区域；
- 用户感知为“通知拖不动”或“手势有时失效”。

原始样式仅对 `html, body` 设置了 `user-select: none`，没有覆盖到所有元素，也缺少前缀属性及事件级防御：

```typescript
// 问题代码
* { margin: 0; padding: 0; box-sizing: border-box; }
```

```typescript
// 问题代码
html, body {
    background: transparent;
    height: 100%;
    overflow: hidden;
    user-select: none;
    cursor: default;
    font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "SF Pro", system-ui, sans-serif;
    -webkit-font-smoothing: antialiased;
```

同时，按下开始拖拽时没有阻止默认行为：

```typescript
// 问题代码
// walks up the DOM to find a <button>, returns null if not
// inside one.
if (e.target.closest && e.target.closest('button')) return;
swipeStartX = e.clientX;
swipeLastDx = 0;
swipeDidDrag = false;
```

**修复**：  
修复采用了“CSS 全局禁选 + 事件层 `preventDefault()`”的双保险方案：

1. 在 `* {}` 级别对所有元素统一设置：
   - `-webkit-user-select: none`
   - `user-select: none`
   - `-webkit-touch-callout: none`
   - `-webkit-user-drag: none`

2. 在拖拽开始时调用 `e.preventDefault()`，确保即便 WebKit 某些情况下仍尝试进行选择或拖拽，也会被显式阻断。

```typescript
// 修复代码
* {
    margin: 0; padding: 0; box-sizing: border-box;
    /* Belt-and-suspenders: WebKit honors `user-select: none` only
       when its prefixed sibling is also set, AND child nodes can
       inherit `text` from defaults — so we apply both globally.
       This is critical for swipe-to-dismiss: without it, dragging
       inside the title/message text starts a text selection
       instead of routing through our `.card` mousedown handler. */
    -webkit-user-select: none;
    user-select: none;
    -webkit-touch-callout: none;
    -webkit-user-drag: none;
}
```

```typescript
// 修复代码
html, body {
    background: transparent;
    height: 100%;
    overflow: hidden;
    cursor: default;
    font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "SF Pro", system-ui, sans-serif;
    -webkit-font-smoothing: antialiased;
```

```typescript
// 修复代码
// walks up the DOM to find a <button>, returns null if not
// inside one.
if (e.target.closest && e.target.closest('button')) return;
// Suppress the default mousedown behavior (text selection,
// image drag-start) so the drag belongs to us. CSS already
// sets user-select:none, but Safari/WKWebView can still
// initiate a selection without preventDefault.
e.preventDefault();
swipeStartX = e.clientX;
swipeLastDx = 0;
swipeDidDrag = false;
```

---

### 问题 4: 首次通知展示时，窗口先出现而 WebKit 内容尚未完成首次绘制，导致空白闪现

**文件**: `electron/native/alma-notifications/src/addon.mm`

**问题**：  
冷启动路径下，通知 WKWebView 的创建与展示存在两个根本性问题：

1. **每个通知使用独立的 `nonPersistentDataStore`**  
   这会迫使 WebKit 为每个 toast 重新准备 WebContent / GPU / Networking 相关进程，首次通知需要额外承担进程拉起与管线初始化成本。

2. **预热（prewarm）仅短暂创建一个 WebView 后释放**  
   虽然调用了 `loadHTMLString`，但没有真正保证合成器完成首次绘制，也没有保留预热实例使缓存和进程继续驻留。

原始预热与实例化代码如下：

```typescript
// 问题代码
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
```

```typescript
// 问题代码
config.websiteDataStore      = [WKWebsiteDataStore nonPersistentDataStore];
```

这导致“HTML/JS 已经开始加载”与“窗口表面已有可见内容”之间出现时间差。用户看到的是：原生毛玻璃卡片先淡入，文本内容 1~2 秒后才出现。

**修复**：  
修复方案分为两层。

#### 4.1 使用共享 `WKWebsiteDataStore`，并保留预热 WebView 常驻

新增全局共享数据存储和常驻预热 WebView：

```typescript
// 修复代码
static WKWebsiteDataStore *_sharedToastDataStore = nil;

// Prewarm webview is held for the lifetime of the app so its
// already-parsed CSS/JS/font cache stays resident.
static WKWebView *_prewarmWebView = nil;

static WKWebsiteDataStore *EnsureSharedDataStore(void) {
    if (!_sharedToastDataStore) {
        _sharedToastDataStore = [WKWebsiteDataStore nonPersistentDataStore];
    }
    return _sharedToastDataStore;
}
```

预热阶段不再创建后立即释放，而是：

- 使用共享的数据存储；
- 加载一个结构接近真实通知的 stub HTML；
- 在约 600ms 后主动调用 `takeSnapshotWithConfiguration`，强制 WebKit 完成首次绘制；
- 保留 `_prewarmWebView` 到应用生命周期结束，使相关进程、缓存和已解析资源持续驻留。

```typescript
// 修复代码
static NSString *PrewarmHTML(void) {
    return @"<!doctype html><html><head><meta charset=utf-8><style>"
            "body{margin:0;background:transparent;"
            "font-family:-apple-system,BlinkMacSystemFont,'SF Pro Text','SF Pro',system-ui,sans-serif;"
            "-webkit-font-smoothing:antialiased;}"
            ".card{position:absolute;top:36px;left:28px;width:360px;height:110px;"
            "border-radius:18px;background:rgba(255,255,255,0.5);}"
            "</style></head><body><div class='card'></div>"
            "<script>(function(){var s=document.createElement('div');"
            "s.style.cssText='display:flex;flex-direction:column;'; document.body.appendChild(s);"
            "}());</script></body></html>";
}
```

```typescript
// 修复代码
static void NativePrewarm(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (_prewarmWebView) return;  // idempotent
        WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
        cfg.websiteDataStore = EnsureSharedDataStore();
        _prewarmWebView = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, 1, 1) configuration:cfg];
        [_prewarmWebView loadHTMLString:PrewarmHTML() baseURL:nil];
        // Take a snapshot ~600ms in to force the compositor pipeline
        // to commit its first paint. Snapshot completion is the
        // signal that GPU process is up and the layer tree has been
        // realised; subsequent webview creations skip that cost.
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

同时，实际 toast 创建时也改为复用共享数据存储：

```typescript
// 修复代码
config.websiteDataStore      = EnsureSharedDataStore();
```

#### 4.2 在真正 reveal 前强制触发 snapshot，确保窗口显示前已有内容

原始 `NativeReveal` 会直接将窗口 `orderFrontRegardless` 并开始原生淡入/滑入动画：

```typescript
// 问题代码
NSRect rest = win.frame;
NSRect start = NSMakeRect(rest.origin.x,
                          rest.origin.y + 18.0,
                          rest.size.width,
                          rest.size.height);
[win setFrame:start display:NO];
[win orderFrontRegardless];
NSString *presentedId = [toastId copy];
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
    std::string idStr([presentedId UTF8String]);
    DispatchEventToJS(idStr, "presented");
}];
```

修复后，将“真正的 reveal 动画”抽到 `PerformRevealAnimation`，而 `NativeReveal` 先对当前 toast 的 `WKWebView` 调用 `takeSnapshotWithConfiguration`。只有在 snapshot 完成后，才执行窗口的 `orderFrontRegardless` 和动画。这保证了通知窗口在被用户看到前，其内容层已经完成首次 paint。

```typescript
// 修复代码
static void PerformRevealAnimation(AlmaToastWindow *win, NSString *presentedId);

static void NativeReveal(NSString *toastId) {
    dispatch_async(dispatch_get_main_queue(), ^{
        AlmaToastWindow *win = _toastWindows[toastId];
        if (!win) return;
        NSString *presentedId = [toastId copy];
        WKWebView *web = win.webView;
        if (!web) {
            PerformRevealAnimation(win, presentedId);
            return;
        }
        WKSnapshotConfiguration *snapCfg = [[WKSnapshotConfiguration alloc] init];
        [web takeSnapshotWithConfiguration:snapCfg
                          completionHandler:^(NSImage *img, NSError *err) {
            (void)img; (void)err;
            if (_toastWindows[[presentedId copy]] != win) return;
            PerformRevealAnimation(win, presentedId);
        }];
    });
}
```

```typescript
// 修复代码
static void PerformRevealAnimation(AlmaToastWindow *win, NSString *presentedId) {
    if (!win) return;
    NSRect rest = win.frame;
    NSRect start = NSMakeRect(rest.origin.x,
                              rest.origin.y + 18.0,
                              rest.size.width,
                              rest.size.height);
    [win setFrame:start display:NO];
    [win orderFrontRegardless];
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
        std::string idStr([presentedId UTF8String]);
        DispatchEventToJS(idStr, "presented");
    }];
}
```

---

### 问题 5: 对 `NSVisualEffectView` 渲染路径的错误假设，保留了无效的背景饱和度滤镜代码

**文件**: `electron/native/alma-notifications/src/addon.mm`

**问题**：  
原实现试图通过 `frost.layer.backgroundFilters` 注入 `CIColorControls` 的 saturation 滤镜，以模拟 Web 端 `backdrop-saturate` 的视觉效果。但 `NSVisualEffectView` 的实际渲染路径并不会按预期经过这条 layer filter 链，因此这段代码从效果上基本无意义，还会增加维护者对真实渲染机制的误判。

```typescript
// 问题代码
CIFilter *saturate = [CIFilter filterWithName:@"CIColorControls"];
[saturate setDefaults];
[saturate setValue:@(1.5) forKey:@"inputSaturation"];
if (saturate) {
    frost.layer.backgroundFilters = @[saturate];
}
```

**修复**：  
修复中直接移除了这段无效实现，回退为依赖 `NSVisualEffectView` 自身的 Popover material vibrancy 作为近似视觉方案。虽然这不是用户可见的“功能错误”，但属于与此次通知交互问题同时清理的实现偏差，有助于避免后续在错误抽象上继续迭代。

```typescript
// 修复代码
// (No saturation boost: NSVisualEffectView's render path
// bypasses `layer.backgroundFilters`, so the CIColorControls
// approach used by web `backdrop-saturate` doesn't translate.
// The Popover material's built-in vibrancy is the next-best
// approximation — and on a small toast card the difference
// from saturate(1.6) is visually marginal.)
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `4fbaa3f9` | fix(notifications): swipe direction-aware dismiss + threshold cue |
| `be38ab5e` | fix(notifications): kill first-toast empty-window flash + suppress text selection |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **手势关闭方向异常** | 中 | 左滑关闭时卡片会先向反方向回弹，再滑出消失，破坏交互自然性 |
| **手势关闭成功率下降** | 中 | 在标题或正文文本区域拖拽时，可能触发文本选择而不是关闭手势 |
| **首次通知展示空白闪现** | 中 | 冷启动后首次通知可能先显示空白毛玻璃卡片，文字内容延迟 1~2 秒出现 |
| **交互反馈不足** | 低 | 用户无法明确知道何时已拖过关闭阈值，导致操作不确定 |
| **视觉实现偏差** | 低 | 无效的饱和度滤镜代码增加维护复杂度，并可能误导后续调优 |

## 经验教训

### 1. 手势驱动的动画必须继承用户已建立的状态

当用户通过拖拽建立了明确的位移和方向后，后续的关闭、回弹、吸附等原生动画不能再依赖固定方向或固定目标。否则即使逻辑上“完成了关闭”，视觉上也会产生违和和不可信感。

**行动项**: 为所有手势驱动动画建立统一原则：退出动画必须基于当前位移、速度和方向计算目标状态，而不是硬编码默认方向。

### 2. “内容已 ready” 不等于 “内容已可见”

在 WebKit / WKWebView 场景下，HTML 加载、JS 执行、DOM ready、first paint、GPU layer tree 提交是不同阶段。若窗口展示时机绑定在过早阶段，用户就会看到“空壳先出现、内容后补上”的闪现问题。

**行动项**: 为所有原生 WebView 容器建立 reveal 前置条件规范，必要时通过 snapshot、paint acknowledgment 或等价机制确认首次绘制完成。

### 3. Web 默认行为会与自定义手势竞争，必须双层防御

仅在 CSS 上声明 `user-select: none` 往往不足以覆盖 WebKit 的全部默认交互路径。对于需要稳定接管鼠标/触摸拖拽的组件，应同时从样式和事件两个层面阻断默认行为。

**行动项**: 为所有自定义拖拽、滑动、排序类交互建立基线模板：全局禁选/禁拖 + `preventDefault()` + 明确的交互例外白名单（如按钮）。

### 4. 原生视图与 Web 渲染模型不能直接类比

Web 中可行的 CSS / filter 技术不一定能等价迁移到 AppKit 组件。将 `NSVisualEffectView` 当作可完全自定义的图层来处理，会导致“代码存在但效果并未真正落地”的假象。

**行动项**: 对跨栈视觉实现增加验证流程，所有原生视觉技巧必须有截图对比或运行时验证，而不是仅凭 API 可调用性判断生效。

## 预防措施

### 短期
- [ ] 为 macOS 原生通知补充手势交互测试用例，覆盖左滑、右滑、正文区域起手拖拽、越阈值松手等场景
- [ ] 为首次通知展示补充冷启动性能与首帧可见性测试，验证窗口显示前内容是否已完成绘制
- [ ] 为通知卡片增加交互日志，记录 swipe start / move / dismiss / cancel 与 snapshot 耗时

### 长期
- [ ] 重构原生通知 reveal 生命周期，建立“HTML 加载 → ready → first paint → reveal → presented”的明确状态机
- [ ] 建立 macOS 原生 UI 组件的预热规范，包括共享 `WKWebsiteDataStore`、WebView 生命周期管理和资源驻留策略
- [ ] 建立跨 Web/AppKit 视觉方案评审机制，避免依赖未被实际验证的滤镜或渲染路径
- [ ] 引入自动化回归测试，覆盖 WKWebView 默认行为对手势组件的干扰场景

## 相关文档

- `electron/native/alma-notifications/assets/toast.html` - 通知卡片的 HTML/CSS/前端手势逻辑
- `electron/native/alma-notifications/src/addon.mm` - macOS 原生通知窗口、WKWebView 生命周期、预热与 reveal/dismiss 动画实现
- `electron/notifications-native-mac.ts` - macOS 原生通知能力入口与桥接层调用代码