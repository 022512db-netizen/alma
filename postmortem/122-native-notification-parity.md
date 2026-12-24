# Postmortem: 原生通知默认切换与能力对齐问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-122 |
| **严重级别** | P1 - 高优先级（核心体验与交互一致性问题） |
| **影响范围** | 所有 macOS 平台使用应用内原生通知能力的用户，尤其是开发环境默认切换到原生 NSWindow/NSPanel 路径后的通知展示、交互、无障碍、堆叠布局与前后台行为 |
| **发生时间** | 2026-05-08 01:41 ~ 2026-05-08 02:41 |
| **持续时间** | 约 60 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故源于 macOS 通知系统从 Electron `BrowserWindow` 回退实现，逐步切换到原生 `NSWindow/NSPanel + WKWebView` 路径的过程中，**默认策略切换早于能力完全对齐**。在第一个修复提交中，开发环境已默认启用原生通知路径，以规避 `BrowserWindow` 路径下 `app.dock.show()` 带来的 Dock 图标闪烁问题；但此时原生实现尚未完全达到生产路径长期积累的功能与交互一致性要求，仍存在多项“能力缺口”和实现细节缺陷，包括：

1. **默认启用策略不一致**：开发环境默认走原生路径、生产环境默认走回退路径，行为差异导致问题不易在与生产一致的场景下提前暴露。
2. **原生构建依赖不完整**：动画相关类型 `CAMediaTimingFunction` 需要 `QuartzCore`，但原生 addon 初始未完整链接，可能导致原生通知路径在构建或运行时失败。
3. **通知堆叠步进错误**：面板堆叠步长小于真实卡片高度，造成多条通知上下重叠 10px，影响可读性和点击区域判断。
4. **原生路径能力不完整**：与既有 BrowserWindow 版本相比，缺少动作按钮、悬停关闭、Clear All、滑动关闭、进度条、可访问性语义、hover 状态可靠性、点击不抢前台等关键能力。
5. **系统行为不一致**：原生通知点击时可能拉起主应用至前台，违背通知应“非激活展示”的目标，也与原有路径用户预期不一致。

虽然从提交历史看，这些问题在较短时间内被连续修复，但从事故视角看，这是一次典型的**架构切换阶段默认值变更与功能对齐节奏失配**问题：新路径在“默认启用”之前尚未完成生产级 parity 验证，导致开发、测试和最终生产切换之间存在行为鸿沟与风险窗口。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-08 01:41 | 开发环境默认启用原生 NSWindow 通知路径，同时补充 QuartzCore 链接并修正通知堆叠步长 | `7ee656d9` |
| 2026-05-08 02:41 | 完成原生通知与 BrowserWindow 路径的能力对齐，并将 macOS 生产默认切换为原生实现 | `ee564118` |

## 根因分析

### 核心问题：默认切换发生在能力完全对齐之前

本次事故的根因并非单点 bug，而是一次**通知实现路径迁移中的阶段性架构问题**：

- 系统同时维护两套通知实现：  
  1. `BrowserWindow` 面板实现（历史生产默认）  
  2. `NSWindow/NSPanel + WKWebView` 原生实现（新路径）
- 第一个提交先将开发环境默认值切到原生路径，以解决本地开发过程中的 Dock 图标闪烁问题；
- 但原生路径仍未完全复刻 BrowserWindow 路径已经稳定具备的交互能力和系统行为；
- 结果是：**默认路由已经变化，但用户体验、无障碍能力、交互行为和视觉细节尚未完成 parity**。

这类问题本质上属于“**切流策略先于能力闭环**”——默认值切换不只是配置项变化，而是行为承诺的变化。

---

### 问题 1: 通知路径默认策略在开发与生产之间不一致

**文件**: `electron/notifications-manager.ts`

**问题**：  
原有实现通过常量 `NATIVE_NOTIFICATIONS_FLAG` 读取环境变量 `ALMA_NATIVE_NOTIFICATIONS === '1'` 决定是否启用原生路径。这带来两个问题：

1. **默认行为过于依赖进程环境变量**，在 Vite 重启、开发进程重建等场景下容易丢失，导致同一开发流程中通知实现来回切换。
2. **默认策略不明确**，开发与生产都需要手动依赖环境变量切换，使测试覆盖和行为认知不稳定。

问题代码中，启用原生路径仅由一个静态布尔值控制：

```typescript
// 问题代码
const NATIVE_NOTIFICATIONS_FLAG = process.env.ALMA_NATIVE_NOTIFICATIONS === '1';
```

以及：

```typescript
// 问题代码
if (NATIVE_NOTIFICATIONS_FLAG && isNativeNotificationsAvailable()) {
    try {
        this.nativeImpl = new NativeNotificationsMac();
        console.log('[notifications] using native NSWindow path (ALMA_NATIVE_NOTIFICATIONS=1)');
    } catch (err) {
        console.warn('[notifications] native init failed, falling back to BrowserWindow', err);
        this.nativeImpl = null;
    }
}
```

**修复**：  
引入 `shouldUseNativePath()`，将“显式开关优先、否则按环境决定默认值”的逻辑集中封装。第一阶段修复中，默认策略改为：

- `ALMA_NATIVE_NOTIFICATIONS=1` → 强制启用
- `ALMA_NATIVE_NOTIFICATIONS=0` → 强制关闭
- 未显式配置 → 开发环境默认启用，生产默认关闭

```typescript
// 修复代码
function shouldUseNativePath(): boolean {
    const explicit = process.env.ALMA_NATIVE_NOTIFICATIONS;
    if (explicit === '1') return true;
    if (explicit === '0') return false;
    return !app.isPackaged;
}
```

以及：

```typescript
// 修复代码
if (shouldUseNativePath() && isNativeNotificationsAvailable()) {
    try {
        this.nativeImpl = new NativeNotificationsMac();
        console.log(`[notifications] using native NSWindow path (dev default = on; explicit=${process.env.ALMA_NATIVE_NOTIFICATIONS ?? 'unset'})`);
    } catch (err) {
        console.warn('[notifications] native init failed, falling back to BrowserWindow', err);
        this.nativeImpl = null;
    }
}
```

在第二个提交中，随着原生能力达到 parity，默认策略进一步升级为“除非显式设为 0，否则默认启用原生路径”，从而完成生产切流。这说明此前默认策略切换必须建立在能力对齐之上。

---

### 问题 2: 原生通知动画依赖未完整声明，导致构建/运行风险

**文件**: `electron/native/alma-notifications/src/addon.mm`  
**文件**: `electron/native/alma-notifications/binding.gyp`

**问题**：  
原生通知实现使用了基于 Core Animation 的动画能力，尤其是 `CAMediaTimingFunction`。虽然 AppKit 中存在部分前向声明，但在真实编译和链接阶段，**仅靠 AppKit 的前向声明不足以保证符号可解析**。缺少 `QuartzCore` framework 的导入和链接时，会出现原生通知路径构建失败或运行期异常的风险。

问题代码：

```objectivec
// 问题代码
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
```

```python
// 问题代码
"OTHER_LDFLAGS": ["-framework", "Cocoa", "-framework", "WebKit"]
```

**修复**：  
显式引入 `QuartzCore`，并在 `binding.gyp` 中链接该 framework，确保动画相关类型和实现符号可正确解析。

```objectivec
// 修复代码
#import <Cocoa/Cocoa.h>
#import <QuartzCore/QuartzCore.h>
#import <WebKit/WebKit.h>
```

```python
// 修复代码
"OTHER_LDFLAGS": ["-framework", "Cocoa", "-framework", "WebKit", "-framework", "QuartzCore"]
```

在第二个提交中，原生通知正式成为生产默认路径，同时也补充了 ARC 启用配置（提交说明中明确提及），说明原生 addon 已从“实验性可用”进入“生产级构建约束明确”的阶段。

---

### 问题 3: 通知面板堆叠步长小于卡片实际高度，导致视觉重叠

**文件**: `electron/notifications-native-mac.ts`

**问题**：  
通知堆叠逻辑使用 `PANEL_STACK_STEP` 作为纵向偏移步长，但实现中该值设为 `100`，而原生卡片真实高度 `kCardHeight` 在 `addon.mm` 中为 `110`。这意味着连续通知在垂直方向上会发生至少 10px 的可见重叠，带来如下影响：

- 多条通知的视觉层级混乱；
- 点击或 hover 热区判断与用户预期不一致；
- 关闭按钮、动作区和底部进度条可能被相邻通知覆盖；
- 在快速连续通知场景下，问题会被明显放大。

问题代码：

```typescript
// 问题代码
const PANEL_STACK_STEP = 100;
```

**修复**：  
将堆叠步长提高到 `122`，确保其大于等于卡片高度并保留适当间距。

```typescript
// 修复代码
const PANEL_STACK_STEP = 122;
```

修复后的注释也明确写出设计约束：

```typescript
// 修复代码
/**
 * Visual stride between consecutive toasts in screen-Y (top-down). Must be
 * `>= kCardHeight (110 in addon.mm) + visual_gap` so cards don't visibly
 * overlap. 122 = 110 card + 12 gap, mirroring macOS Notification Center
 * spacing (close but cleanly separated).
 */
const PANEL_STACK_STEP = 122;
```

该问题反映出一个典型的跨语言实现一致性问题：**TypeScript 侧布局常量与 Objective-C++ 侧真实视图尺寸没有建立单一事实来源**。

---

### 问题 4: 原生通知路径未达到 BrowserWindow 路径的交互能力对齐

**文件**: `electron/native/alma-notifications/assets/toast.html`

**问题**：  
在第一个提交将开发环境默认切到原生路径时，原生通知的前端视图仍缺少多个 BrowserWindow 路径已经提供的成熟功能，包括：

- 自动消失进度条
- 悬停显示关闭按钮
- “Clear all” 清空入口
- 多动作按钮（含 destructive 样式）
- 进入动画微交互
- 可访问性属性（ARIA）
- hover 状态的可靠展示机制

从 HTML 结构可以看出，原始卡片仅包含主体内容与单一 CTA 区域，能力明显不完整：

```html
<!-- 问题代码 -->
<div class="card" id="card">
    <div class="content">
        <div class="body" id="body">
            <div class="icon" id="icon">
```

以及底部只有 CTA：

```html
<!-- 问题代码 -->
        <div class="cta" id="cta" hidden></div>
    </div>
</div>
```

脚本逻辑也仅处理简单 CTA：

```javascript
// 问题代码
if (data.cta) {
```

**修复**：  
第二个提交对原生通知模板进行了完整能力补齐，新增：

1. **ARIA 语义与状态播报**
2. **Dismiss 按钮**
3. **Clear All 按钮**
4. **Actions 多按钮区域**
5. **自动消失进度条**
6. **内容进入动画**
7. **通过 JS 驱动的 hover/hot/pressed 状态机制**

修复后的结构如下：

```html
<!-- 修复代码 -->
<div class="card" id="card" role="status" aria-live="polite" aria-atomic="true">
    <button type="button" class="dismiss-btn" id="dismiss-btn" aria-label="Dismiss notification">×</button>
    <button type="button" class="clear-all-btn" id="clear-all-btn" aria-label="Clear all notifications">Clear all</button>
    <div class="content">
        <div class="body" id="body">
```

```html
<!-- 修复代码 -->
        <div class="cta" id="cta" hidden></div>
        <div class="actions" id="actions" hidden></div>
    </div>
    <div class="progress" id="progress"></div>
</div>
```

新增的关键样式能力包括：

```css
/* 修复代码 */
.progress {
    position: absolute;
    left: 0;
    bottom: 0;
    height: 2px;
    width: 100%;
    background: var(--foreground, var(--alma-fallback-text));
    opacity: 0.18;
    transform-origin: 0 50%;
    will-change: transform;
    animation-name: alma-progress;
    animation-duration: var(--dismiss-ms, 5000ms);
    animation-timing-function: linear;
    animation-fill-mode: forwards;
    animation-play-state: running;
    pointer-events: none;
}
```

```css
/* 修复代码 */
.card[data-hover="1"] .dismiss-btn {
    opacity: 1;
    transform: scale(1);
}
```

```css
/* 修复代码 */
.card[data-hover="1"][data-queue-count]:not([data-queue-count="0"]) .clear-all-btn {
    opacity: 1;
    transform: scale(1) translateX(0);
    pointer-events: auto;
}
```

```css
/* 修复代码 */
.action-btn[data-variant="destructive"] {
    color: var(--destructive, #d4423a);
    background: rgba(212, 66, 58, 0.10);
}
```

```css
/* 修复代码 */
.card[data-entered="1"] .body,
.card[data-entered="1"] .cta,
.card[data-entered="1"] .actions {
    animation: alma-content-entrance 500ms cubic-bezier(0.22, 1, 0.36, 1) both;
    will-change: transform, filter;
}
```

这部分修复的本质，是将原生通知从“可以显示”的实验路径，提升为“可替代生产实现”的完整通知系统。

---

### 问题 5: 原生路径的窗口行为与系统集成未正确模拟“非激活通知”

**文件**: `electron/notifications-manager.ts`  
**文件**: `electron/notifications-native-mac.ts`  
**文件**: `electron/native/alma-notifications/src/addon.mm`

**问题**：  
根据提交说明，原生通知在能力对齐前，点击通知可能会将 Alma 拉到前台。这与通知组件的核心设计目标冲突：**通知应在后台轻量浮现，而不改变当前应用焦点**。此前 BrowserWindow 路径甚至需要通过 `app.dock.show()` 的 workaround 去修复激活策略副作用，说明这个问题本身就属于系统级行为敏感区。

根本原因包括：

- 原生窗口类型与 style mask 选择不当；
- 对 hover、点击、穿透、焦点关系的控制不完整；
- 非 key window 中 WKWebView 的 hover 状态不可靠，导致交互状态与真实鼠标位置不同步；
- 未能精确模拟系统通知的“可交互但不激活应用”行为。

**修复**：  
第二个提交通过以下方式完成系统级对齐：

1. 改用 **NSPanel + `NSWindowStyleMaskNonactivatingPanel`**
2. 默认开启 **`ignoresMouseEvents=YES`**
3. 通过 **30Hz 光标轮询** 在指针进入卡片可见区域时才关闭 click-through
4. 同步向文档派发 `__almaHover` enter/leave，修复跨应用窗口边界时 `mouseleave` 丢失问题
5. 使 `presented` 事件从原生 reveal 动画完成回调中派发，保证展示时序一致

虽然完整 Objective-C++ diff 未全部展开，但提交说明已经明确指出修复方向和机制，这一层的本质问题是：**原生窗口语义不同于 Electron BrowserWindow，不能仅靠“显示出来”就认为已具备相同行为**。需要针对激活策略、事件路由、hover 合成、窗口层级、可访问性进行系统级设计。

---

### 问题 6: 生产切换缺少“能力验收门槛”，导致默认值变更与风险管理耦合不足

**文件**: `electron/notifications-manager.ts`

**问题**：  
第一个提交已经在文档与逻辑中将原生路径表述为“开发默认”，但生产仍使用 BrowserWindow fallback。第二个提交则在完成能力补齐后直接将原生路径设为 macOS 生产默认。这表明在事故发生前，系统缺少一个显式的“切换准入标准”，例如：

- 必需功能清单是否全部满足；
- 与旧路径的行为差异是否经过矩阵测试；
- 无障碍与系统前台行为是否已验收；
- 构建依赖与 fallback 是否已验证；
- 是否存在明确的回滚和逃生开关。

第一阶段修复中的逻辑：

```typescript
// 修复代码
function shouldUseNativePath(): boolean {
    const explicit = process.env.ALMA_NATIVE_NOTIFICATIONS;
    if (explicit === '1') return true;
    if (explicit === '0') return false;
    return !app.isPackaged;
}
```

第二阶段则根据提交说明变为：

- 除非 `ALMA_NATIVE_NOTIFICATIONS=0`，否则默认启用原生路径；
- BrowserWindow 仅保留为非 darwin 与 addon 加载失败时的安全回退。

这说明真正的问题不是“默认值该设为 true 还是 false”，而是**缺少可执行的切换门槛定义**。默认值切换本应是验收结果，而不是开发便利性的延伸。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `7ee656d9` | feat(notifications): default to native NSWindow path in dev |
| `ee564118` | feat(notifications): complete native parity, make it the default |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **通知交互不一致** | 高 | 原生通知在能力补齐前缺少关闭、清空、动作按钮、滑动关闭等交互，用户体验与既有版本不一致 |
| **视觉布局问题** | 中 | 多条通知堆叠时发生约 10px 重叠，影响阅读与操作区域识别 |
| **前后台行为异常** | 高 | 点击通知可能错误拉起应用前台，打断用户当前工作流 |
| **构建/运行稳定性风险** | 高 | 原生 addon 未完整链接 QuartzCore，动画能力可能在构建或运行期失败 |
| **无障碍能力缺失** | 中 | 缺少 `role="status"`、`aria-live` 等语义，VoiceOver 无法按预期朗读通知 |
| **开发/生产行为漂移** | 中 | 开发默认路径与生产默认路径不同，导致问题难以通过常规开发验证及时发现 |

## 经验教训

### 1. 默认值切换必须以“能力对齐完成”为前提

将新实现设为默认，不是一个简单的 feature flag 调整，而是对外部行为契约的变更。只要新路径仍缺少旧路径已经稳定提供的能力，就不应成为默认。

**行动项**: 建立“默认切换 checklist”，明确功能、交互、无障碍、系统行为、构建稳定性全部达标后才能切流。

### 2. 跨语言实现必须共享尺寸与行为约束

`notifications-native-mac.ts` 与 `addon.mm` 分别维护堆叠步长和卡片高度，导致 100 vs 110 的不一致。这类常量分散定义极易在迭代中失配。

**行动项**: 将卡片尺寸、间距、动画时长等关键常量抽取为单一事实来源，或在启动时进行断言校验。

### 3. 原生窗口语义不能按 Electron 心智模型直接套用

`NSWindow/NSPanel` 在激活策略、hover、鼠标穿透、焦点管理上的行为与 `BrowserWindow` 不同。迁移到原生实现时，必须针对平台语义重新设计，而不是仅仅复刻外观。

**行动项**: 为原生窗口类特性建立专门的测试矩阵，覆盖非激活、点击穿透、hover enter/leave、前后台切换和多屏场景。

### 4. 开发便利性修复不应绕过生产一致性原则

本次切换的直接动机之一，是避免开发环境下 `app.dock.show()` 带来的图标闪烁。但“开发体验优化”不能代替“生产能力验收”。否则开发与生产路径分叉越久，验证盲区越大。

**行动项**: 对所有“仅开发默认”的路径变更设置有效期和强制复盘节点，避免长期漂移。

## 预防措施

### 短期
- [ ] 为 macOS 通知新增回归测试清单，覆盖堆叠、hover、dismiss、clear-all、actions、swipe-dismiss、auto-dismiss progress
- [ ] 为原生 addon 构建增加 CI 校验，确保 `QuartzCore`、ARC、WebKit 等依赖完整且可在打包环境通过
- [ ] 增加通知路径启用日志与遥测，记录当前走的是 native 还是 BrowserWindow fallback，以及 fallback 原因
- [ ] 补充开发/生产一致性检查，防止 `app.isPackaged` 分支长期形成未验证行为差异

### 长期
- [ ] 建立通知系统 capability matrix，以功能项而非实现路径为维度管理 parity 状态
- [ ] 将卡片高度、堆叠间距、动画时长等关键参数统一配置化，避免 TS 与 Objective-C++ 双端漂移
- [ ] 为 macOS 原生通知建立端到端自动化测试，包括非激活窗口、辅助功能、跨应用 hover 边界和多通知堆叠
- [ ] 制定“新实现默认切换”的发布流程，包含灰度、回滚开关、验收门槛和生产观测指标

## 相关文档

- `electron/notifications-manager.ts` - 通知路径选择与 native/fallback 编排入口
- `electron/notifications-native-mac.ts` - macOS 原生通知实现的 TS 层控制逻辑与堆叠参数
- `electron/native/alma-notifications/src/addon.mm` - 原生 macOS 通知窗口与动画的 Objective-C++ addon 实现
- `electron/native/alma-notifications/binding.gyp` - 原生 addon 构建配置与系统 framework 链接定义
- `electron/native/alma-notifications/assets/toast.html` - WKWebView 内部通知卡片 UI、交互、ARIA 与动画实现
- `electron/native/alma-notifications/.gitignore` - 原生通知 addon 构建产物忽略配置