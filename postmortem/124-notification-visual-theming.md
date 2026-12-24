# Postmortem: 原生通知视觉样式与主题适配修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-124 |
| **严重级别** | P2 - 中等级别（功能可用但视觉表现、主题一致性与交互完整性受损） |
| **影响范围** | 所有使用 macOS 原生通知路径的用户，尤其是启用自定义主题 / base16 配色、依赖通知 CTA 颜色一致性、以及对通知视觉细节和提示音有预期的用户 |
| **发生时间** | 2026-05-07 20:31 ~ 2026-05-08 00:23 |
| **持续时间** | 约 3 小时 52 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

在 macOS 原生通知（native toast）方案落地后，通知 UI 出现了一组连续的视觉与主题适配问题，虽然不影响通知“能否弹出”这一基础功能，但显著影响了产品质感、主题一致性和用户感知质量。具体表现包括：

1. **通知初始渲染不透明**：toast 在出现的前约 1 秒表现为偏实心/不透明，之后才逐渐恢复为预期的半透明毛玻璃效果。
2. **退出动画阴影被裁切**：通知向右滑出时，右侧阴影会被窗口边界立即截断，产生明显的“被切掉”视觉瑕疵。
3. **提示音丢失**：原有 BrowserWindow/React 通知路径中的 chime 未移植到原生通知路径，导致原生 toast 静默弹出。
4. **CTA 文本颜色未跟随 Alma 主题**：例如“Open conversation”始终使用硬编码的靛蓝色，仅区分明暗模式，无法跟随用户选定的主题主色。
5. **主题桥接存在竞态**：即使后续增加了运行时注入 CSS 变量的逻辑，`evaluateJavaScript` 在 `loadHTMLString` 切页前后存在时序竞争，导致 CSS 变量可能被写入旧文档或空白页，最终没有作用在真正显示的 toast 页面上。
6. **正文颜色与主题语义不一致**：正文使用 `--muted-foreground`，在部分 base16 主题下呈现为偏灰、偏冷的色调，与整体主题不协调。
7. **底部阴影过重且被裁切**：阴影参数过大，而面板高度预留不足，导致底部阴影被窗口边缘裁掉。

该问题的本质不是单一 Bug，而是**原生通知路径在“首帧渲染、主题注入时机、视觉空间预算、以及与现有 BrowserWindow 路径行为对齐”上存在多处不一致**。问题集中暴露在 Phase 1~3 的 native toast UI 演进过程中，并在 3 个连续修复提交中逐步完成闭环。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-07 20:31 | 修复 toast 首帧毛玻璃失效、退出阴影裁切、提示音缺失，并加入默认 Alma 图标 | `e4954ba6` |
| 2026-05-07 22:20 | 修复原生 toast 文本颜色未跟随 Alma 主题 token，增加 cssVars 原生桥接能力 | `57b97707` |
| 2026-05-08 00:23 | 修复 cssVars 运行时注入竞态，改为 HTML 首帧烘焙；同时优化正文颜色、阴影参数与面板高度 | `47109f7e` |

## 根因分析

### 核心问题：原生通知路径与现有主题/渲染体系之间存在“首帧渲染时机”和“运行时桥接”错配

本次事故并非单点编码错误，而是多个前提假设在 native WKWebView + NSWindow 方案下失效：

- 假设 CSS `filter` 与 `backdrop-filter` 可以安全叠加在同一元素上；
- 假设运行时 `evaluateJavaScript` 一定发生在正确的文档生命周期之后；
- 假设通知窗口尺寸只需包裹卡片本身，不需要为阴影和退出动画预留“跑道”；
- 假设 BrowserWindow 路径中的交互能力（如 chime、autoplay）会自动存在于原生路径；
- 假设“只桥接 light/dark mode”足以代表完整主题。

这些假设在 native toast 落地后逐一被证明不成立。

---

### 问题 1: `filter` 与 `backdrop-filter` 叠加导致首帧毛玻璃失效

**文件**: `electron/native/alma-notifications/assets/toast.html`

**问题**：  
通知卡片 `.card` 本身承担了毛玻璃效果（`backdrop-filter`），同时入场动画又在同一视觉层上使用 blur 过渡。根据提交说明，这会强制元素进入独立 compositing layer；配合 `animation-fill-mode` 后，即使动画结束仍保留 `filter: blur(0)` 的结果，导致 `backdrop-filter` 在首帧及一段时间内渲染异常，表现为卡片先不透明、后恢复半透明。

```typescript
// 问题代码
.card {
    position: relative;
    margin: 8px 0;
    border-radius: 18px;
    background: var(--alma-card-bg);
    backdrop-filter: blur(28px) saturate(1.6);
    -webkit-backdrop-filter: blur(28px) saturate(1.6);
    box-shadow: var(--alma-card-shadow);
    box-sizing: border-box;
    border: 1px solid var(--alma-card-ring);
    overflow: hidden;
    transform-origin: top center;
    transition: opacity 160ms ease;
}

.card.fading {
    opacity: 0;
}

.body {
    display: flex;
    align-items: flex-start;
    gap: 14px;
    padding: 16px;
    cursor: pointer;
}
```

**修复**：  
将视觉职责拆分：`.card` 只负责毛玻璃背景、边框、阴影以及 opacity/scale/translate 动画；实际 blur 动画下沉到内层 `.body`。这样避免 `filter` 与 `backdrop-filter` 同时作用在同一元素上，保证毛玻璃从首帧开始正确渲染。

```typescript
// 修复代码
.card {
    position: absolute;
    top: 36px;
    left: 28px;
    width: 360px;
    border-radius: 18px;
    background: var(--alma-card-bg);
    backdrop-filter: blur(28px) saturate(1.6);
    -webkit-backdrop-filter: blur(28px) saturate(1.6);
    box-shadow: var(--alma-card-shadow);
    outline: 1px solid var(--alma-card-ring);
    outline-offset: -1px;
    cursor: pointer;
    transform-origin: top center;
    will-change: transform, opacity;
    opacity: 0;
    animation: alma-toast-enter 360ms cubic-bezier(0.34, 1.56, 0.64, 1) forwards;
}

@keyframes alma-toast-enter {
    from {
        opacity: 0;
        transform: translateY(-18px) scale(0.6);
    }
    to {
        opacity: 1;
        transform: translateY(0) scale(1);
    }
}

.body {
    display: flex;
    align-items: flex-start;
    gap: 14px;
    padding: 16px;
    will-change: filter;
    animation: alma-toast-blur-out 360ms ease-out forwards;
}

@keyframes alma-toast-blur-out {
    from { filter: blur(2px); }
    to   { filter: blur(0); }
}
```

---

### 问题 2: 通知窗口尺寸未为退出动画和阴影预留空间，导致右侧阴影被裁切

**文件**: `electron/native/alma-notifications/assets/toast.html`、`electron/notifications-native-mac.ts`

**问题**：  
原始窗口宽度仅与卡片宽度/阴影接近，当退出动画执行 `translateX(440px)` 时，卡片右侧阴影立即越过 `NSWindow` 掩膜边界，被窗口边缘裁切。问题本质是：**窗口大小按静态展示状态设计，没有为动画中的“位移轨迹 + 阴影外溢区域”预留安全空间**。

```typescript
// 问题代码
const PANEL_HEIGHT = 168;
```

```typescript
// 问题代码
.card {
    position: relative;
    margin: 8px 0;
}
```

**修复**：  
将 toast 卡片改为在大窗口中的绝对定位，窗口宽度扩大到 600，并将卡片锚定在左上。这样右侧会形成一段透明“跑道”，卡片可在不碰到窗口边缘掩膜的情况下向右滑出。同时在后续提交中将面板高度从 168 增加到 180，为底部阴影保留空间。

```typescript
// 修复代码
const PANEL_WIDTH = 600;
const PANEL_HEIGHT = 180;
```

```typescript
// 修复代码
.card {
    position: absolute;
    top: 36px;
    left: 28px;
    width: 360px;
}
```

```typescript
// 修复代码
.card.fading {
    animation: alma-toast-exit 200ms cubic-bezier(0.4, 0, 1, 1) forwards;
}
@keyframes alma-toast-exit {
    from { opacity: 1; transform: translateX(0); }
    to   { opacity: 0; transform: translateX(440px); }
}
```

---

### 问题 3: 原生通知路径未移植 chime，导致静默弹出

**文件**: `electron/native/alma-notifications/assets/toast.html`、`electron/native/alma-notifications/src/addon.mm`

**问题**：  
原先提示音逻辑位于 renderer 的 React 组件中，native toast 路径没有复用该逻辑，也没有为 WKWebView 开启无需用户手势的媒体播放能力。因此通知虽然显示，但不会发出预期提示音，造成交互反馈不完整。

**问题代码**：  
native toast HTML 中原本没有 chime 逻辑，点击/ready 处理仅包含桥接消息与 fadeOut 钩子：

```typescript
// 问题代码
bodyEl.addEventListener('click', function () { post('click'); });

// Expose a fadeOut hook the native side calls during dismiss to
// avoid a hard pop-out — matches Yansu's window.__toastFadeOut.
window.__toastFadeOut = function () {
    card.classList.add('fading');
};
```

**修复**：  
在 `toast.html` 中内联 chime 合成逻辑，使每个原生 toast 自主播放与 BrowserWindow 路径一致的提示音；并在原生层配置 WKWebView 允许无用户手势播放，确保 Web Audio 能正常执行。

```typescript
// 修复代码
card.addEventListener('click', function () { post('click'); });

// Native side calls this during dismiss to play the slide-right
// exit instead of a hard pop-out.
window.__toastFadeOut = function () {
    card.classList.add('fading');
};

// ── Chime ──────────────────────────────────────────────────────
function playChime(volume) {
    volume = (typeof volume === 'number') ? volume : 0.18;
    try {
        var Ctx = window.AudioContext || window.webkitAudioContext;
        if (!Ctx) return;
        var ctx = new Ctx();
        if (ctx.state === 'suspended') {
            ctx.resume();
        }
```

> 注：diff 提供的片段在末尾截断，但从提交说明可明确得出：修复包括将 chime synth 内联到 `toast.html`，并在原生侧设置 `mediaTypesRequiringUserActionForPlayback = 0`。

---

### 问题 4: CTA 颜色硬编码，未跟随 Alma 实际主题 token

**文件**: `electron/native/alma-notifications/assets/toast.html`

**问题**：  
toast HTML 中 CTA 文本颜色使用固定值 `#6366f1` / `#818cf8`，仅依据亮/暗模式切换，无法体现用户实际主题中的 `--primary`。这使得自定义主题、base16 配色、品牌色等在原生通知中全部失效，破坏设计一致性。

```typescript
// 问题代码
:root {
    --alma-text:        rgba(20, 20, 20, 0.92);
    --alma-text-muted:  rgba(20, 20, 20, 0.60);
    --alma-text-cta:    #6366f1;
}
[data-theme="dark"]:root,
:root[data-theme="dark"] {
    --alma-text:        rgba(245, 245, 247, 0.95);
    --alma-text-muted:  rgba(245, 245, 247, 0.65);
    --alma-text-cta:    #818cf8;
}

.title {
    color: var(--alma-text);
}

.message {
    color: var(--alma-text-muted);
}

.cta {
    color: var(--alma-text-cta);
}
```

**修复**：  
将 toast CSS 改为消费 Alma 的标准 token：标题使用 `--foreground`，正文先切到 `--muted-foreground`，CTA 使用 `--primary`；同时保留 fallback token，保证主题桥接尚未生效的首帧仍有合理渲染结果。

```typescript
// 修复代码
:root {
    --alma-fallback-text:        rgba(20, 20, 20, 0.92);
    --alma-fallback-text-muted:  rgba(20, 20, 20, 0.60);
    --alma-fallback-text-cta:    #6366f1;
}
[data-theme="dark"]:root,
:root[data-theme="dark"] {
    --alma-fallback-text:        rgba(245, 245, 247, 0.95);
    --alma-fallback-text-muted:  rgba(245, 245, 247, 0.65);
    --alma-fallback-text-cta:    #818cf8;
}

.title {
    color: var(--foreground, var(--alma-fallback-text));
}

.message {
    color: var(--muted-foreground, var(--alma-fallback-text-muted));
}

.cta {
    color: var(--primary, var(--alma-fallback-text-cta));
}
```

---

### 问题 5: 主题桥只传递 `mode`，丢弃了 `cssVars`

**文件**: `electron/notifications-manager.ts`、`electron/notifications-native-mac.ts`

**问题**：  
虽然前端 `ThemeContext` 已经拥有完整的主题快照，但原生通知路径只消费了 `mode`，没有把 `cssVars` 一并传递给 native toast。这意味着原生通知只能知道“亮/暗”，无法知道“具体颜色值”。

```typescript
// 问题代码
if (this.nativeImpl) {
    this.nativeImpl.setTheme({ mode: snapshot.mode });
}
```

```typescript
// 问题代码
export interface ToastThemeSnapshot {
    mode: 'light' | 'dark';
}
```

**修复**：  
扩展 `ToastThemeSnapshot`，缓存并转发 `cssVars`；原生通知实现中增加 `themeCssVars`，并在 `setTheme` 时向所有可见 toast 应用主题变量。

```typescript
// 修复代码
if (this.nativeImpl) {
    this.nativeImpl.setTheme({ mode: snapshot.mode, cssVars: snapshot.cssVars });
}
```

```typescript
// 修复代码
export interface ToastThemeSnapshot {
    mode: 'light' | 'dark';
    cssVars?: Record<string, string>;
}
```

```typescript
// 修复代码
private themeCssVars: Record<string, string> = {};

setTheme(snapshot: ToastThemeSnapshot): void {
    this.themeMode = snapshot.mode === 'dark' ? 'dark' : 'light';
    this.themeCssVars = snapshot.cssVars ?? {};
    const native = loadNative();
    const cssVarsScript = buildCssVarsScript(this.themeCssVars);
    for (const v of this.visible) {
        native.setAppearance(v.notification.id, this.themeMode);
        if (cssVarsScript) {
            native.evaluate(v.notification.id, cssVarsScript);
        }
    }
}
```

---

### 问题 6: 运行时 `evaluateJavaScript` 注入 CSS 变量存在文档竞态

**文件**: `electron/notifications-native-mac.ts`、`electron/native/alma-notifications/src/addon.mm`

**问题**：  
第二次修复引入了 `evaluate(id, code)` 作为原生桥接通道，在 toast `show()` 后向 WKWebView 注入 CSS 变量：

- 如果 `evaluateJavaScript` 执行时，新的 `loadHTMLString` 页面尚未完成解析，则脚本可能写到旧文档甚至空白页；
- 新页面接管后，这些变量全部丢失；
- 现象上看，日志中已拿到正确的 `--primary`，但用户界面仍显示 fallback 颜色。

这是典型的**“后注入式主题应用”依赖页面生命周期时序，但缺少 ready/parse 保证**的问题。

```typescript
// 问题代码
native.setAppearance(toast.notification.id, this.themeMode);
// Push cached CSS variables (--foreground, --primary, etc.) so
// text colors honor Alma's active theme, not just light/dark.
const cssVarsScript = buildCssVarsScript(this.themeCssVars);
if (cssVarsScript) {
    native.evaluate(toast.notification.id, cssVarsScript);
}
```

**修复**：  
将 `cssVars` 在 `renderHtml` 阶段直接烘焙进 HTML 初始样式级联，避免依赖 `show()` 之后的运行时注入。`evaluate` 只保留给**已显示 toast 的实时主题切换**场景，因为此时文档已完成解析，不存在同类竞态。

```typescript
// 修复代码
const cssVarsBlock = buildCssVarsBlock(this.themeCssVars);
return this.template
    .replace('/*__TOAST_DATA__*/ null', encoded)
    .replace("/*__ALMA_THEME__*/'light'", `/*__ALMA_THEME__*/'${this.themeMode}'`)
    .replace('/*__ALMA_THEME_VARS__*/', cssVarsBlock);
```

```typescript
// 修复代码
<style id="alma-theme-vars">
    /*__ALMA_THEME_VARS__*/
</style>
```

```typescript
// 修复代码
function buildCssVarsBlock(cssVars: Record<string, string>): string {
    const entries = Object.entries(cssVars)
        .filter(([k, v]) => /^--[\w-]+$/.test(k) && typeof v === 'string')
        .map(([k, v]) => [k, v.replace(/[<}]|\*\//g, '')] as const);
    if (entries.length === 0) return '';
    return `:root{${entries.map(([k, v]) => `${k}:${v};`).join('')}}`;
}
```

同时保留 live update 用的脚本注入能力：

```typescript
// 修复代码
function buildCssVarsScript(cssVars: Record<string, string>): string {
    const entries = Object.entries(cssVars).filter(([k, v]) => k && v);
    if (entries.length === 0) return '';
    const lines = entries.map(([k, v]) => `s.setProperty(${JSON.stringify(k)}, ${JSON.stringify(v)});`).join('');
    return `(function(){var s=document.documentElement.style;${lines}})();`;
}
```

以及原生桥接入口：

```typescript
// 修复代码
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
```

---

### 问题 7: 正文颜色语义选择不当，base16 主题下视觉失衡

**文件**: `electron/native/alma-notifications/assets/toast.html`

**问题**：  
第二次修复将正文接到 `--muted-foreground`，这在传统语义上合理，但在实际用户的 base16 主题中，该 token 解析为偏灰、偏冷的颜色，与通知整体调性不一致。这里暴露出“设计 token 语义正确”并不等于“在所有主题下视觉效果都合理”。

```typescript
// 问题代码
.message {
    font-size: 12px;
    line-height: 1.55;
    color: var(--muted-foreground, var(--alma-fallback-text-muted));
    white-space: pre-wrap;
    display: -webkit-box;
    -webkit-line-clamp: 2;
}
```

**修复**：  
改为直接使用 `--foreground`，保留视觉层次主要通过字号、字重与间距实现，而不是依赖颜色降低。这样在 base16 等自定义主题下更稳定。

```typescript
// 修复代码
.message {
    font-size: 12px;
    line-height: 1.55;
    color: var(--foreground, var(--alma-fallback-text));
    white-space: pre-wrap;
    display: -webkit-box;
    -webkit-line-clamp: 2;
}
```

---

### 问题 8: 阴影参数过重，且面板高度不足导致底部阴影被裁切

**文件**: `electron/native/alma-notifications/assets/toast.html`、`electron/notifications-native-mac.ts`

**问题**：  
卡片阴影使用较大的模糊半径与偏移：

```typescript
// 问题代码
--alma-card-shadow:
    0 12px 32px -4px rgba(0, 0, 0, 0.20),
    0 2px 6px rgba(0, 0, 0, 0.08),
    inset 0 1px 0 rgba(255, 255, 255, 0.45);
```

在暗色模式下亦然：

```typescript
// 问题代码
--alma-card-shadow:
    0 12px 32px -4px rgba(0, 0, 0, 0.55),
    0 2px 6px rgba(0, 0, 0, 0.30),
    inset 0 1px 0 rgba(255, 255, 255, 0.06);
```

而容器高度只有：

```typescript
// 问题代码
const PANEL_HEIGHT = 168;
```

这导致底部阴影理论外扩范围大于窗口下方剩余空间，被截掉。

**修复**：  
降低阴影外扩，保留“lifted glass”质感但减少重影，并提高面板高度到 180，确保阴影可完整显示。

```typescript
// 修复代码
--alma-card-shadow:
    0 8px 22px -6px rgba(0, 0, 0, 0.16),
    0 1px 3px rgba(0, 0, 0, 0.06),
    inset 0 1px 0 rgba(255, 255, 255, 0.45);
```

```typescript
// 修复代码
--alma-card-shadow:
    0 8px 22px -6px rgba(0, 0, 0, 0.45),
    0 1px 3px rgba(0, 0, 0, 0.20),
    inset 0 1px 0 rgba(255, 255, 255, 0.06);
```

```typescript
// 修复代码
const PANEL_HEIGHT = 180;
```

---

### 问题 9: 默认图标缺失导致无 caller icon 时通知占位不完整

**文件**: `electron/native/alma-notifications/assets/toast.html`、`electron/native/alma-notifications/assets/default-icon.png`

**问题**：  
原生 toast 在未提供 `iconDataUrl` 时，HTML 中的图标区域可能为空，形成视觉占位不完整。虽然不是功能性故障，但影响了通知品牌识别和整体完成度。

```typescript
// 问题代码
<div class="icon" id="icon" hidden>
    <img id="icon-img" alt="" />
</div>

if (data.icon) {
    iconImg.src = data.icon;
    iconWrap.hidden = false;
}
```

**修复**：  
新增 `assets/default-icon.png` 并在构造模板时注入其 data URL。toast 优先使用调用方图标，缺省时回退到 Alma 默认图标；若两者都没有，再隐藏图标区。

```typescript
// 修复代码
<div class="icon" id="icon">
    <img id="icon-img" alt="" src="" />
</div>

var defaultIcon = '/*__ALMA_ICON_DATA_URL__*/';

var iconSrc = data.icon || defaultIcon;
if (iconSrc) {
    iconImg.src = iconSrc;
} else {
    iconWrap.hidden = true;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e4954ba6` | fix(notifications): toast visual polish + chime (Phase 3 partial) |
| `57b97707` | fix(notifications): native toast text colors honor Alma theme tokens |
| `47109f7e` | fix(notifications): bake CSS vars into HTML, refine toast shadow + body color |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉一致性受损** | 中 | 原生通知首帧不透明、阴影裁切、图标占位不完整，整体观感明显低于预期 |
| **主题适配失效** | 高 | CTA 文本和部分文字颜色不能跟随 Alma 实际主题，尤其影响自定义主题与 base16 用户 |
| **交互反馈缺失** | 中 | 原生通知不播放 chime，降低通知到达感知 |
| **品牌一致性受损** | 中 | 无自定义图标时缺少默认 Alma 图标，通知显得不完整 |
| **首帧渲染错误** | 中 | 首次显示时样式和最终稳定态不一致，影响用户对质量的信任 |
| **动态主题切换风险** | 低 | 依赖运行时注入的主题变量在新文档加载时存在时序竞争，导致可见结果不稳定 |

## 经验教训

### 1. 首帧渲染必须优先于“后注入修正”

对用户可见的通知、弹窗、启动页等 UI，首帧必须尽可能接近最终正确状态。将关键主题 token 依赖于 `show()` 后的脚本注入，是把正确性建立在不可靠的时序之上。尤其在 WKWebView / WebView 这类有独立文档生命周期的宿主里，后注入极易与加载流程竞争。

**行动项**: 建立“首帧样式优先烘焙”的规范：主题、关键颜色、布局、安全边距等一律在 HTML/CSS 模板生成阶段确定，运行时只用于增量更新。

### 2. 动画设计必须把“宿主窗口边界”视为布局的一部分

在浏览器 DOM 中看起来正常的动画，放入原生窗口后会受到 `NSWindow` 遮罩、窗口尺寸、阴影裁切和屏幕边界影响。卡片本身的大小不是唯一需要计算的尺寸，**动画路径和阴影外扩区域也属于布局预算的一部分**。

**行动项**: 为原生悬浮 UI 制定统一的“视觉边距预算”规范，包括阴影最大外扩、退出轨迹、窗口安全跑道和屏幕边界约束。

### 3. 主题桥接不能只传“模式”，必须传“完整语义 token”

亮/暗模式只能决定大方向，不能决定品牌色、强调色、正文与次级文本关系。任何与设计系统联动的原生/跨端 UI，只桥接 `mode` 而不桥接 `cssVars`，最终都会出现“看起来像同一个产品，但细节不一致”的问题。

**行动项**: 统一定义通知、面板、WebView 等跨技术栈 UI 的主题快照结构，要求至少包含 `mode + cssVars`，并在接口层做强制约束。

### 4. BrowserWindow 路径与 Native 路径需要功能对齐清单

本次 chime 丢失本质上是迁移遗漏：旧路径已有能力，但新路径没有一一核对。只验证“通知能弹出”不等于“通知体验已迁移完成”。

**行动项**: 为所有替代性实现建立“行为对齐 checklist”，覆盖图标、动画、声音、点击、主题、自动关闭、悬停暂停等能力。

## 预防措施

### 短期
- [ ] 为 macOS 原生通知增加视觉回归检查，覆盖首帧透明度、阴影裁切、图标与 CTA 颜色
- [ ] 增加自定义主题 / base16 主题下的手工与自动化验证用例
- [ ] 为 `renderHtml` 输出增加快照测试，校验 `--primary`、`--foreground` 等 CSS 变量已正确烘焙进 HTML
- [ ] 为原生通知路径补充功能对齐清单，逐项核对 BrowserWindow 与 native 行为一致性

### 长期
- [ ] 建立统一的通知渲染架构，明确哪些主题能力在模板阶段生成，哪些能力允许运行时增量更新
- [ ] 为 WKWebView 宿主封装稳定的文档生命周期协议，避免未来继续出现 `evaluateJavaScript` 与页面切换竞态
- [ ] 引入跨平台视觉回归测试体系，对原生通知等非主页面 UI 进行截图比对
- [ ] 将设计 token 消费规范化，明确哪些语义 token 可用于通知标题、正文、CTA、边框、阴影等组件区域

## 相关文档

- `electron/native/alma-notifications/assets/toast.html` - 原生 toast 的 HTML/CSS/JS 模板，包含动画、主题 token、点击与 chime 逻辑
- `electron/native/alma-notifications/src/addon.mm` - macOS 原生通知 addon，实现 WKWebView/NSWindow 桥接与 `evaluate` 能力
- `electron/notifications-native-mac.ts` - 原生通知主实现，负责主题缓存、HTML 渲染、窗口尺寸与 toast 生命周期
- `electron/notifications-manager.ts` - 通知管理器，负责将 renderer 的主题快照转发到 native 通知实现
- `electron/native/alma-notifications/assets/default-icon.png` - 原生通知默认 Alma 图标资源
- `electron/native/alma-notifications/index.js` - 原生通知模块入口与资源装配
- `electron/notifications-native-mac.ts` - 包含 `buildCssVarsBlock`、`buildCssVarsScript`、`renderHtml` 等关键修复逻辑