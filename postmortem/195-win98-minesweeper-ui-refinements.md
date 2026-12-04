# Postmortem: Windows 98 扫雷器 UI 改进

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-195 |
| **严重级别** | P2 - 一般 (UI 一致性问题) |
| **影响范围** | 所有使用 Windows 98 风格扫雷器的用户 |
| **发生时间** | 扫雷器功能首次上线 ~ 2026-08-12 |
| **持续时间** | 约 3 天 (自功能引入起至完全修复) |
| **修复 Commits** | 5 个 |

## 事故描述

Windows 98 风格扫雷器的初始实现与真实的 Windows 98 扫雷器在外观和交互上存在多处重大偏差，导致复古体验失真，部分功能无法正常使用。主要表现包括：

1. **计数器样式错误**：剩余雷数和计时器使用等宽字体显示，而非原版的七段数码管。
2. **窗口控件缺失/错误**：标题栏只有关闭按钮，缺少最小化和最大化（应显示为禁用状态）。
3. **菜单栏不完整**：只有 Game 菜单，缺少 Help 菜单和对应的程序图标。
4. **方格边框异常**：未翻开方格之间出现白色缝隙，形成疏松的网格感，与原版连续、暗色的分隔完全不同。
5. **面板结构松散**：计数器和雷区独立布局，未放入同一个凸起面板。
6. **失败状态缺失**：游戏结束时未在有误的旗帜上打叉。
7. **帮助系统简陋**：帮助内容仅为一个简单提示框，原版具有完整的帮助文件（包括左侧目录和右侧主题）。
8. **最佳成绩缺失**：无成绩记录和对话框，无法在破纪录时弹出祝贺提示。
9. **辅助窗口裁剪**：帮助和最佳成绩窗口作为游戏内嵌对话框打开，窗口尺寸固定且小于内容，导致内容被裁剪。
10. **按钮无按压反馈**：所有按钮（方格、笑脸、标题按钮、对话框按钮）在点击时无视觉响应。
11. **辅助窗口交互失效**：在将帮助和成绩窗口改为独立窗口后，因 `-webkit-app-region` 设置错误导致所有按钮点击均失效。

这是一个涉及 UI 一致性和功能完整性的问题，直接影响了扫雷器的怀旧体验和可用性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-12 01:58 | 首次全面对比原版：计数器改用七段显示，标题栏控件补齐，方格 bevel 调整，间距收紧 | `1d514516` |
| 2026-08-12 02:06 | 添加最佳成绩功能和完整帮助文件，修正方格间分隔颜色 | `afd5a274` |
| 2026-08-12 02:16 | 帮助/成绩窗口改为独立 BrowserWindow；方格边框重新测量后恢复 window bevel；修复点击失效 | `538862ec` |
| 2026-08-12 02:22 | 帮助/成绩窗口改为内容自适应尺寸，修正 `height: 100vh` 导致的白边问题 | `1496aca9` |
| 2026-08-12 02:28 | 所有按钮增加按压态，引入 CSS 类实现凸起反转，修复棋盘方格丢失边框的回归 | `cf86e677` |

## 根因分析

### 问题 1：计数器未还原七段数码管

**文件**: `src/components/win98/Minesweeper.tsx`

**问题**：计数器使用普通 CSS 模拟的红色等宽字体，而原版使用七段数码管，未点亮的段呈暗红色，轮廓始终可见。

```typescript
// 问题代码
<div style={{
    background: '#000',
    color: '#f00',
    fontFamily: '"DSEG7 Classic", "Courier New", monospace',
    fontSize: 19,
    lineHeight: '23px',
    letterSpacing: 1,
    padding: '1px 2px',
    boxShadow: W98.field,
    minWidth: 39,
    textAlign: 'center',
    fontWeight: 700,
}}>
    {text}
</div>
```

**修复**：引入 `<SevenSegment>` 组件，如实绘制七段数码管，仅用 `boxShadow` 与 `padding` 保留面板结构。

```typescript
// 修复代码
<div style={{ boxShadow: W98.field, padding: 1 }}>
    <SevenSegment text={text} />
</div>
```

### 问题 2：方格间出现白色缝隙

**文件**: `src/components/win98/Minesweeper.tsx`

**问题**：初始实现为每个未翻开方格使用了 4 层窗口凸起 (`W98.raised`)，导致相邻方格亮暗边相接，形成约 4px 的灰色沟槽。后续试图手工用两层 bevel（`inset 1px 1px 0 #fff, inset -1px -1px 0 #808080`）替代，但梯度宽度与颜色均不匹配，在方格间引入了最亮的一层白色，使网格看起来“疏松”。经过对 1:1 原始截图的逐像素扫描，发现原版每格边缘构成为：白 1px → 颜色面 13px → 灰 1px → 黑 1px，其中黑色像素是网格显暗的关键。最终回归了 `W98.raised`，该预置值恰好已包含这四层，还原了原版的紧密暗色网格。

```typescript
// 问题代码（多次尝试中的一次）
boxShadow: shown ? 'inset 1px 1px 0 #808080' : 'inset 1px 1px 0 #fff, inset -2px -2px 0 #808080'

// 修复代码
boxShadow: shown ? 'inset 1px 1px 0 #808080' : W98.raised
```

### 问题 3：帮助与最佳成绩窗口裁剪内容

**文件**: `src/components/win98/minesweeperDialogs.tsx`, `electron/main.ts`

**问题**：帮助文件和最佳成绩最初作为游戏窗口内的模态对话框实现，游戏窗口的固定宽度（166px）无法容纳帮助内容的双栏布局，导致右侧主题内容被窗口边缘裁剪。随后改为独立 `BrowserWindow`，但窗口尺寸通过目测设定为 420×320（帮助）和 260×150（成绩），而实际内容不需要这么大的高度，底部出现大片空白。另外，为使独立窗口可拖拽，将整个外壳设为 `-webkit-app-region: drag`，导致内部所有按钮点击事件被拦截。

**修复**：
1. 将帮助和成绩页面改为独立路由（`/minesweeper-help`, `/minesweeper-scores`），分别创建无边框 `BrowserWindow`。
2. 移除固定尺寸，使用 `ResizeObserver` 观测页面渲染后的实际宽高，通过 IPC 动态调整窗口大小。
3. 仅将标题栏设为 `WebkitAppRegion: 'drag'`，并为关闭按钮显式排除该区域，恢复按钮点击。

```typescript
// 问题代码（独立窗口初始样式）
style={{ height: '100vh', boxSizing: 'border-box' }}

// 修复代码（页面组件中测量并缩放）
useEffect(() => {
    const fit = () => window.minesweeperWindow?.resizeHelp(el.scrollWidth, el.scrollHeight);
    const observer = new ResizeObserver(fit);
    observer.observe(el);
    return () => observer.disconnect();
}, []);
```
并结合主进程的 `fitWindow` 函数动态设置窗口尺寸。

### 问题 4：按钮缺少按下状态的视觉反转

**文件**: `src/components/win98/Minesweeper.tsx`, `src/components/win98/minesweeperDialogs.tsx`, `src/pages/MinesweeperWindow.tsx`, `src/index.css`

**问题**：所有按钮（标题栏按钮、游戏内按钮、对话框按钮）的凸起样式均通过内联 `boxShadow: W98.raised` 设定。CSS 的 `:active` 伪类无法覆盖内联样式，导致按钮点击时视觉无任何变化，使交互“不像真的”。

**修复**：将凸起效果从内联样式迁移至全局 CSS 类 `.mine-raised`，并添加 `:active` 下的阴影反转，实现按压下陷效果。同时刷新了被遗漏的棋盘方格类名，弥补了一次因正则替换未生效导致的方格边框丢失回归。

```css
/* 修复代码（src/index.css） */
.mine-raised {
    box-shadow: inset -1px -1px #0a0a0a, inset 1px 1px #ffffff, 
                inset -2px -2px #808080, inset 2px 2px #dfdfdf;
}
.mine-raised:active:not(:disabled) {
    box-shadow: inset -1px -1px #ffffff, inset 1px 1px #0a0a0a,
                inset -2px -2px #dfdfdf, inset 2px 2px #808080;
}
```

同时为棋盘方格和对话框按钮添加 `className="mine-raised"`，并移除内联 `boxShadow`。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `1d514516` | 初次对齐原版：七段显示，标题栏控件，菜单补齐，间距收紧，方格初步调整 |
| `afd5a274` | 最佳成绩与完整帮助文件，方格分隔色调修复 |
| `538862ec` | 帮助与成绩窗口独立化，方格边框回归正宗 bevel，修复点击失效 |
| `1496aca9` | 窗口大小改为内容自适应，消除空白和裁剪 |
| `cf86e677` | 按压态 CSS 类重构，修复方格边框丢失的回归 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉一致性** | 中 | 计数器、方格网格、面板结构与原版明显不同，复古沉浸感打折扣 |
| **功能缺失** | 高 | 缺少帮助文件和最佳成绩记录，影响新玩家上手和成就激励 |
| **交互可用性** | 高 | 辅助窗口按钮无法点击，所有按钮无按压反馈，操作确认感缺失 |
| **显示裁剪** | 中 | 帮助窗口和成绩窗口内容越界不可见，无法正常阅读 |

## 经验教训

### 1. 视觉还原必须以真实素材为基准进行像素级测量
仅凭记忆或大致想象实现 UI 会导致偏差。本次问题中，方格边框、间距、七段显示等均经过了多次试错才正确，最终通过扫描原始截图像素数据才获得准确值。

**行动项**: 为任意经典风格 UI 建立参考截图库，UI 开发过程中必须执行并排对比或自动化视觉回归测试。

### 2. 动态交互样式应避免使用内联 `style`
内联样式拥有最高优先级，会屏蔽 CSS 伪类（如 `:active`、`:hover`），使按钮等交互元素失去应有的状态反馈。应将静态与动态样式分层管理，可变状态通过类切换实现。

**行动项**: 建立前端样式规范，禁止在需要交互态的组件中使用内联 `boxShadow` 或 `background`，优先使用 CSS 类。

### 3. 容器窗口尺寸不应硬编码猜测，而应测量实际内容
帮助和成绩窗口的两次调整（内容裁剪 → 空白底部 → 自适应）说明任何 UI 容器的尺寸必须由内容驱动。特别是跨进程的 BrowserWindow，需要铺设测量与同步机制，而非依赖一次性的肉眼估计。

**行动项**: 提取一个通用的“内容自适应窗口”工具函数，供所有辅助窗口使用，并覆盖尺寸变化的场景。

### 4. 批量编辑代码后务必验证目标元素是否真实受影响
在提交 `cf86e677` 中，删除内联 `boxShadow` 并为方格添加类名的编辑由于 prettier 格式化的差异导致匹配失败，但 TypeScript 和 Lint 未报错，直到视觉检查才暴露棋盘无边框的回归。此类静默失败的危险性极高。

**行动项**: 对大规模 JSX/样式替换类操作，增加‘受影响节点计数’或视觉快照对比作为检查点，不能仅依赖类型检查。

## 预防措施

### 短期
- [ ] 引入 Playwright 或类似工具，对扫雷器窗口进行屏幕截图并与参考图做像素对比。
- [ ] 审查所有遗留的 `boxShadow` 内联使用，迁移到 CSS 类并添加 `:active` 状态。
- [ ] 为辅助窗口（帮助、成绩）编写集成测试，验证内容完全可见且按钮可点击。

### 长期
- [ ] 建立“经典风格”组件库，抽象七段显示、窗口凸起、按压态等通用样式，确保所有复古界面统一且正确。
- [ ] 实现通用的 `AutoSizingBrowserWindow` 服务，任何页面向主进程上报尺寸需求，窗口自动适配，杜绝固定大小。
- [ ] 在 CI 中增加基于 AST 的代码修改验证器，当正则替换可能因格式不同而未命中时给出告警。

## 相关文档

- `electron/main.ts` — 扫雷器主窗口、帮助窗口、成绩窗口的生命周期管理与尺寸同步
- `electron/preload.ts` — 暴露给渲染进程的窗口控制 API（打开、关闭、缩放）
- `src/components/win98/Minesweeper.tsx` — 扫雷器主棋盘组件，包含计数器、菜单、方格渲染
- `src/components/win98/minesweeperDialogs.tsx` — 帮助窗口、成绩对话框、新记录提示等 UI
- `src/components/win98/minesweeperSprites.tsx` — 七段显示、笑脸、地雷、错误旗帜等图形组件
- `src/components/win98/minesweeperScores.ts` — 最佳成绩的本地存储与判断逻辑
- `src/pages/MinesweeperWindow.tsx` — 扫雷器独立窗口页面，标题栏定制化
- `src/pages/MinesweeperHelpWindow.tsx` — 帮助窗口页面，负责测量内容并同步尺寸
- `src/pages/MinesweeperScoresWindow.tsx` — 成绩窗口页面，同理
- `src/index.css` — 全局样式，包含 `.mine-raised` 类和菜单高亮
- `src/vite-env.d.ts` — 窗口 API 类型声明