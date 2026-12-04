# Postmortem: Appshots 截图飞行动画与落点定位问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-134 |
| **严重级别** | P1 - 高优先级（核心交互体验严重受损） |
| **影响范围** | 所有使用 Appshots 快捷键截图并将截图附加到 Alma 对话输入框的 macOS 用户；影响截图动画、落点定位、输入体验、Spaces 行为以及隐藏上下文展示 |
| **发生时间** | 2026-05-23 17:38 ~ 2026-05-24 22:09 |
| **持续时间** | 约 28 小时 31 分钟 |
| **修复 Commits** | 6 个 |

## 事故描述

Appshots 功能首轮上线后，用户在“快捷键截图 → 飞入输入框 → 形成附件 chip → 继续输入提示词”的核心链路中遇到了多类体验与正确性问题，这些问题并非单点缺陷，而是由**截图数据承载方式、动画启动时机、跨进程同步机制、目标几何计算、窗口空间（Spaces）行为、以及前端落点渲染时序**共同导致的复合事故。

具体表现包括：

1. **隐藏上下文泄漏到用户可见输入区**：`<appshot>...</appshot>` AX-XML 被直接拼接到 composer 文本中，用户能看到、编辑，并可能持久化到消息气泡。
2. **飞行动画“起飞”不自然**：动画在图片 decode 前就开始，首帧可能闪到终点；主窗口过早前置，遮挡源应用，导致看起来不是从源窗口“飞出”。
3. **动画轨迹生硬、分段卡顿**：多个 `.animate()` 串联带来 handoff 抖动，视觉上不连贯。
4. **附件 chip 出现时机错误**：chip 过早或过晚出现，无法形成“飞行截图落入附件槽”的一致感。
5. **落点定位偏移**：动画目标矩形未对齐真实附件缩略图中心，尤其在 Chat 页底部锚定 composer 中，截图会“掉进 textarea”而不是附件行。
6. **窗口切换 Space 干扰用户工作流**：当 Alma 固定在另一个 macOS Space 时，截图热键会把用户强行切换到 Alma 所在 Space，打断原应用上下文。
7. **截图后不能立即输入**：截图落地后 composer 未自动聚焦，用户还需额外点击。

该事故未导致数据损坏，但显著影响了 Appshots 作为高频生产力入口的可用性、连贯性和用户信任，属于**核心交互链路失真**的高优先级问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-23 17:38 | fix(appshots): hide AX-XML from user, sync animation handoff | `3cc51104` |
| 2026-05-24 02:40 | feat(appshots): instant shutter, smooth single-pass fly, persistent chip icon | `e1b24648` |
| 2026-05-24 21:52 | feat(appshots): refined bell-tail shutter sound + chip timing fix | `470030ba` |
| 2026-05-24 21:57 | fix(appshots): land on attachment chip + focus composer on arrival | `2cf02f0d` |
| 2026-05-24 22:05 | fix(appshots): predict future composer.top by anchoring mode | `c6f631da` |
| 2026-05-24 22:09 | fix(appshots): follow the user's Space instead of swapping them to alma's | `36de3f08` |

## 根因分析

### 核心问题：将“截图附加”错误建模为简单 UI 附件，而不是跨进程、跨窗口、跨时序的复合交互

Appshots 实际上涉及以下链路：

- 快捷键触发
- 主进程截图
- 隐藏上下文（AX 文本）绑定
- 覆盖层动画窗口渲染
- 主窗口前置与焦点管理
- 渲染进程附件 chip 物化
- composer 布局变化后的目标重计算
- macOS Spaces 行为兼容

初始实现假设“截图拿到后直接显示、立即动画、立即插入 chip”即可，但实际上这里有多个必须精确同步的边界：

1. **数据边界**：AX 文本是给模型的，不是给用户编辑的。
2. **时间边界**：动画不能早于图片 decode，也不能早于目标窗口准备好。
3. **几何边界**：目标位置不是 composer 当前 rect，而是“附件出现后”的未来缩略图中心。
4. **系统边界**：Electron `show()/focus()` 在 macOS Spaces 下具有副作用，不是简单前台激活。
5. **感知边界**：用户以为“延迟截图”，其实是因为没有即时反馈音效和连贯动画。

因此，本次事故的根因不是单个 bug，而是**对交互状态机缺乏统一建模**，导致多个局部实现各自“合理”，但组合后整体行为错误。

---

### 问题 1: AX-XML 隐藏上下文直接暴露给用户

**文件**: `src/pages/Chat.tsx`, `src/pages/Main.tsx`, `src/components/ChatMessageCard.tsx`, `src/atoms/appshot.ts`

**问题**：截图时提取的可访问性上下文（AX-XML）被直接附加到输入框文本中。这样会导致：
- 用户在 composer 中看到原始 `<appshot>...</appshot>` 内容
- 用户可能误编辑、误删除这段结构化上下文
- 该 XML 可能进入持久化消息气泡
- slash skill/token 检测可能误把 appshot 标签当作普通输入内容处理

这本质上是**模型上下文与用户可见输入未做分层**。

```typescript
// 问题代码
// The <appshot> XML block was being appended to the composer input, so
// the user saw the raw AX text and could accidentally edit it. The XML
// also leaked into the persisted message bubble.
```

**修复**：将 AX-XML 从可见输入区剥离，改为存入 `appshotHiddenContextsAtom`，以 `imagePath` 为 key 与附件 chip 绑定；在真正发送时由 `sendMessage()` 序列化并 prepend 给模型；同时在消息气泡渲染层剥离 `<appshot>...</appshot>` 块，确保用户侧不可见但模型仍可见。

```typescript
// 修复代码
// Fix: stash the AX payload in appshotHiddenContextsAtom (keyed by imagePath,
// in lockstep with the attachment chip). The input field stays clean;
// sendMessage() serialises and prepends the XML at submit time only.
// ChatMessageCard's user-bubble renderer strips <appshot>...</appshot> blocks
// so neither the live composer nor the persisted message shows the raw XML.
// The model still sees it.
```

**根因深入分析**：

这里的问题不是“少了个正则过滤”，而是架构层把“用户文本”和“模型隐藏上下文”混为同一通道。Appshots 的 AX 内容属于**隐式提示上下文**，不应落在用户编辑域中。正确模型应是：

- 用户可见文本：用户 intent
- 隐藏结构化上下文：系统补充信息
- 附件 chip：上下文存在的 UI 代理

一旦这三者没有分离，后续的编辑、持久化、渲染和 token 检测都会受污染。

---

### 问题 2: 动画启动时机错误，导致首帧闪烁与主窗口遮挡源应用

**文件**: `electron/services/appshotOverlay.ts`, `electron/services/appshotService.ts`

**问题**：原实现中，飞行动画在 overlay 加载后立即开始，而此时 JPEG 可能尚未 decode；同时主窗口在 overlay 可见前就被前置，导致源应用在“起飞”瞬间被 Alma 覆盖。用户看到的效果是：
- 动画首帧可能直接闪现在终点附近
- 不是“从源窗口飞出”，而像“从 Alma 里冒出来”
- 起飞时序不稳定，破坏物理连续感

```typescript
// 问题代码
// Force the main window forward so the user sees their input ready.
if (mainWin && !mainWin.isDestroyed()) {
    if (mainWin.isMinimized()) mainWin.restore();
    mainWin.show();
    mainWin.focus();
}

// Auto-close after the animation completes. We add a small buffer for
// the fade-out tail.
```

以及旧的动画几何与启动方式：

```typescript
// 问题代码
el.animate(
  [
    {
      transform: 'translate(0, 0) scale(1)',
      width: src.width + 'px',
      height: src.height + 'px',
      borderRadius: '${p.radius}px',
      opacity: 0.96,
      offset: 0,
    },
    {
      transform: 'translate(' + (dst.x - src.x + (dst.width - src.width) * 0.5) + 'px, ' + (dst.y - src.y + (dst.height - src.height) * 0.5) + 'px) scale(' + (dst.width / src.width) + ', ' + (dst.height / src.height) + ')',
      borderRadius: '${Math.max(6, p.radius * 0.8)}px',
      opacity: 1,
      offset: 0.82,
    },
  ],
  {
    duration: duration,
    easing: 'cubic-bezier(0.25, 0.8, 0.25, 1)',
    fill: 'forwards',
  }
);
```

**修复**：引入 overlay 启动握手机制，`playAppshotFlyOverlay()` 返回 `OverlayHandle`，通过 `document.title = "animating"` 与主进程同步“动画已真正开始”的时刻；前端 HTML 中先 `img.decode()`，再等待两个 RAF，确保图片已在源位置完成首次合成；之后主进程才前置主窗口，实现起飞和窗口显示的同步。

```typescript
// 修复代码
export interface OverlayHandle {
    started: Promise<void>;
    closed: Promise<void>;
}

export async function playAppshotFlyOverlay(req: OverlayRequest): Promise<OverlayHandle> {
    if (!req.imageDataUrl || req.imageDataUrl.length === 0) {
        return { started: Promise.resolve(), closed: Promise.resolve() };
    }

    let resolveStarted!: () => void;
    let resolveClosed!: () => void;
    const started = new Promise<void>(r => (resolveStarted = r));
    const closed = new Promise<void>(r => (resolveClosed = r));

    overlay.webContents.on('page-title-updated', (_event, title) => {
        if (title === 'animating') {
            resolveStarted();
        }
    });

    overlay.on('closed', () => {
        if (activeOverlay === overlay) activeOverlay = null;
        resolveStarted();
        resolveClosed();
    });

    setTimeout(() => resolveStarted(), 600);
    return { started, closed };
}
```

```typescript
// 修复代码
try {
  const probe = new Image();
  probe.src = ${JSON.stringify(p.imageDataUrl)};
  if (probe.decode) {
    await probe.decode();
  } else {
    await new Promise(r => { probe.onload = r; probe.onerror = r; });
  }
} catch (e) { /* tolerate */ }

await new Promise(r => requestAnimationFrame(r));
await new Promise(r => requestAnimationFrame(r));
el.style.opacity = '0.98';
await new Promise(r => requestAnimationFrame(r));

document.title = 'animating';
```

```typescript
// 修复代码
// We deliberately DO NOT bring the main window forward up front...
// Wait until the overlay reports the WAAPI animation has actually begun...
const overlayMs = 620;
const dataUrl = srcFrame ? await this.imagePathToDataUrl(result.imagePath) : null;
let overlayHandle: { started: Promise<void>; closed: Promise<void> } | null = null;
```

**根因深入分析**：

这是典型的**视觉开始时间 ≠ 代码调用时间**问题。调用 `.animate()` 并不等于用户已经看到了正确首帧；`show()` 主窗口也不等于 overlay 已经建立视觉主导。真正需要同步的是“首帧已在源位置渲染完成，且即将开始移动”的瞬间。之前缺少这个明确定义，导致主进程与渲染进程各自按“自己的开始时间”行动，从而错位。

---

### 问题 3: 多段 WAAPI 动画串联导致微卡顿，飞行手感生硬

**文件**: `electron/services/appshotOverlay.ts`

**问题**：早期动画使用多次 `.animate()` 分阶段串联，并在阶段之间通过 `await flyAnim.finished` 等待。这会引入：
- 每段动画的 handoff seam
- 微小时序抖动
- 多个 easing 叠加后的手感失真
- 用户感知为“飞行不丝滑”“动画 stiff”

```typescript
// 问题代码
// the previous version split the choreography across multiple .animate() calls
// chained via `await flyAnim.finished`, which introduced micro-stutters at
// each handoff.
```

以及旧方案中的分段参数：

```typescript
// 问题代码
const t1Flash = 140;
const t2Lift = 220;
const t3Hover = 120;
const t4Fly = Math.max(360, totalMs - (t1Flash + t2Lift + t3Hover + 240));
const t5Snap = 240;
```

**修复**：重写为**单一 WAAPI 时间线**，将 materialise、shrink、hover、fly、compress、bloom、settle、fade 全部放入一个 keyframes 数组中，用 offset 和 per-keyframe easing 表达阶段人格，但不再拆分成多个 animation 对象。

```typescript
// 修复代码
// ONE continuous timeline, ~totalMs total. Per-keyframe easings give each
// segment its own personality without breaking the interpolation chain.
const anim = shot.animate(
  [
    // Materialise at source full size.
    { transform: 'translate(0, 0) scale(1, 1)',
      borderRadius: '${p.radius}px',
      opacity: 0,
```

并去掉中途 flash 与分段组合：

```typescript
// 修复代码
// Single-pass continuous animation. Earlier versions broke this into
// multiple `.animate()` calls chained via `await flyAnim.finished`, which
// introduced micro-stutters at each handoff
```

**根因深入分析**：

动画不是“效果叠加”的问题，而是“连续运动学”的问题。多段 `.animate()` 从 API 角度可行，但在感知层会破坏速度、加速度和视觉注意力的连续性。尤其 Appshots 是一个非常短、非常频繁的微交互，一点点 seam 都会被放大。此类交互更适合统一时间线，而非阶段脚本式串联。

---

### 问题 4: 截图反馈延迟被误感知为“快门慢”

**文件**: `electron/main.ts`, `electron/services/appshotSound.ts`

**问题**：真实截图路径依赖 ScreenCaptureKit 与守护进程 RPC，存在客观延迟。首版没有在热键按下时给出即时感官反馈，用户会将“没有立即听见/看见反应”理解为“截图动作本身延迟”。

```typescript
// 问题代码
// what the user perceives as "delay" is the lack of *any* feedback
// between pressing the hotkey and seeing the animation
```

**修复**：在主进程启动时预生成并缓存快门 WAV，热键 `down` 到达时立即播放，不依赖 BrowserWindow 或 WebAudio 初始化，从而把“系统正在响应”即时传达给用户。

```typescript
// 修复代码
import { prewarmShutterSound } from './services/appshotSound';

registerAppshotIpc();
// Generate + cache the shutter WAV at startup so the first hotkey press
// is instant. Cheap (~5KB written once to userData).
prewarmShutterSound();
```

同时后续迭代优化了音效本身的质感：

```typescript
// 修复代码
function shutterWavPath(): string {
    return path.join(app.getPath('userData'), 'appshot-shutter-v2.wav');
}

const SR = 44100;
const totalMs = 280;

const partials = [
    { freq: 880.0, decay: 11, amp: 0.34 },
    { freq: 1320.5, decay: 17, amp: 0.22 },
    { freq: 1761.2, decay: 22, amp: 0.16 },
    { freq: 2637.4, decay: 30, amp: 0.1 },
    { freq: 4434.1, decay: 50, amp: 0.05 },
];
```

**根因深入分析**：

这里暴露的是**系统实际延迟**与**用户感知延迟**的区别。即便截图耗时不变，只要用户在 50ms 内得到反馈，主观上就会认为系统是“立即响应的”。这类问题不能只从性能优化切入，还必须引入反馈设计。

---

### 问题 5: chip 物化时机与飞行动画不一致

**文件**: `electron/services/appshotService.ts`

**问题**：初始方案中，`appshot-shortcut-fired` 的发送时机要么太早，要么太晚：
- 太早：附件 chip 在飞行动画还未到达时就已经出现
- 太晚：overlay 已结束，chip 才出现，形成明显“卡一下”

这破坏了“截图飞入并沉积为 chip”的视觉因果关系。

```typescript
// 问题代码
// Fire the chip materialisation IPC IMMEDIATELY (in parallel with
// the overlay animation).
if (mainWin && !mainWin.isDestroyed()) {
    mainWin.webContents.send('appshot-shortcut-fired', { requestId, capture: result });
}
```

**修复**：引入 `overlayStarted` 状态，当 overlay 启动后，以 `overlayMs * 0.65` 的延迟发送事件，给渲染层留出文件读取、状态设置和图片预加载时间，使 chip 大致在 overlay snap-bloom 阶段物化。

```typescript
// 修复代码
let overlayStarted = false;

overlayStarted = true;
void playAppshotFlyOverlay({
    requestId,
    sourceFrameScreen: srcFrame,
```

```typescript
// 修复代码
if (mainWin && !mainWin.isDestroyed()) {
    if (overlayStarted) {
        const fireDelay = Math.round(overlayMs * 0.65);
        setTimeout(() => {
            const win = getMainWindow();
            if (!win || win.isDestroyed()) return;
            win.webContents.send('appshot-shortcut-fired', { requestId, capture: result });
        }, fireDelay);
    } else {
        mainWin.webContents.send('appshot-shortcut-fired', { requestId, capture: result });
    }
}
```

**根因深入分析**：

这是典型的**渲染完成时刻不可直接等同于事件发出时刻**。从主进程发 IPC 到用户真的看到 chip，中间还有文件 IO、React state、图片解码和布局。原实现以为“立即发事件 = 立即显示”，导致时序估计严重偏乐观。修复通过引入经验性时间窗口，部分弥补了“无显式渲染完成 ack”的问题。

---

### 问题 6: 落点几何使用当前 composer，而非附件出现后的未来位置

**文件**: `electron/services/appshotService.ts`

**问题**：目标矩形最初只基于当前 composer rect 估算，落点大致在输入框区域，而不是未来附件 chip 缩略图中心。结果是飞行动画最终“掉到 textarea 里”。

```typescript
// 问题代码
const chip = Math.min(132, Math.max(80, Math.min(r.width, r.height)));
return {
    x: r.left + 12 + window.screenX,
    y: r.top + 12 + window.screenY,
    width: chip,
    height: chip,
};
```

**修复**：根据真实 `AttachmentItem` 布局，改为以附件缩略图中心为目标，并将目标矩形调整为 56x56，围绕未来缩略图中心定位。

```typescript
// 修复代码
const chipSide = 56;
const thumbCenterX = r.left + 12 + 8 + 20; // px-3 + pl-2 + size-10/2
const thumbCenterY = r.top + 12 + 6 + 20;  // pt-3 + py-1.5 + size-10/2
return {
    x: thumbCenterX - chipSide / 2 + window.screenX,
    y: thumbCenterY - chipSide / 2 + window.screenY,
    width: chipSide,
    height: chipSide,
};
```

**根因深入分析**：

这里的问题不是“偏了 40px”，而是几何参照对象选错了。动画目标应该是**最终视觉对象**，而不是包含它的父容器。若目标是“附件缩略图”，则必须以缩略图中心而不是 composer 左上角作为落点。

---

### 问题 7: 未考虑 composer 在附件 materialise 后的动态位移

**文件**: `electron/services/appshotService.ts`

**问题**：即使对准了 chip 理论布局，测量时机仍然错误：探测发生在附件行还没出现之前，而 Chat 页的 composer 是底部锚定布局，附件插入后 composer 顶部会上移约 64px；Main 页 hero composer 则是居中增长，上移约 32px。原测量使用“当前 top”，导致实际落点继续偏下。

```typescript
// 问题代码
const chipSide = 56;
const thumbCenterX = r.left + 12 + 8 + 20;
const thumbCenterY = r.top + 12 + 6 + 20;
```

**修复**：根据 `composer.bottom` 到 `viewport.bottom` 的 gap 判断锚定方式：
- `< 80px`：底部锚定（Chat 页），`upShift = 64`
- 否则：居中布局（Main 页），`upShift = 32`

然后用 `futureComposerTop = r.top - upShift` 预测附件 materialise 后的未来位置，再以未来第一枚 chip 缩略图中心计算落点。

```typescript
// 修复代码
const bottomGap = window.innerHeight - r.bottom;
let upShift;
if (bottomGap < 80) upShift = 64;
else upShift = 32;
const futureComposerTop = r.top - upShift;
const chipSide = 56;
const thumbCenterX = r.left + 41;
const thumbCenterY = futureComposerTop + 39;
return {
    x: thumbCenterX - chipSide / 2 + window.screenX,
    y: thumbCenterY - chipSide / 2 + window.screenY,
    width: chipSide,
    height: chipSide,
};
```

**根因深入分析**：

这是一个典型的**测量的是当前布局，目标却在未来布局**的问题。动画目标不是一个静态 DOM 节点，而是“状态更新后即将生成的 UI 位置”。如果没有把“布局变化”纳入模型，测量再精确也会错。此类场景本质上需要做**未来几何预测**，而不是单纯读取当前 DOM rect。

---

### 问题 8: 主窗口前置触发 macOS Spaces 跳转，打断用户上下文

**文件**: `electron/services/appshotService.ts`

**问题**：当 Alma 主窗口被固定在另一个 Space 时，调用 `show()/focus()` 会让 macOS 切换到 Alma 所在 Space。用户本意是从当前 Space 的源应用截图，却被系统突然切走，造成强烈干扰。

```typescript
// 问题代码
if (mainWin && !mainWin.isDestroyed()) {
    if (mainWin.isMinimized()) mainWin.restore();
    mainWin.show();
    mainWin.focus();
}
```

**修复**：在 macOS 上，前置前临时调用 `setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: true })`，让主窗口跟随用户当前 Space 显示；在下一次 `blur` 时恢复原有工作区绑定。

```typescript
// 修复代码
if (mainWin && !mainWin.isDestroyed()) {
    if (process.platform === 'darwin' && !mainWin.isVisibleOnAllWorkspaces()) {
        mainWin.setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: true });
        const revert = () => {
            if (!mainWin.isDestroyed()) {
                mainWin.setVisibleOnAllWorkspaces(false);
            }
            mainWin.removeListener('blur', revert);
        };
        mainWin.once('blur', revert);
    }
    if (mainWin.isMinimized()) mainWin.restore();
    mainWin.show();
    mainWin.focus();
}
```

**根因深入分析**：

这里暴露的是**桌面环境语义**被忽略。窗口“显示出来”在 macOS 上并不是单纯的可见性操作，还牵涉工作区归属。对系统层行为缺乏约束，就会出现功能没错但工作流被破坏的问题。

---

### 问题 9: 截图落地后未自动聚焦 composer，打断输入链路

**文件**: `src/pages/Chat.tsx`, `src/pages/Main.tsx`

**问题**：截图已经成功附加，但输入框没有获得焦点，用户想立即输入还需手动点击，造成额外操作。

```typescript
// 问题代码
handleFileSelect(file, r.dataUrl, 'image/jpeg', shot.imagePath);
```

**修复**：在附件选择完成后立即聚焦 textarea，使用户在截图落地瞬间即可继续输入。

```typescript
// 修复代码
handleFileSelect(file, r.dataUrl, 'image/jpeg', shot.imagePath);
// Focus the composer so the user can start typing the
// prompt immediately as the shot lands — saves a click.
textAreaRef.current?.focus();
```

**根因深入分析**：

这类问题看似是“小体验”，但在 Appshots 这种“截图即提示词上下文”的场景里，截图和输入是同一连续动作。少一次聚焦，就会破坏连续性。功能链路完成不等于任务链路完成。

---

### 问题 10: 附件 chip 缺少应用图标，降低上下文识别性

**文件**: `src/atoms/appshot.ts`, `src/pages/Chat.tsx`, `src/pages/Main.tsx`, `src/components/ai-elements/prompt-input.tsx`

**问题**：截图附件在 composer 中只显示缩略图，没有来源应用的图标信息。对于多 app 高频截图场景，用户难以快速辨认截图来源上下文。

```typescript
// 问题代码
// "The chip in the composer should also show the app icon"
```

**修复**：将 `iconDataUrl` 纳入 `HiddenAppshotContext`，和 `axText` 一起存储；在 AttachmentItem 中渲染缩略图右下角的圆形应用图标 badge。

```typescript
// 修复代码
// added iconDataUrl to HiddenAppshotContext, both Chat.tsx and Main.tsx
// now stash it alongside the AX text payload, and AttachmentItem
// in prompt-input.tsx renders a small circular icon overlay
```

**根因深入分析**：

这不是 correctness bug，而是**语义可识别性缺失**。Appshots 附件不仅是图片，更是“来自哪个应用、附带什么上下文”的认知载体。UI 若不表达来源语义，会降低用户对系统推理输入的可控感。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `3cc51104` | fix(appshots): hide AX-XML from user, sync animation handoff |
| `e1b24648` | feat(appshots): instant shutter, smooth single-pass fly, persistent chip icon |
| `2cf02f0d` | fix(appshots): land on attachment chip + focus composer on arrival |
| `c6f631da` | fix(appshots): predict future composer.top by anchoring mode |
| `36de3f08` | fix(appshots): follow the user's Space instead of swapping them to alma's |
| `470030ba` | feat(appshots): refined bell-tail shutter sound + chip timing fix |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **隐藏上下文泄漏** | 高 | 用户会在输入框和消息中看到原始 `<appshot>...</appshot>` AX-XML，影响可读性并可能误编辑 |
| **核心动画错误** | 高 | 飞行动画首帧闪烁、起飞不自然、轨迹生硬，破坏 Appshots 核心体验 |
| **落点不准确** | 高 | 截图视觉上掉入 textarea 而不是附件 chip，造成“功能不可信”的感知 |
| **时序错位** | 中 | chip 过早或过晚出现，无法形成自然“落地”效果 |
| **快捷操作被打断** | 中 | 截图后 composer 未自动聚焦，用户需要额外点击 |
| **Spaces 工作流中断** | 高 | 用户可能被强制切换到 Alma 所在 Space，脱离原工作上下文 |
| **反馈延迟感知** | 中 | 缺乏即时音效让用户误以为截图动作本身延迟 |
| **来源语义不足** | 低 | 附件 chip 没有 app icon，降低来源辨识度 |

## 经验教训

### 1. 隐藏模型上下文必须与用户可编辑文本彻底分离

AX-XML 属于系统补充上下文，不应进入用户输入域。任何“供模型使用但不应由用户直接编辑”的内容，都必须有独立存储、传输和渲染通道。

**行动项**: 为“隐藏上下文”建立统一的数据模型与发送协议，禁止通过 composer 字符串拼接注入。

### 2. 动画系统必须基于“视觉真实开始时刻”做跨进程同步

对于截图、动画、窗口前置这类跨主进程/渲染进程协作，不能以函数调用时刻作为同步依据。必须定义明确的视觉生命周期事件，例如“图片已 decode、首帧已在源位置渲染、动画即将开始”。

**行动项**: 为 overlay / animation 建立标准握手机制（started / landed / closed），禁止无确认的 fire-and-forget 视觉编排。

### 3. 几何测量必须考虑未来布局，而不是只读取当前 DOM

当目标对象会因状态变化而改变布局位置时，读取当前 `getBoundingClientRect()` 只会得到“旧世界”的坐标。对于附件 materialise、列表插入、弹层展开等场景，需要显式建模未来几何。

**行动项**: 建立“动态布局目标测量规范”，要求说明目标是当前 rect、预测 rect，还是渲染完成后的 ack rect。

### 4. 桌面应用的系统语义与 Web 页面不同

在 Electron/macOS 中，`show()`、`focus()`、workspace 行为、全屏可见性都带有系统层副作用。不能把桌面窗口激活当作普通 DOM 显示逻辑处理。

**行动项**: 为窗口管理建立平台行为清单，覆盖 Spaces、Mission Control、全屏、最小化恢复等场景。

## 预防措施

### 短期
- [ ] 为 Appshots 增加 E2E 用例：验证 AX-XML 不出现在输入框和消息气泡中
- [ ] 增加动画落点截图测试，覆盖 Chat 页与 Main 页两种 composer 布局
- [ ] 为 overlay 启动、主窗口前置、chip 物化增加埋点日志，记录实际时序
- [ ] 增加 macOS Spaces 手工回归 checklist，验证不同 Space 固定策略
- [ ] 为 appshot 发送链路补充隐藏上下文与附件解绑测试

### 长期
- [ ] 将 Appshots 重构为显式状态机：`capturing -> overlay-started -> window-ready -> chip-materialized -> focused`
- [ ] 建立统一的“隐藏上下文附件”架构，支持图片、AX、来源应用图标等多模态元数据
- [ ] 引入 renderer ack 机制，用实际“chip 已渲染”回执替代基于经验值的延迟发送
- [ ] 构建跨布局几何预测工具，避免在各处手写 padding/margin 常量
- [ ] 为高频微交互建立设计验收标准，覆盖首帧稳定性、时序一致性、焦点管理和系统级副作用

## 相关文档

- `electron/services/appshotOverlay.ts` - 截图飞行 overlay 窗口、WAAPI 动画与 started/closed 握手
- `electron/services/appshotService.ts` - Appshots 主流程、窗口前置、目标位置测量、IPC 时序控制
- `electron/services/appshotSound.ts` - 快门音生成、缓存与即时播放
- `electron/main.ts` - Appshots 初始化与快门音预热
- `src/atoms/appshot.ts` - Appshots 隐藏上下文状态定义
- `src/pages/Chat.tsx` - 聊天页附件接收、隐藏上下文存储、composer 聚焦
- `src/pages/Main.tsx` - 新建会话页附件接收、隐藏上下文存储、composer 聚焦
- `src/components/ChatMessageCard.tsx` - 用户消息气泡中 `<appshot>` 隐藏块剥离
- `src/components/settings/AppshotsSettings.tsx` - Appshots 设置文案更新
- `src/components/ai-elements/prompt-input.tsx` - 附件 chip 与 app icon badge 渲染