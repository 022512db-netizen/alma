# Postmortem: 导航栏历史按钮布局修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-256 |
| **严重级别** | P3 - 低（视觉布局问题） |
| **影响范围** | 所有使用非 iOS 桌面端界面且显示浏览器式前进/后退按钮的用户 |
| **发生时间** | 2026-09-18 20:27:47 ~ 2026-09-18 20:32:01 (+0800) |
| **持续时间** | 约 4 分 14 秒（修复迭代窗口） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故为导航栏历史前进/后退按钮与侧边栏卡片之间的水平间距问题。原始布局中，历史按钮容器使用 `ml-2` 左边距，返回按钮的起始位置位于侧边栏卡片右边缘之前 1px，导致按钮 hover 状态下的圆片背景跨越卡片角部，被用户感知为视觉重叠，影响界面精细度。

第一次修复将 `ml-2` 提升为 `ml-6`，虽然完全避免了 hover 圆片与卡片角的交叉，但引入了 12px 的过度间隙，使按钮组在视觉上像从侧边栏/内容区框架中脱离。最终在第二次修复中改为 `ml-4`，将 hover 圆片与卡片角的间隙控制在约 5px，兼顾避让与视觉协调。

此问题为 P3 级纯视觉布局缺陷，不涉及数据、安全、权限或后端逻辑。问题影响范围仅限 `Layout.tsx` 中 `!isIOS` 分支渲染的历史导航按钮。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-18 20:27:47 | 首次修复：将历史按钮容器左边距从 `ml-2` 提升至 `ml-6`，避免 hover 圆片与侧边栏卡片角重叠 | `78000958` |
| 2026-09-18 20:32:01 | 二次修复：将左边距从 `ml-6` 收紧至 `ml-4`，保留约 5px 安全间隙，恢复视觉协调 | `7f46becb` |

## 根因分析

### 核心问题：历史按钮容器与侧边栏卡片边缘缺乏基于 hover 状态的安全间距

`Layout.tsx` 中历史前进/后退按钮容器通过 Tailwind 的 `margin-left` 控制其与内容区左侧边缘的距离。原始 `ml-2` 间距只考虑了常规状态下的位置，没有纳入按钮 hover 时背景圆片的视觉半径，导致 hover 状态与侧边栏卡片角部发生重叠。

#### 问题 1: 原始 `ml-2` 间距不足导致 hover 背景与卡片角重叠

**文件**: `src/components/Layout.tsx`

**问题**：原始代码使用 `ml-2`，根据提交说明，返回按钮起始位置位于侧边栏卡片右边缘之前 1px。由于 `HistoryNavButtons` 在 hover 状态会显示一个圆形背景，这个背景跨越了卡片角部，产生视觉重叠。

```tsx
// 问题代码（修复前）
{/* Browser-style ← → over the content pane. Sits after a
    breath so it reads as the pane's own control, not a fourth
    sidebar action; the phone nav bar has its own back. */}
{!isIOS && (
    <div className="pointer-events-auto ml-2" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
        <HistoryNavButtons threads={threads} shortcuts={{ back: settings?.keybindings?.goBack, forward: settings?.keybindings?.goForward }} />
    </div>
)}
```

**修复**：第一次修复将 `ml-2` 改为 `ml-6`，使按钮向左移动，避开侧边栏卡片右边缘。根据提交说明，`ml-6` 将按钮置于卡片右边缘之后 12px 处，消除了 hover 圆片与卡片角的交叉。

```tsx
// 第一次修复代码
{/* Browser-style ← → over the content pane. ml-6 clears the
    sidebar card's right edge (card margin plus the inset the
    compose button keeps from that edge) so the back button's
    hover disc never straddles the card corner, and the pair
    reads as the pane's own control, not a fourth sidebar
    action; the phone nav bar has its own back. */}
{!isIOS && (
    <div className="pointer-events-auto ml-6" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
        <HistoryNavButtons threads={threads} shortcuts={{ back: settings?.keybindings?.goBack, forward: settings?.keybindings?.goForward }} />
    </div>
)}
```

#### 问题 2: 第一次修复 `ml-6` 过度留白导致按钮组脱离视觉框架

**文件**: `src/components/Layout.tsx`

**问题**：`ml-6` 虽然解决了 hover 圆片与卡片角的重叠问题，但 12px 的间隙过大，使返回按钮与前进按钮这一组控件看起来像浮在内容区框架之外，与整体布局不够协调。

```tsx
// 问题代码（第一次修复后）
<div className="pointer-events-auto ml-6" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
    <HistoryNavButtons threads={threads} shortcuts={{ back: settings?.keybindings?.goBack, forward: settings?.keybindings?.goForward }} />
</div>
```

**修复**：最终将 `ml-6` 收紧为 `ml-4`。根据提交说明，`ml-4` 使返回按钮的 hover 圆片与侧边栏卡片角保持约 5px 的间隙，这是避开重叠所需的最小安全距离，同时去除了多余空隙。

```tsx
// 最终修复代码
{/* Browser-style ← → over the content pane. ml-4 puts the
    back button a few px past the sidebar card's right edge
    so its hover disc never straddles the card corner, and
    the pair reads as the pane's own control, not a fourth
    sidebar action; the phone nav bar has its own back. */}
{!isIOS && (
    <div className="pointer-events-auto ml-4" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
        <HistoryNavButtons threads={threads} shortcuts={{ back: settings?.keybindings?.goBack, forward: settings?.keybindings?.goForward }} />
    </div>
)}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `78000958` | 将历史按钮容器左边距由 `ml-2` 改为 `ml-6`，清除侧边栏卡片右边缘前的间距，避免 hover 圆片跨越卡片角 |
| `7f46becb` | 将左边距由 `ml-6` 收紧至 `ml-4`，避免 12px 过大间隙，保持约 5px 的安全距离 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉重叠** | 低 | 返回按钮 hover 圆片与侧边栏卡片角部重叠，界面显得粗糙 |
| **布局失衡** | 低 | 第一次修复后 12px 的间隙过大，按钮组显得脱离侧边栏/内容区框架 |
| **用户困惑** | 极低 | 历史按钮位置在修复过程中出现视觉不稳定，可能让部分用户短暂困惑 |
| **数据/安全影响** | 无 | 不涉及数据、权限、线程或后端逻辑 |

## 经验教训

### 1. 视觉修复必须量化安全距离，而不是凭感觉设置边距

原始 `ml-2` 只考虑了常规布局观感，忽略了 hover 状态下背景圆片的占用空间。第一次修复又直接使用 `ml-6`，缺少精确计算。最终通过量化 hover 圆片需要约 5px 的避让距离，才得到协调的布局。

**行动项**: 为交互控件（按钮、图标等）的 hover/focus 状态建立最小安全间距规范，尤其在与卡片、面板边缘相邻时。

### 2. 每次 UI 改动都应通过视觉回归或截图确认，避免修复引入新体验问题

第一次修复后，虽然重叠问题已解决，但引入了新的布局失衡。仅凭代码审查可能无法发现这类视觉问题，需要辅以截图或视觉回归测试。

**行动项**: 在涉及 Tailwind 间距、组件布局的 PR 中增加截图或录屏要求，并逐步引入视觉回归测试覆盖关键 UI 区域。

### 3. 将布局意图写入代码注释或设计文档，便于后续维护

两次提交都同步更新了 `Layout.tsx` 中的注释，说明了 `ml-*` 值与侧边栏卡片右边缘、hover 圆片的几何关系。这有助于后续维护者理解为什么不能随意更改该间距。

**行动项**: 持续保持注释与布局意图同步，并在设计文档中记录关键组件的间距计算方式。

## 预防措施

### 短期

- [ ] 检查非 iOS 桌面端的侧边栏展开/收起以及历史按钮 hover 状态，确认间距符合设计预期
- [ ] 对 `Layout.tsx` 中所有相邻组件间的 `ml-*`、`gap-*` 间距进行一次走查
- [ ] 记录 `ml-4` 与 hover 圆片约 5px 安全距离的来源，避免后续误改

### 长期

- [ ] 将导航按钮与侧边栏卡片之间的间距纳入主题配置或设计 token，例如 `nav-history-offset`
- [ ] 引入组件级视觉回归测试（如 Playwright、Loki 等），覆盖 hover 状态下的关键布局
- [ ] 在 PR 模板中增加“UI 改动需附截图/录屏”检查项，降低视觉问题逃逸率

## 相关文档

- `src/components/Layout.tsx` - 布局组件，包含侧边栏卡片与历史前进/后退按钮容器；本次修复涉及第 477 行附近的 `ml-*` 间距与注释更新