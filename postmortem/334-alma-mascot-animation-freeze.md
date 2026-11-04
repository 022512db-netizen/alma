# Postmortem: iOS Alma 动画冻结修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-334 |
| **严重级别** | P2 - 中等（动画稳定性与用户体验问题） |
| **影响范围** | 所有在 iOS 客户端查看内嵌 Alma 吉祥物动画的用户 |
| **发生时间** | 2026-11-05 02:08 ~ 2026-11-05 03:00 (+0800) |
| **持续时间** | 约 52 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

Alma 是 iOS 客户端中内嵌在 `WKWebView` 里的 WebGL 动画吉祥物。用户反馈其动画在 iOS 上会卡顿、冻结，部分场景下页面空白，或在后台切换、内存压力后无法恢复。

该问题的根因可以归纳为几个相互叠加的缺陷：

1. **动画帧循环过于脆弱**：原先的帧循环是裸 `requestAnimationFrame` 链，任意一帧异常、或 WebKit 在视图离开/重新加入窗口时暂停 rAF，都会让动画永久停在最后一帧。
2. **缺少 WebView/WebGL 恢复机制**：iOS 会在后台或内存压力下丢弃 WebGL context，也可能杀掉 WKWebView 的内容进程；此前没有上下文丢失重载或进程终止恢复逻辑。
3. **恢复逻辑自身也存在边界缺陷**：无 WebGL context 时未处理，隐藏/恢复时旧 rAF 请求可能阻塞新 rAF，且自定义 scheme 下 `sessionStorage` 不可用可能导致恢复代码抛错。
4. **动画节流策略错误**：为控制设备发热，旧逻辑将“廉价 GPU mesh warp 动画”与“昂贵的 face texture 重绘”绑定在一起节流到 30/12 fps，导致运动卡顿。

该问题属于体验与稳定性问题，不涉及数据泄露，但会明显影响用户对 AI 人格化交互的感受。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-05 02:08 | 修复核心冻结问题：重构帧循环、加入 watchdog、WebGL context lost 恢复及 WebView 进程终止恢复 | `8702b382` |
| 2026-11-05 02:55 | 补齐冻结修复仍遗漏的边界场景：无 WebGL context、隐藏/恢复竞态、`sessionStorage` 不可用问题 | `b122e40a` |
| 2026-11-05 03:00 | 修复动画卡顿：将运动动画提升到屏幕刷新率，面部纹理改为按需重绘 | `c1ef3d4f` |

## 根因分析

### 问题 1: 帧循环使用裸 `requestAnimationFrame` 链，缺少自愈与 watchdog

**文件**: `ios-native/Mascot/index.html`

**问题**：原先 `frame()` 在每次绘制结束后调用 `requestAnimationFrame(frame)` 调度下一帧。如果任意一帧抛出异常，后续 rAF 不会被安排；如果 WKWebView 在视图离开并重新加入窗口后 rAF 被 WebKit 停止，也不会自动恢复。

```javascript
// 问题代码
function frame() {
  // ...
  drawFx(t);
  if (!manual) requestAnimationFrame(frame);
}

// 初始启动处
} else requestAnimationFrame(frame);
```

**修复**：引入 `tick()` 包装器，负责捕获异常并始终重新调度；新增 `schedule()` 和 `kick()`，其中 `kick()` 作为 watchdog 定期检测帧循环是否已死，并在 rAF 不可用时用 `setTimeout` 兜底。同时，Swift 侧在 `WKWebView` 重新回到窗口时主动 kick 一次。

```javascript
// 修复代码
let rafId = 0, tmId = 0, lastTick = performance.now(), rafDead = false;

function tick(ts) {
  if (ts !== undefined) { rafDead = false; rafId = 0; }
  clearTimeout(tmId); tmId = 0;
  lastTick = performance.now();
  try { frame(); } catch (e) { console.error('mascot frame', e); }
  schedule();
}

function schedule() {
  if (manual || document.hidden) return;
  if (!rafId) rafId = requestAnimationFrame(tick);
  if (rafDead && !tmId) tmId = setTimeout(tick, 33);
}

function kick() {
  if (manual || document.hidden) return;
  if (performance.now() - lastTick > 600) {
    rafDead = performance.now() - lastTick > 1200;
    cancelAnimationFrame(rafId); rafId = 0; tick();
  }
}

setInterval(kick, 500);
```

```swift
// Swift 侧修复：每次重新回到窗口时主动唤醒帧循环
final class MascotWebView: WKWebView {
    override func didMoveToWindow() {
        super.didMoveToWindow()
        if window != nil {
            evaluateJavaScript("window.alma&&window.alma.kick&&window.alma.kick()", completionHandler: nil)
        }
    }
}
```

---

### 问题 2: WKWebView 内容进程被系统终止后无恢复

**文件**: `ios-native/Alma/Personal/MascotView.swift`

**问题**：iOS 在内存压力或后台场景下可能直接杀掉 WKWebView 的内容进程。此前没有实现 `webViewWebContentProcessDidTerminate`，进程终止后视图会继续显示最后一帧，动画永久冻结。

```swift
// 问题代码
let web = WKWebView(frame: .zero, configuration: config)
```

**修复**：实现 `webViewWebContentProcessDidTerminate`，在内容进程终止后主动 `reload()`；同时将 `WKWebView` 替换为 `MascotWebView` 子类，在 `didMoveToWindow()` 时通过 `window.alma.kick()` 重新唤醒帧循环。

```swift
// 修复代码
func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
    webView.reload()
}

final class MascotWebView: WKWebView {
    override func didMoveToWindow() {
        super.didMoveToWindow()
        if window != nil {
            evaluateJavaScript("window.alma&&window.alma.kick&&window.alma.kick()", completionHandler: nil)
        }
    }
}
```

---

### 问题 3: 未处理 WebGL context 获取失败，页面可能永久空白

**文件**: `ios-native/Mascot/index.html`

**问题**：iOS 对单个进程可持有的 WebGL context 数量有限制。`canvas.getContext('webgl2', ...)` 可能返回 `null`，但旧代码没有检查，后续调用会直接抛错，导致页面空白且无法恢复。

```javascript
// 问题代码
const canvas = document.getElementById('stage');
const gl = canvas.getContext('webgl2', { premultipliedAlpha: true, antialias: true, alpha: true });
```

**修复**：增加 `null` 检查，如果暂时拿不到 context，则延迟重试；当页面重新可见时优先 `reload()`，而不是永久停留在空白状态。

```javascript
// 修复代码
const gl = canvas.getContext('webgl2', { premultipliedAlpha: true, antialias: true, alpha: true });
if (!gl) {
  const retry = () => document.hidden ? setTimeout(retry, 1000) : location.reload();
  setTimeout(retry, 3000);
  throw new Error('mascot: no WebGL context');
}
```

---

### 问题 4: WebGL context 丢失后的恢复逻辑依赖 `sessionStorage`，在自定义 scheme 下可能抛错

**文件**: `ios-native/Mascot/index.html`

**问题**：WebGL context 丢失后的定时恢复逻辑使用 `sessionStorage` 来限制重载频率。但在自定义 URL scheme 的页面中，`sessionStorage` 可能不可用，访问会抛异常，导致恢复逻辑永远不会执行。

```javascript
// 问题代码
setInterval(() => {
  if (manual || document.hidden || !gl.isContextLost()) return;
  const k = 'almaGlReload', at = +(sessionStorage.getItem(k) || 0);
  if (Date.now() - at < 5000) return;
  sessionStorage.setItem(k, String(Date.now())); location.reload();
}, 1500);
```

**修复**：改为基于页面加载时间 `performance.now()` 限制重载频率，不再访问 `sessionStorage`。

```javascript
// 修复代码
setInterval(() => {
  if (manual || document.hidden || !gl.isContextLost() || performance.now() < 5000) return;
  location.reload();
}, 1500);
```

---

### 问题 5: 隐藏/恢复时旧 rAF 请求可能阻塞新 rAF，且事件监听对象不正确

**文件**: `ios-native/Mascot/index.html`

**问题**：从隐藏状态返回时，之前已请求的 rAF 可能仍处于 pending 状态，阻塞新的 rAF 请求，直到 watchdog 约 1 秒后才恢复，期间动画冻结。同时，`visibilitychange` 监听在 `window` 上，而该事件实际在 `document` 上触发。

```javascript
// 问题代码
addEventListener('visibilitychange', () => { lastTick = performance.now(); schedule(); });
addEventListener('pageshow', () => { lastTick = performance.now(); schedule(); });
```

**修复**：引入 `resume()`，在恢复可见时取消旧 rAF 并重新调度；`visibilitychange` 监听器移到 `document` 上。

```javascript
// 修复代码
function resume() {
  if (document.hidden) return;
  cancelAnimationFrame(rafId); rafId = 0;
  lastTick = performance.now();
  schedule();
}
document.addEventListener('visibilitychange', resume);
addEventListener('pageshow', resume);
```

---

### 问题 6: 动画节流策略将廉价 GPU motion 与昂贵 face texture 重绘绑定，导致卡顿

**文件**: `ios-native/Mascot/index.html`

**问题**：旧逻辑为控制设备发热，把整体绘制节流到“移动时 30fps、仅呼吸时 12fps”。但 Alma 的身体运动（头部、呼吸、头发）是 GPU mesh warp，每帧成本约 0.2ms，非常廉价；真正发热源是面部纹理重绘（2D redraw、GPU readback、upload、mipmaps）。将两者绑定节流导致动画在移动时明显不连续。

```javascript
// 问题代码
let faceSig = '', fxDrawn = true, lastDraw = -1e9;

function moving() {
  if (talk || blinkPhase >= 0) return true;
  for (const s of Object.values(P)) {
    if (Math.abs(s.t - s.v) > 0.003 || Math.abs(s.vel) > 0.02) return true;
  }
  return Math.abs(hair.v) > 0.05;
}

function frame() {
  if (!manual && embed) {
    const gap = moving() ? 1 / 30 : 1 / 12;
    if (now() - lastDraw < gap - 0.004) return;
    lastDraw = now();
  }
  // ...
  if (!embed || faceChanged()) {
    // 重绘 face texture
  }
}
```

**修复**：将运动渲染提升到屏幕刷新率；面部纹理只有在必要时才重绘，并在“情绪持续晃动”场景下限制为最多 30fps。眨眼、口型等瞬时变化仍可每帧更新。同时将 rAF 死亡时的 fallback timer 从 33ms（约 30fps）提高到 16ms（约 60fps）。

```javascript
// 修复代码
let faceSig = '', fxDrawn = true, lastFace = -1e9;

function faceDue(t) {
  if (!embed || manual) return true;
  let feeling = false;
  for (const k of FEEL) if (P[k].v > 0.01) { feeling = true; break; }
  if (feeling && t - lastFace < 1 / 30 - 0.004) return false;
  if (!faceChanged()) return false;
  lastFace = t; return true;
}

function frame() {
  const t = now();
  // 运动动画不再整体节流
  // ...
  if (faceDue(t)) {
    // 重绘 face texture
  }
}
```

```javascript
// fallback timer 同步提升到约 60fps
if (rafDead && !tmId) tmId = setTimeout(tick, 16);
```

---

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8702b382` | fix(ios): Alma's face never freezes mid-animation — 重构帧循环、加入 watchdog、WebGL context 丢失恢复、WebContent 进程终止恢复 |
| `b122e40a` | fix(ios): Alma's face recovers in the cases the freeze fix still missed — 处理无 WebGL context、resume 竞态、`sessionStorage` 不可用 |
| `c1ef3d4f` | fix(ios): Alma moves smoothly at the display's rate again — 分离廉价 GPU motion 与昂贵 face texture 重绘，提升运动动画帧率 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **动画卡顿** | 中 | 移动时约 30fps、呼吸时约 12fps，Alma 运动不连贯 |
| **动画永久冻结** | 高 | 单帧异常或 rAF 中断后动画停在最后一帧 |
| **恢复失败** | 高 | 后台返回、WebGL context 丢失或 WebContent 进程被杀后无法自动恢复 |
| **页面空白** | 中 | 无法获取 WebGL context 时页面空白且无重试 |
| **恢复逻辑失效** | 中 | 自定义 scheme 下 `sessionStorage` 不可用时，WebGL context 丢失恢复逻辑可能抛错 |
| **视觉残留** | 低 | 视图被 iOS 回收后仍显示最后一帧 |

## 经验教训

### 1. 实时动画循环必须设计为可自愈的调度器

不能将 `requestAnimationFrame` 当作“调用一次就永远链式运行”的可靠机制。在移动端 WebView 中，rAF 可能被暂停、被取消，或者因单帧异常而中断。

**行动项**: 将所有 rAF 循环统一抽象为具备 `try/catch`、watchdog、timer fallback、`visibilitychange`/`pageshow` 恢复能力的调度器。

### 2. 移动端 WebView 生命周期与系统资源回收不可忽略

iOS 会因内存压力或后台状态丢弃 WebGL context，也会杀掉 WKWebView 内容进程。必须显式处理 `webglcontextlost`、`webViewWebContentProcessDidTerminate`，并在视图重新进入窗口时主动唤醒渲染循环。

**行动项**: 将 WebKit/WebGL 生命周期恢复逻辑纳入 iOS 原生组件的标准代码审查清单。

### 3. 性能优化必须基于测量，而不是粗糙的整体节流

将低成本的 GPU 动画和高成本的纹理重绘绑定在一起节流，不仅没有消除真正热点，还牺牲了动画流畅度。

**行动项**: 建立渲染性能预算，分别测量 GPU mesh warp、2D redraw、GPU readback/upload/mipmap 等环节的真实成本，针对热点做精准优化。

### 4. 浏览器能力与存储访问必须防御式编程

WebGL context 可能为 `null`，`sessionStorage`/`localStorage` 在自定义 scheme 或隐私模式下可能不可用。直接访问可能抛错并中断后续恢复逻辑。

**行动项**: 所有依赖浏览器存储或图形上下文的代码，需增加能力检测和降级路径。

## 预防措施

### 短期

- [ ] 为 `MascotWebView` 和 `index.html` 增加回归测试，覆盖 rAF 停止、单帧抛错、`document.hidden`、WebGL context lost、无 WebGL context、`sessionStorage` 不可用等场景
- [ ] 为 watchdog 触发、WebGL context lost 重载、WebContent 进程终止恢复添加日志和监控
- [ ] 审查项目中其他使用 `requestAnimationFrame` 的模块，确认是否具备 watchdog 和异常隔离
- [ ] 检查所有 `sessionStorage`/`localStorage` 访问点，增加 try/catch 或能力检测

### 长期

- [ ] 抽离统一的 `FrameScheduler` 组件，集中处理 rAF、timer fallback、visibility、异常恢复
- [ ] 将 WebGL context 丢失与 WKWebView 内容进程终止恢复抽成可复用模块
- [ ] 建立渲染性能预算与性能优化评审流程，避免基于猜测的整体节流
- [ ] 在自定义 scheme 环境增加存储兼容性测试，避免因存储不可用导致恢复逻辑失效

## 相关文档

- `ios-native/Mascot/index.html` — 主动画页面：帧循环调度、watchdog、WebGL context 处理、面部纹理与运动渲染分离
- `ios-native/Alma/Personal/MascotView.swift` — iOS WKWebView 宿主：`MascotWebView` 子类、`didMoveToWindow` 唤醒、WebContent 进程终止恢复