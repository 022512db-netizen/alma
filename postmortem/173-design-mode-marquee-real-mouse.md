# Postmortem: 设计模式选框支持真实鼠标操作

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-173 |
| **严重级别** | P1 - 功能严重缺陷 |
| **影响范围** | 所有尝试使用预览设计模式自由区域选框（marquee）的用户 |
| **发生时间** | 2026-07-29 15:55 ~ 2026-07-29 17:53 |
| **持续时间** | 约 2 小时 |
| **修复 Commits** | 3 个 |

## 事故描述

设计模式新上线了“自由区域选框”功能，允许用户在预览页面通过鼠标拖拽绘制任意矩形区域，替代原先只能锁定完整 DOM 元素的限制。功能上线后，使用物理鼠标（真实鼠标）的用户发现：

- **选框拖拽完全失效**：在页面上按下并拖动鼠标时，不会出现选框（marquee），页面行为退化为原有的元素点选，无法选中任何自由区域。
- **设计模式偶发完全无响应**：部分情况下，整个检查器注入失败，设计模式界面变成死屏，无法进行任何选取操作。

问题仅在真实硬件（鼠标、触控板）上出现，自动化合成事件（程序派发）的测试却全部通过，导致功能在发布时未被有效拦截。事故持续约 2 小时，通过两次快速修复（Commit `a0425ad2` 和 `50474cea`）恢复了真实鼠标的选框交互。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-29 15:55 | 发布自由区域选框功能，支持拖拽绘制任意区域 | `05eddd30` |
| 2026-07-29 17:47 | 修复设计模式脚本注入失败、原生拖放劫持选框拖拽（修复合成测试无法覆盖的真实鼠标问题） | `a0425ad2` |
| 2026-07-29 17:53 | 修复 pointerdown 事件被错误地 preventDefault 导致全部兼容鼠标事件被抑制（真实鼠标完全无法触发选框拖拽） | `50474cea` |

## 根因分析

### 问题 1: 注入脚本截断导致 ReferenceError，设计模式完全不可用

**文件**: `electron/tools/iabManager.ts`（内联脚本 `IAB_INSPECT_SCRIPT`）

**问题**：在开发选框功能时，页面注入脚本中存在一段被截断的遗留代码——`dragstart` 与 `selectstart` 事件监听器已注册，但对应的处理函数 `onNativeDrag` 缺失。这导致整个注入脚本在运行时抛出 `ReferenceError`，检查器初始化中断，设计模式界面无法显示任何覆盖层，用户看到的是“完全死掉”的设计模式。

（Commit `05eddd30` 中实际上并没有注册这两个事件，但根据 `a0425ad2` 的提交信息，此前的一次不完整编辑已经在脚本中留下了无处理函数的监听器注册。无论起因如何，最终现象是注入失败。）

**修复**：在 Commit `a0425ad2` 中补充了缺失的处理函数，并正确管理了事件的生命周期（注入时添加、清理时移除）。

```javascript
// 修复代码（添加 onNativeDrag 函数，并正确注册/移除）
// 新增处理函数
function onNativeDrag(e) { swallow(e); }

// 注入时注册
window.addEventListener('dragstart', onNativeDrag, true);
window.addEventListener('selectstart', onNativeDrag, true);

// 清理时移除
window.removeEventListener('dragstart', onNativeDrag, true);
window.removeEventListener('selectstart', onNativeDrag, true);
```

### 问题 2: 真实鼠标拖拽被原生 HTML5 拖放劫持

**文件**: `electron/tools/iabManager.ts`（内联脚本）

**问题**：即使脚本注入成功，当用户从 `<img>`、`<a>` 等元素上开始拖拽时，浏览器会触发原生 HTML5 Drag & Drop（dragstart 事件）。一旦原生 DnD 启动，页面将停止接收 `mousemove` 和 `mouseup` 事件，导致选框完全无法更新或结束。合成事件测试直接从 CDP 派发鼠标事件，不会触发原生拖放路径，因此该缺陷被遗漏。

**修复**：在捕获阶段监听并阻止 `dragstart` 和 `selectstart` 的默认行为，彻底禁止原生拖放干扰自定义选框交互。

```javascript
// 问题代码（未阻止原生拖放）
// 在 onDown 或脚本中没有对 dragstart/selectstart 做任何处理

// 修复代码
function onNativeDrag(e) { swallow(e); } // swallow 内部调用 preventDefault + stopPropagation
window.addEventListener('dragstart', onNativeDrag, true);
window.addEventListener('selectstart', onNativeDrag, true);
```

### 问题 3: pointerdown 的 preventDefault 导致兼容鼠标事件流被抑制（关键根因）

**文件**: `electron/tools/iabManager.ts`（内联脚本 `IAB_INSPECT_SCRIPT`）

**问题**：选框的拖拽生命周期完全建立在 `mousedown` → `mousemove` → `mouseup` 事件上。然而，所有鼠标事件在物理设备上都由指针事件（Pointer Events）降级而来。根据 Pointer Events 规范，**一旦 `pointerdown` 事件被 `preventDefault()`，浏览器将完全抑制后续的兼容鼠标事件（`mousedown`、`mousemove`、`mouseup`），仅保留 `click`**。Commit `05eddd30` 中的 `onDown` 对所有事件类型无条件调用了 `swallow(e)`，该函数内包含 `e.preventDefault()`。这导致在真实硬件上，pointerdown 被取消，后续鼠标事件流彻底消失——选框拖拽检测不到任何 mousemove/mouseup，永远无法启动。自动化测试直接调度 `mousedown`/`mousemove`/`mouseup`，绕过了指针事件层，因此完全察觉不到该破坏。

```javascript
// 问题代码（Commit 05eddd30）
function onDown(e) {
    if (inPanel(e.target)) return;
    swallow(e);  // 对所有事件（包括 pointerdown）调用了 preventDefault
    if (e.type === 'mousedown' && phase === 'pick' && e.button === 0) {
        dragStart = { x: e.clientX, y: e.clientY, px: e.clientX + scrollX, py: e.clientY + scrollY };
        return;
    }
    // … mouseup 处理 …
}
```

```javascript
// 修复代码（Commit 50474cea）
function onDown(e) {
    if (inPanel(e.target)) return;
    if (e.type === 'pointerdown') {
        // 绝不对 pointerdown preventDefault：取消它会抑制所有兼容鼠标事件，
        // 导致依赖 mousedown/mousemove/mouseup 的选框拖拽在真实鼠标上完全失效。
        // 仅停止传播即可阻止页面响应，保持默认行为让鼠标事件流继续。
        if (e.stopImmediatePropagation) e.stopImmediatePropagation();
        else e.stopPropagation();
        return;
    }
    swallow(e);
    // … 后续 mousedown/mouseup 逻辑不变 …
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `05eddd30` | feat(preview): 新增强自由区域选框功能（引入本事故） |
| `a0425ad2` | fix(preview): 修复注入脚本截断导致的 ReferenceError；阻止原生 HTML5 拖放劫持，使选框在 real mouse 下可工作 |
| `50474cea` | fix(preview): 修复 pointerdown 被 preventDefault 导致所有鼠标事件被抑制的致命缺陷，最终让物理鼠标正确触发选框拖拽 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全不可用** | 高 | 使用物理鼠标的用户无法绘制自由区域，选框拖拽不出任何反馈 |
| **设计模式死机** | 高 | 部分场景下检查器注入失败，整个设计模式无法启动，无选取能力 |
| **用户困惑** | 中 | 用户以为新功能无效或操作方式有误，信任度下降 |
| **自动化测试覆盖缺失** | 中 | 合成事件测试全部通过，导致有缺陷的功能直接上线，未暴露真实输入问题 |

## 经验教训

### 1. 合成事件测试不能替代物理设备验证

自由区域选框的拖拽逻辑完全依赖多事件序列（pointerdown → mousedown → mousemove → mouseup），而浏览器对真实设备与合成事件的处理路径差异巨大（尤其 Pointer Events 规范对鼠标兼容事件的抑制机制）。自动化 E2E 测试虽然可以覆盖基础流程，但无法模拟真实硬件的事件降级、原生拖放启动等行为。

**行动项**: 对所有涉及鼠标/指针拖拽的交互，必须增加基于真实输入设备（或使用 CDP `Input.dispatchMouseEvent` 模拟真实鼠标路径）的回归用例，并确保 CI 环节中包含这种模式。

### 2. 深刻理解 Pointer Events 规范中的 preventDefault 副作用

`pointerdown` 的 `preventDefault()` 是兼容鼠标事件的“总开关”。许多开发者习惯在 down 事件中 preventDefault 以阻止页面选择或拖动，却不知道这会导致后续所有鼠标事件被吞噬。本次事故中，一个看似无害的 `swallow()` 彻底摧毁了基于鼠标事件的交互。

**行动项**: 在团队内部开展 Pointer Events 规范培训；代码审查时重点检查 `pointerdown` / `touchstart` 的 `preventDefault()` 使用；考虑添加 ESLint/自定义规则禁止对 `pointerdown` 调用 `preventDefault()`，除非有明确注释说明理由。

### 3. 防止浏览器原生行为劫持自定义交互

在页面上实现拖拽选框、区域选取等交互时，必须显式阻止浏览器的默认拖放行为（`dragstart`）以及文本选择（`selectstart`），尤其是在 `<img>`、`<a>` 等可拖拽元素上开始操作时，否则自定义逻辑会被原生 DnD 进程彻底中断。

**行动项**: 建立“自定义拖拽交互”检查清单，包含必选项：阻止 `dragstart`/`selectstart` 的默认行为；审查现有所有自定义拖拽组件是否已做防护。

## 预防措施

### 短期
- [ ] 为选框拖拽流程添加基于 CDP `Input.dispatchMouseEvent`（模拟物理鼠标路径）的自动化测试，确保 pointer → mouse 完整事件链正常工作。
- [ ] 检查项目中其他使用 `pointerdown` / `touchstart` 的位置，确认是否存在不必要的 `preventDefault`，避免类似抑制鼠标事件的隐患。
- [ ] 补充文档，警示在 `pointerdown` 中使用 `preventDefault` 的风险。

### 长期
- [ ] 搭建包含不同输入设备（鼠标、触控板、触屏）的跨设备回归测试流水线。
- [ ] 将 Pointer Events 与 Mouse Events 的兼容性规则纳入代码规范与静态分析规则，防止未来再次引入同类缺陷。
- [ ] 对自定义拖拽交互抽取出通用的 Hook/工具库，统一处理原生事件抑制与指针事件兼容。

## 相关文档

- `electron/tools/iabManager.ts` - 注入脚本 `IAB_INSPECT_SCRIPT`，包含选框绘制逻辑、事件处理
- `src/atoms/elementPick.ts` - 选框数据模型定义 (`PickedElementInfo`, `PickedElementItem`)
- `src/pages/Chat.tsx` - 聊天页面消费选取结果的上层逻辑