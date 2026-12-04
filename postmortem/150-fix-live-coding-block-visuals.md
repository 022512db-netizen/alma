# Postmortem: 修复实时编程模块视觉错误

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-150 |
| **严重级别** | P3 - 轻微 (视觉体验问题) |
| **影响范围** | 所有使用 Strudel 实时编程模块并触发播放高亮或频谱可视化的用户 |
| **发生时间** | 问题引入时间未知，于 2026-07-12 修复 |
| **持续时间** | 约 10 分钟（修复提交窗口） |
| **修复 Commits** | 2 个 |

## 事故描述

Strudel 实时编程模块存在两个影响视觉呈现的缺陷：

1. **演奏高亮覆盖层错位与重叠**：当用户执行代码并通过 `mini-notation` 触发活动模式高亮时，高亮区块的位置通过测量隐藏 `<span>` 并叠加行高估算得出。这种方式无法感知真实字形（glyph）的边界，导致相邻行的高亮框紧密贴合，轮廓线相互重叠，视觉效果混乱；同时也不支持折行文本。

2. **频谱可视化画布模糊**：频谱波形 `<canvas>` 的底层缓冲固定为 256×48 像素，而 CSS 将其拉伸至卡片全宽显示。在高 DPI（如 Retina）屏幕上，缓冲像素被严重放大（约 8 倍），导致频谱柱状条呈现明显的模糊和锯齿。

两个问题均为单纯的视觉渲染缺陷，不涉及数据安全或功能逻辑，但会降低用户的专业工具使用体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-12 17:05 | 修复频谱画布模糊：使 backing store 匹配 display size × DPR | `c12f6480` |
| 2026-07-12 17:15 | 修复活动模式高亮：基于实际 DOM 文本节点和 Range 测量矩形 | `547a0623` |

## 根因分析

### 问题 1: 高亮覆盖层使用估算定位导致重叠与错位

**文件**: `src/components/ai-elements/strudel-block.tsx`

**问题**：`buildActiveOverlays` 函数通过手动分行、创建隐藏 `<span>` 来测量字符宽度和行高，进而计算 `left`、`top`、`width`、`height`。这种间接测量无法反映实际渲染时的合字、字体度量、换行等因素。同时将框高直接设为整个行高，导致相邻两行（如第 1 行的音符与第 2 行的声音名称）高亮框之间无间隙，轮廓线重叠 (`outline` 叠加)。此外，`outline-1.5` 类名在 Tailwind 中无实际效果（仅 1px 生效）。

```typescript
// 问题代码 – 使用隐藏 span 测量，高度固定为 lineHeight
function buildActiveOverlays(
    code: string,
    miniLocations: MiniLocation[],
    activeIds: Set<string>,
    codeRef: React.RefObject<HTMLElement | null>
): React.ReactNode[] {
    // ...
    const measureSpan = document.createElement('span');
    measureSpan.style.visibility = 'hidden';
    measureSpan.style.position = 'absolute';
    measureSpan.style.whiteSpace = 'pre';
    measureSpan.style.font = getComputedStyle(codeElement).font;
    document.body.appendChild(measureSpan);

    // 手动分行并逐行测量
    const lines = code.split('\n');
    // ... 计算 startLine, startCol, endLine, endCol
    if (startLine === endLine) {
        measureSpan.textContent = lines[startLine].substring(0, startCol);
        const leftOffset = measureSpan.offsetWidth;
        measureSpan.textContent = lines[startLine].substring(startCol, endCol);
        const width = measureSpan.offsetWidth;
        const lineHeight = parseFloat(getComputedStyle(codeElement).lineHeight) || 20;
        const topOffset = startLine * lineHeight;
        overlays.push(
            <div
                key={locId}
                className="absolute pointer-events-none rounded-sm bg-accent/20 outline outline-1.5 outline-accent ..."
                style={{
                    left: leftOffset,
                    top: topOffset,
                    width: Math.max(width, 4),
                    height: lineHeight, // 固定行高导致无间隙
                }}
            />
        );
    }
}
```

**修复**：不再进行手动文本测量，而是通过 `resolveTextOffset` 将全局字符偏移量映射到真实的 DOM 文本节点和局部偏移量，利用 `Range.getClientRects()` 获取精确的字形边界矩形。对于跨多个语法 token 的范围，按行合并矩形，使每一行得到一个独立且贴合实际字形的方框。同时将 `outline-1.5` 修正为 `outline-1`，并基于容器矩形进行定位，确保在滚动或 offset 父元素存在时仍准确。

```typescript
// 修复代码 – 通过 Range.getClientRects 获取真实字形矩形
function resolveTextOffset(root: HTMLElement, target: number): { node: Text; offset: number } | null {
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    let consumed = 0;
    let node = walker.nextNode() as Text | null;
    while (node) {
        if (target <= consumed + node.data.length) {
            return { node, offset: target - consumed };
        }
        consumed += node.data.length;
        node = walker.nextNode() as Text | null;
    }
    return null;
}

function buildActiveOverlays(miniLocations: MiniLocation[], activeIds: Set<string>, codeRef: React.RefObject<HTMLElement | null>): React.ReactNode[] {
    // ...
    const startPos = resolveTextOffset(codeElement, start);
    const endPos = resolveTextOffset(codeElement, end);
    const range = document.createRange();
    range.setStart(startPos.node, startPos.offset);
    range.setEnd(endPos.node, endPos.offset);

    // 按行合并矩形
    const lineRects: { left: number; top: number; right: number; bottom: number }[] = [];
    for (const rect of range.getClientRects()) {
        if (rect.width === 0 || rect.height === 0) continue;
        const last = lineRects[lineRects.length - 1];
        if (last && Math.abs(last.top - rect.top) < 1) {
            last.left = Math.min(last.left, rect.left);
            last.right = Math.max(last.right, rect.right);
            last.bottom = Math.max(last.bottom, rect.bottom);
        } else {
            lineRects.push({ left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom });
        }
    }

    lineRects.forEach((rect, index) => {
        overlays.push(
            <div
                key={`${locId}:${index}`}
                className="absolute pointer-events-none rounded-sm bg-accent/20 outline outline-1 outline-accent ..."
                style={{
                    left: rect.left - containerRect.left,
                    top: rect.top - containerRect.top,
                    width: Math.max(rect.right - rect.left, 4),
                    height: rect.bottom - rect.top, // 精确字形高度，自然产生行间间隙
                }}
            />
        );
    });
}
```

### 问题 2: Canvas 缓冲尺寸固定导致高 DPI 下模糊

**文件**: `src/components/ai-elements/strudel-block.tsx`

**问题**：`<canvas>` 元素的 `width` 和 `height` 属性被硬编码为 `256` 和 `48`，而 CSS 类 `w-full h-full` 将其显示尺寸拉伸为父容器的尺寸。在设备像素比（DPR）为 2 或更高的屏幕上，浏览器会将 256×48 像素的缓冲区放大绘制到数百 CSS 像素宽的画布上，严重损失清晰度。

```typescript
// 问题代码 – canvas 尺寸固定，无视显示大小与 DPR
<canvas ref={canvasRef} className="w-full h-full" width={256} height={48} />

// 绘制时直接使用 canvas.width / canvas.height
const draw = () => {
    const width = canvas.width;    // 256
    const height = canvas.height;  // 48
    // ...
    ctx.clearRect(0, 0, width, height);
    // ... 用 width, height 计算柱状
};
```

**修复**：移除固定的 `width` 和 `height` 属性，改用 `prepareCanvas` 函数动态根据画布的 `getBoundingClientRect()` 尺寸和 `devicePixelRatio` 设置 backing store 大小，并结合 `setTransform` 进行 DPR 缩放。同时，在空闲状态绘制基准线时及窗口 resize 时同步重绘，并断开 ResizeObserver 以避免内存泄漏。

```typescript
// 修复代码 – 动态匹配 backing store，每次绘制前调用 prepareCanvas
const prepareCanvas = () => {
    const dpr = window.devicePixelRatio || 1;
    const rect = canvas.getBoundingClientRect();
    const pixelWidth = Math.max(1, Math.round(rect.width * dpr));
    const pixelHeight = Math.max(1, Math.round(rect.height * dpr));
    if (canvas.width !== pixelWidth || canvas.height !== pixelHeight) {
        canvas.width = pixelWidth;
        canvas.height = pixelHeight;
    }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    return { width: rect.width, height: rect.height };
};

// 在 draw 函数内：
const draw = () => {
    const { width, height } = prepareCanvas();
    // 后续使用 width, height 进行绘制，对应 display 坐标
};

// 空闲状态绘制同样使用 prepareCanvas
const drawIdle = () => {
    const { width, height } = prepareCanvas();
    ctx.clearRect(0, 0, width, height);
    // ...
};
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `c12f6480` | 修复频谱画布在高 DPI 下模糊：动态调整 backing store 尺寸并适配 devicePixelRatio |
| `547a0623` | 修复活动模式高亮覆盖层的定位与重叠：基于 DOM Range 精确测量字形，按行合并矩形 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉模糊** | 低 | 频谱可视化在高分辨率屏幕上呈现严重的模糊和锯齿，影响数据呈现的美观和可读性 |
| **高亮重叠** | 低 | 播放时的高亮覆盖层在相邻行之间轮廓重叠，视觉上脏乱，干扰代码阅读 |
| **折行缺失** | 低 | 原先测量方式不支持折行文本的高亮，若代码自动换行则高亮位置完全错误 |

这些问题不涉及功能失效、数据错误或安全风险，仅降低产品的专业感和用户体验。

## 经验教训

### 1. 避免用估算技术替代真实 DOM 测量

在代码编辑器中定位字符高亮时，使用隐藏元素测量文本宽度和行高是一种常见的懒惰模式，但在现代浏览器中，`Range.getClientRects()` 可以精确获取任何文本范围的实际渲染矩形，且能正确处理合字、换行、不同字体度量等复杂情况。应当优先使用真实测量手段。

**行动项**：在涉及文本高亮、注释提示等任何需要精确定位的场景，建立使用 `Range` API 或 `Element.getBoundingClientRect()` 的开发规范，避免自己计算偏移。

### 2. Canvas 渲染必须考虑设备像素比和显示尺寸

将 backing store 固定为某个绝对值而通过 CSS 拉伸是常见的性能误区，会导致高 DPI 设备上的渲染质量严重下降。任何 Canvas 或 WebGL 渲染都应将缓冲尺寸设置为 `displaySize × devicePixelRatio`，并随窗口大小变化动态调整。

**行动项**：创建一个共享的 Canvas 工具 Hook 或组件，内置 DPR 适配、ResizeObserver、尺寸同步逻辑，确保项目中所有 Canvas 视觉效果一致清晰。

### 3. 视觉问题虽轻微但影响专业工具信任感

实时编程和音频可视化是产品的核心亮点，即便只是视觉缺陷（模糊、重叠）也会让用户对工具的成熟度产生质疑。应将这类问题视为“体验级” Bug，在视觉验收测试中纳入检查点。

**行动项**：在回归测试 checklist 中增加“高 DPI 屏幕视觉检查”和“播放高亮验收”项目。

## 预防措施

### 短期

- [ ] 审查项目中其他使用 `document.createElement('span')` 进行文本测量的地方，评估是否可替换为 `Range` 测量（除性能极度敏感的路径外）
- [ ] 为 `<canvas>` 创建统一封装组件，集中处理 `devicePixelRatio` 和尺寸同步
- [ ] 在 CI 中添加视觉审查快照，覆盖 Strudel 模块的播放态和空闲态

### 长期

- [ ] 建立视觉渲染最佳实践文档，明确文本定位、Canvas 渲染、动画性能的编码规范
- [ ] 将 `Range.getClientRects()` 封装为通用工具函数，方便团队复用
- [ ] 引入基于 Playwright 或 Storybook 的视觉回归测试，监控高亮和 Canvas 渲染是否发生变化

## 相关文档

- `src/components/ai-elements/strudel-block.tsx` – Strudel 实时编程组件，包含高亮覆盖层与频谱 Canvas 的全部逻辑