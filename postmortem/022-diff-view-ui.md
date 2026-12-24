# Postmortem: Diff View UI 和语法高亮问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-022 |
| **严重级别** | P2 - 中 (视觉问题，功能可用) |
| **影响范围** | 使用 Edit/Write 工具查看代码差异的用户 |
| **发生时间** | 2025-12-21 01:41 ~ 2025-12-21 02:59 |
| **持续时间** | 约 1.5 小时（密集迭代修复） |
| **修复 Commits** | 13 个 |

## 事故描述

在为 Edit 工具添加 Git Diff 视图功能后，出现了一系列 UI 和功能问题：

1. **暗色模式语法高亮失效**：始终使用浅色主题的高亮样式
2. **流式输出时不自动滚动**：用户无法实时看到新增内容
3. **行号水平滚动时不固定**：长代码行滚动时行号会消失
4. **背景色未填满内容区域**：水平滚动时背景色中断
5. **主题切换时高亮不更新**：切换明暗主题后代码颜色不变
6. **无限循环渲染**：使用 state 存储高亮行导致 React 无限重渲染

## 时间线

| 时间 | Commit | 问题类型 |
|------|--------|---------|
| 01:41 | `39d34a7` | 初始功能实现 - 添加 Diff 视图 |
| 02:06 | `fac1709` | 暗色模式语法高亮修复 |
| 02:19 | `af6c94c` | 流式输出自动滚动 |
| 02:28 | `37dec83` | 行号水平滚动固定 |
| 02:36 | `f813855` | 背景色和固定行号修复 |
| 02:38 | `7d57083` | 背景色填满内容宽度 |
| 02:40 | `a39229f` | 行背景扩展到可滚动宽度 |
| 02:41 | `252f1b4` | 计算最大行宽度 |
| 02:42 | `3133ab2` | 添加宽度缓冲 |
| 02:44 | `4380c15` | 使用柔和实色背景 |
| 02:45 | `bb94c13` | 行号背景色匹配内容区域 |
| 02:52 | `33d6d30` | 使用 state 替代 ref 触发重渲染 |
| 02:59 | `6c0abea` | 主题切换时更新语法高亮 |

## 根因分析

### 核心问题 1: 暗色模式语法高亮失效 (`fac1709`)

**文件**: `src/components/ai-elements/edit-tool-diff.tsx`

**问题**：初始实现使用 CSS 类切换（`dark:hidden` / `hidden dark:block`）来显示不同主题的 SyntaxHighlighter，但这种方式不够可靠。

```typescript
// 问题代码 - 始终使用 oneLight
import { oneLight } from 'react-syntax-highlighter/dist/esm/styles/prism';

<SyntaxHighlighter language={language} style={oneLight}>

// 修复代码 - 使用 useTheme hook 检测主题
import { useTheme } from '@/hooks/useTheme';
import { oneDark, oneLight } from 'react-syntax-highlighter/dist/esm/styles/prism';

const { effectiveTheme } = useTheme();
const isDark = effectiveTheme === 'dark';

<SyntaxHighlighter language={language} style={isDark ? oneDark : oneLight}>
```

### 核心问题 2: 流式输出不自动滚动 (`af6c94c`)

**问题**：初始实现只在首次渲染时滚动到底部，不支持流式内容持续更新。

```typescript
// 问题代码 - 只滚动一次
const hasScrolledRef = useRef(false);

useEffect(() => {
    if (!hasScrolledRef.current && scrollContainerRef.current) {
        scrollContainer.scrollTop = scrollContainer.scrollHeight;
        hasScrolledRef.current = true;
    }
}, []);

// 修复代码 - 监听内容变化，支持用户滚动覆盖
const userHasScrolledRef = useRef(false);

// 检测用户是否手动滚动离开底部
useEffect(() => {
    const handleScroll = () => {
        const { scrollTop, scrollHeight, clientHeight } = scrollContainer;
        const isAtBottom = scrollHeight - scrollTop - clientHeight < 20;
        userHasScrolledRef.current = !isAtBottom;
    };
    scrollContainer.addEventListener('scroll', handleScroll);
    return () => scrollContainer.removeEventListener('scroll', handleScroll);
}, []);

// 内容变化时自动滚动（除非用户手动滚动）
useEffect(() => {
    if (userHasScrolledRef.current) return;
    scrollContainer.scrollTop = scrollContainer.scrollHeight;
}, [lines.length]);
```

### 核心问题 3: 行号水平滚动时不固定 (`37dec83`)

**问题**：虚拟化列表中的行号没有使用 `sticky` 定位，导致水平滚动时随内容移动。

```typescript
// 问题代码
<span className="select-none min-w-[3.5rem] text-right pr-2">
    {diffLine.lineNumber}
</span>

// 修复代码
<span className="select-none min-w-[3.5rem] text-right pr-2 sticky left-0 z-10">
    {diffLine.lineNumber}
</span>
```

### 核心问题 4: 背景色未填满内容区域 (`f813855` ~ `252f1b4`)

**问题**：虚拟化行的背景色使用 `width: 100%`，但容器宽度受限，导致水平滚动时背景色中断。

**修复演进**：
1. **首次尝试** (`37dec83`): 行号添加背景色 - 部分解决
2. **第二次** (`f813855`): 行元素添加 `w-max min-w-full` - 仍有问题
3. **第三次** (`7d57083`): 嵌套 div 分离背景和内容 - 复杂化
4. **第四次** (`a39229f`): 容器使用 `min-w-full w-max` - 接近解决
5. **最终方案** (`252f1b4`): 预计算最大行宽度，设置容器 `minWidth`

```typescript
// 最终修复 - 预计算内容宽度
const { lines, code, maxLineLength } = useMemo(() => {
    // ... 计算 diff 行
    const maxLineLength = Math.max(...resultLines.map(l => l.content.length), 0);
    return { lines: resultLines, code: codeStr, maxLineLength };
}, [oldString, newString, startLine]);

// 估算内容宽度：行号(56px) + 内容(每字符~7.2px) + 缓冲(10px)
const estimatedContentWidth = 56 + maxLineLength * 7.2 + 10;

<div style={{
    height: `${rowVirtualizer.getTotalSize()}px`,
    minWidth: `max(100%, ${estimatedContentWidth}px)`,
    position: 'relative',
}}>
```

### 核心问题 5: 行号背景色问题 (`4380c15`, `bb94c13`)

**问题**：`sticky` 定位的行号需要背景色才能覆盖下层内容，但透明度背景在重叠时颜色叠加。

```typescript
// 问题代码 - 透明度背景叠加
diffLine.type === 'added' && 'bg-green-500/15'

// 修复代码 - 使用实色 + 不透明基底
<span className="sticky left-0 z-10 flex-shrink-0 bg-muted">
    <span
        style={{ backgroundColor: getLineBackground(diffLine.type) }}
        className="select-none min-w-[3.5rem] block text-right pr-2"
    >
        {diffLine.lineNumber}
    </span>
</span>
```

### 核心问题 6: 无限循环和重渲染 (`33d6d30`, `6c0abea`)

**问题**：使用 `useState` 存储高亮行会在每次 captureTokens 执行时触发重渲染，导致无限循环。

```typescript
// 问题代码 - 导致无限循环
const [highlightedLines, setHighlightedLines] = useState<HighlightedLine[]>([]);

const captureTokens = () => {
    return ({ rows }) => {
        const newHighlightedLines = rows.map(...);
        setHighlightedLines(newHighlightedLines); // 每次都触发重渲染
        return null;
    };
};

// 修复代码 - 使用 ref + 条件强制更新
const highlightedLinesRef = useRef<HighlightedLine[]>([]);
const lastThemeRef = useRef<string>(effectiveTheme);
const [, forceUpdate] = useState(0);

const captureTokens = () => {
    return ({ rows }) => {
        const newHighlightedLines = rows.map(...);
        // 只在长度或主题变化时更新，避免无限循环
        const themeChanged = lastThemeRef.current !== effectiveTheme;
        if (highlightedLinesRef.current.length !== newHighlightedLines.length || themeChanged) {
            highlightedLinesRef.current = newHighlightedLines;
            lastThemeRef.current = effectiveTheme;
            forceUpdate(n => n + 1);
        }
        return null;
    };
};
```

## 引起事故的原因

| 问题 | 根因 |
|------|------|
| 暗色模式失效 | CSS 类切换不可靠，应使用 hook 检测 |
| 自动滚动 | 未考虑流式输出场景 |
| 行号不固定 | 虚拟化列表需要额外处理 sticky |
| 背景色中断 | 虚拟化容器宽度计算不正确 |
| 无限循环 | React 渲染周期与语法高亮器交互复杂 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `39d34a7` | 初始功能：添加 Git diff 视图和语法高亮 |
| `fac1709` | 修复暗色模式语法高亮 |
| `af6c94c` | 流式输出时自动滚动到底部 |
| `37dec83` | 行号水平滚动时保持固定 |
| `f813855` | 背景色和固定行号修复 |
| `7d57083` | 确保背景色填满内容宽度 |
| `a39229f` | 行背景扩展到完整可滚动宽度 |
| `252f1b4` | 计算最大行宽度设置容器宽度 |
| `3133ab2` | 添加 10px 宽度缓冲 |
| `4380c15` | 使用柔和实色背景替代透明度 |
| `bb94c13` | 行号背景色匹配内容区域 |
| `33d6d30` | 使用 ref + forceUpdate 避免无限循环 |
| `6c0abea` | 主题切换时更新语法高亮 |

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **视觉体验** | 暗色模式下代码高亮颜色刺眼 |
| **可读性** | 长代码行滚动时无法对应行号 |
| **流式体验** | 无法实时看到 AI 生成的代码变化 |
| **交互体验** | 背景色断裂影响 diff 可读性 |
| **性能** | 无限循环导致 CPU 飙升（临时存在） |

## 经验教训

### 1. 虚拟化列表与 CSS 定位的兼容性

虚拟化列表使用绝对定位渲染可见行，这与 `sticky` 定位的交互需要特别处理。容器宽度和行宽度需要手动计算以确保背景色正确填充。

**行动项**: 为虚拟化组件建立 CSS 布局最佳实践文档。

### 2. React 渲染周期与第三方库的交互

react-syntax-highlighter 的 custom renderer 在渲染周期内执行，直接 setState 会导致无限循环。需要使用 ref 存储数据并通过条件判断控制更新。

**行动项**: 使用第三方库时先理解其渲染时机。

### 3. 主题切换需要完整的响应链

主题变化不仅需要更新 CSS 变量，还需要触发依赖主题的组件重新计算（如语法高亮器重新应用样式）。

**行动项**: 建立主题响应的组件检查清单。

### 4. 流式输出的 UX 考量

AI 工具产生的内容通常是流式的，自动滚动功能需要平衡"跟随最新内容"和"允许用户查看历史"两个需求。

**行动项**: 流式输出组件默认包含智能滚动逻辑。

### 5. 快速迭代修复的风险

13 个 commits 在 1.5 小时内完成，反映了问题的复杂性和迭代调试的必要性。但也说明初始设计时对边界情况考虑不足。

**行动项**: 复杂 UI 功能需要更完整的设计评审。

## 预防措施

### 短期

- [ ] 添加 Diff 视图的视觉回归测试
- [ ] 测试不同长度代码的横向滚动行为
- [ ] 测试明暗主题切换时的高亮更新
- [ ] 测试流式内容的自动滚动

### 长期

- [ ] 建立虚拟化列表的 CSS 布局指南
- [ ] 封装流式输出的自动滚动 hook
- [ ] 为所有主题相关组件添加 effectiveTheme 检测
- [ ] 使用 E2E 测试覆盖 diff 视图的交互场景

## 技术细节

### 虚拟化列表宽度计算公式

```typescript
// 行号区域固定宽度
const lineNumberWidth = 56; // px (3.5rem)

// 代码内容宽度估算（等宽字体 text-xs）
const charWidth = 7.2; // px per character

// 安全缓冲
const buffer = 10; // px

// 最终容器最小宽度
const minWidth = lineNumberWidth + maxLineLength * charWidth + buffer;
```

### 自动滚动阈值

```typescript
// 距离底部 20px 以内视为"在底部"
const isAtBottom = scrollHeight - scrollTop - clientHeight < 20;
```

## 相关文档

- `src/components/ai-elements/edit-tool-diff.tsx` - Diff 视图组件
- `src/components/ai-elements/tool.tsx` - Tool 组件（集成 Diff 视图）
- `src/hooks/useTheme.ts` - 主题 hook
