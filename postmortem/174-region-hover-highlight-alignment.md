# Postmortem: 区域悬停高亮对齐

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-174 |
| **严重级别** | P3 - 低（用户体验/视觉表现问题） |
| **影响范围** | 所有使用元素拾取功能中“区域”卡片项的用户 |
| **发生时间** | 2026-07-29 18:07 ~ 2026-07-29 18:16 |
| **持续时间** | 约 9 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

在元素拾取卡片中，当用户悬停一个 **区域型**（REGION）行项目时，预览面板应该用高亮框精确标出用户当初手动绘制的矩形区域。然而该功能上线后出现了两个层面上的错位与失准：

1. **高亮了错误的目标**：传入高亮的不是区域的页面坐标矩形，而是该区域的最小包含元素的 CSS 选择器。平台会按此选择器高亮整个容器元素，导致高亮区域远大于用户绘制的实际框。
2. **绘制位置偏移**：即使拿到了正确的页面坐标，当时使用 CDP 的 `Overlay.highlightRect` 方法绘制高亮框，由于 `Overlay` 域的坐标空间与本场景中的页面 CSS 像素不一致，高亮框最终落在错误的位置上（相对于实际绘制区域发生了偏移），并且在合成器层的绘制无法被截图验证，调试极其困难。

这两个问题导致用户看到的高亮区域与原始绘制的区域框严重不符，可能严重误导对“已选择区域”的判断，尤其是在布局复杂或含滚动的页面中。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-29 18:07 | 初步实现区域卡片悬停高亮，但使用了容器选择器，且通过 `Overlay.highlightRect` 绘制，出现错位 | `ba90aa3a` |
| 2026-07-29 18:16 | 彻底修复高亮对齐：改用页面内绝对定位 DOM 元素替代 CDP Overlay 协议，确保坐标精确落在用户绘制的矩形上 | `a9cd4af9` |

## 根因分析

### 问题 1：区域悬停高亮错误使用容器选择器

**文件**: `src/atoms/elementPick.ts`、`src/components/ChatMessageCard.tsx`、`src/components/artifacts/preview/PreviewContainer.tsx` 及相关前后端通道

**问题**：
区域拾取的数据结构中虽然已经记录了 `pageRect`（页面坐标下的矩形），但在向卡片项 (`PickedElementCardItem`) 提供高亮标识时，却仍然沿用了元素拾取的逻辑——使用 `sel`（容器 CSS 选择器）来驱动高亮。这导致悬停一个区域行时，预览面板实际执行的是对容器的 `highlightElement`，高亮的是整个容器元素，而非用户绘制的精确矩形框。此外，预览容器中高亮类型 `previewHighlightAtom` 只支持字符串类型的 CSS 选择器，无法传递矩形参数，限制了扩展。

```typescript
// 问题代码（pickedCardData 函数内） —— 只提取 sel，未使用 r 字段
sel: (el.kind === 'region' ? el.container?.selector : el.selector) || undefined,
// 没有 r 字段传递 pageRect

// 预览容器只处理字符串选择器
if (highlightSelector) void iab.highlightElement(workspaceId, highlightSelector);
```

**修复**：
1. 在 `PickedElementCardItem` 接口中新增 `r` 字段，传递区域的 `pageRect`。
2. 扩展 `previewHighlightAtom` 的类型，使其可以接受 `{ pageRect: ... }` 对象。
3. 在卡片行 `onMouseEnter` 时，若存在 `r` 则将对象型高亮标识写入状态，而非选择器字符串。
4. 在预览容器中检测高亮标识类型，若是对象则调用新增的 `highlightRegion` 桥接方法，传入矩形坐标。
5. 新增完整的 IPC 通道（`iab:highlight-rect`、`preload` 暴露 `highlightRegion`），后端 `IabManager` 首次实现了 `highlightRect` 方法（此时仍使用 `Overlay.highlightRect`）。

```typescript
// 修复代码（pickedCardData 函数内）
r: el.kind === 'region' ? el.pageRect : undefined,

// 预览容器内分派处理
if (highlightSelector && typeof highlightSelector === 'object') {
    void iab.highlightRegion?.(workspaceId, highlightSelector.pageRect);
} else if (highlightSelector) {
    void iab.highlightElement(workspaceId, highlightSelector);
}
```

---

### 问题 2：`Overlay.highlightRect` 坐标空间不匹配导致绘制错位

**文件**: `electron/tools/iabManager.ts`

**问题**：
首个修复提交为 `IabManager` 添加了 `highlightRect` 方法，意图通过 Chrome DevTools Protocol 的 `Overlay.highlightRect` 在预览页面上原地绘制高亮矩形。实现时它获取了当前视口滚动偏移量 (`scrollX`, `scrollY`)，并将页面坐标减去滚动量来转换为视口坐标。然而 `Overlay` 域的坐标空间与页面的 CSS 像素并不一致 —— 它可能基于设备像素比或合成层坐标，导致在各种缩放、滚动条件下矩形位置偏移。同时，高亮绘制在合成层上，无法通过页面内截图或常规手段验证，调试异常困难。

```typescript
// 问题代码（首个 highlightRect 版本，位于 Commit ba90aa3a）
const scroll = await t.dbg.sendCommand('Runtime.evaluate', {
    expression: 'JSON.stringify({ x: scrollX, y: scrollY })',
    returnByValue: true,
});
const { x: sx = 0, y: sy = 0 } = JSON.parse(scroll?.result?.value ?? '{}');
await t.dbg.sendCommand('Overlay.highlightRect', {
    x: Math.round(pageRect.x - sx),
    y: Math.round(pageRect.y - sy),
    width: Math.round(pageRect.width),
    height: Math.round(pageRect.height),
    color: { r: 97, g: 175, b: 239, a: 0.18 },
    outlineColor: { r: 97, g: 175, b: 239, a: 0.9 },
});
```

**修复**：
彻底放弃 `Overlay.highlightRect` 方案，改为向页面注入一个具有唯一 ID (`__almaRegionHi`) 的绝对定位 `<div>` 元素。该元素采用页面 CSS 像素定位（`left`、`top` 直接使用拾取时记录的 `pageRect` 值），天然跟随页面滚动，且使用半透明蓝色背景与虚线边框精确复现视觉效果。清除高亮时一并移除该 DOM 节点。这一做法避免了 CDP 坐标转换的不确定性，且能通过普通截图工具验证。

```typescript
// 修复代码（Commit a9cd4af9 —— 替代整个方法体）
const x = Math.round(pageRect.x);
const y = Math.round(pageRect.y);
const w = Math.round(pageRect.width);
const h = Math.round(pageRect.height);
const js =
    `(() => {\n` +
    `  let el = document.getElementById('__almaRegionHi');\n` +
    `  if (!el) {\n` +
    `    el = document.createElement('div');\n` +
    `    el.id = '__almaRegionHi';\n` +
    `    el.style.cssText = 'position:absolute;z-index:2147483646;pointer-events:none;border:1.5px dashed rgba(97,175,239,0.95);background:rgba(97,175,239,0.16);box-sizing:border-box;margin:0;padding:0;';\n` +
    `    document.documentElement.appendChild(el);\n` +
    `  }\n` +
    `  el.style.left = '${x}px'; el.style.top = '${y}px';\n` +
    `  el.style.width = '${w}px'; el.style.height = '${h}px';\n` +
    `  el.style.display = 'block';\n` +
    `  return true;\n` +
    `})()`;
await this.evalInPage(t, js, false);
```

同时，`clearHighlight` 方法中增加了对该注入元素的清除逻辑，确保高亮框不残留。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `ba90aa3a` | 为区域卡片行添加悬停高亮支持：前后端通道、`highlightRect` 方法（初版，使用 `Overlay.highlightRect`）、预览容器分派逻辑。此版本存在容器选择器误用与绘制错位问题。 |
| `a9cd4af9` | 彻底修复区域高亮绘制错位问题：弃用 `Overlay.highlightRect`，改为注入页面绝对定位 DOM 元素，并更新清除逻辑。同时使高亮精确落在用户绘制的矩形框上。 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉对齐错误** | 中 | 区域悬停时高亮框显示在错误的元素上（容器而非绘制区域），或偏移到错误位置，使用户误判已选择区域。 |
| **功能可信度降低** | 中 | 用户可能认为区域拾取功能不可靠，影响对产品的信任，尤其在进行精确截图或再标注的场景下。 |
| **调试困难** | 低 | 开发团队难以通过常规截图验证 CDP 绘制的高亮位置，延长修复周期。 |

## 经验教训

### 1. 避免跨协议坐标空间假设

CDP `Overlay` 域的坐标空间定义与页面 CSS 像素并非天然一致，依赖滚动偏移的公式转换极易产生误差。对于需要在页面内容上精确定位的视觉元素，**优先使用页面内 DOM 元素定位**，不仅坐标一致，而且滚动跟随天然正确。

**行动项**：审查项目中所有使用 `Overlay.highlightRect` 或类似 CDP 坐标转换的场景，评估替换为页面注入 DOM 方案的可行性。

### 2. 数据类型设计应忠于原始语义

区域拾取明明已经存储了精确的 `pageRect`，但在状态传递和高亮类型定义时却被迫降维至 CSS 选择器，本质上丢失了重要信息。高亮功能的数据类型 (`previewHighlightAtom`) 应支持联合类型，让每种拾取类型携带自己最准确的高亮描述数据。

**行动项**：检查现有 `PickedElementCardItem` 及其他跨模块传递的数据结构，确保其字段设计能直接支撑核心交互，避免“用 A 数据表达 B 意图”的桥接模式。

### 3. 视觉回归验证应覆盖非截图层

CDP Overlay 绘制在合成层上，常规页面截图或 `html2canvas` 无法捕获，这使得对齐缺陷难以被发现和验证。对于此类非 DOM 覆盖的视觉效果，应提前评估可测试性并提供替代验证手段（如 devtools 协议截图或光学比较）。

**行动项**：为未来的 UI 叠加效果（如 Overlay、画中画）建立专门的视觉验证方案，避免依赖截图未覆盖的图层。

## 预防措施

### 短期
- [ ] 对区域拾取的悬停高亮添加 E2E 测试，覆盖不同滚动位置、DPR 及复杂布局。
- [ ] 审查代码库中所有 `Overlay.highlightRect` 调用，确认其坐标转换准确性或更换为 DOM 实现。
- [ ] 在 `PickedElementCardItem` 接口文档中明确每种高亮策略的适用条件。

### 长期
- [ ] 建立预览面板高亮功能的视觉回归测试，使用光学比对而非简单像素比较。
- [ ] 将页面注入式 DOM 高亮逻辑抽离为通用工具函数，供其他模块（如检查器元素高亮）复用。
- [ ] 引入 TypeScript 强制区分“选择器兼容高亮”与“矩形高亮”的类型窄化，避免运行时类型判断遗漏。

## 相关文档

- `src/atoms/elementPick.ts` - 拾取数据模型与高亮状态原子
- `src/components/ChatMessageCard.tsx` - 区域卡片行悬停交互
- `src/components/artifacts/preview/PreviewContainer.tsx` - 预览面板高亮分派逻辑
- `electron/tools/iabManager.ts` - 后端高亮绘制与清除实现
- `electron/main.ts` - IPC 通道注册
- `electron/preload.ts` - 预加载脚本桥接 API