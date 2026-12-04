# Postmortem: Infographic 渲染问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-009 |
| **严重级别** | P2 - 中 (功能可用但视觉效果差) |
| **影响范围** | 使用信息图可视化功能的用户 |
| **发生时间** | 2025-12-31 ~ 2026-01-01 |
| **持续时间** | 约 9 小时的密集开发 |
| **修复 Commits** | 25 个（含 3 次 revert） |

## 事故描述

Infographic（信息图）渲染组件存在多个问题：

1. **宽度/尺寸问题**：信息图显示过大、过小或被裁剪（12 个 commits，2 次 revert）
2. **PNG 复制功能损坏**：无法复制信息图到剪贴板（4 个 commits）
3. **主题/背景问题**：背景颜色与应用主题不匹配，主题重复注入（4 个 commits）
4. **全屏模式问题**：macOS 红绿灯重叠、工具栏干扰、无法拖拽（4 个 commits）
5. **LLM 模板名修复**：尝试自动修复但被回滚（1 个 commit + 1 次 revert）

## 时间线（宽度问题详细）

| 时间 | Commit | 变更 | 结果 |
|------|--------|------|------|
| 16:48 | 3b0a2e0 | 添加 `max-w-[500px]` | 初始修复 |
| 17:09 | a1cec30 | 移除 padding | 最大化内容区域 |
| 17:11 | f4bb83b | 使用 `width: 'auto'` | **回滚** - 尺寸异常 |
| 17:12 | e1b4953 | 回滚到 `width: '100%'` | 恢复基线 |
| 17:13 | e112445 | 固定 `width: 400` | 明确像素宽度 |
| 17:17 | 24306ae | 完全移除 width/height | **回滚** - 库处理不当 |
| 17:19 | d3d9ebe | 回滚 - 恢复 `width: 400` | 恢复固定宽度 |
| 17:21 | 59c52c8 | `width: '100%'` + `max-w-[320px]` | 过窄 |
| 17:22 | b0d91f2 | 增加到 `max-w-[400px]` | 仍受限 |
| 17:32 | f0a20cf | 移除所有宽度约束 | 让 SVG 决定 |
| 17:38 | d194614 | **最终**: `width: 500` | 正确渲染 |
| 17:43 | 8ab91fa | 添加 `py-4` 垂直内边距 | 最终润色 |

## 根因分析

### 问题 1: 宽度/尺寸混乱

**文件**: `src/components/ai-elements/infographic-block.tsx`

信息图组件使用第三方库 `Infographic`，该库接受 `width` 和 `height` 配置。核心挑战在于：

1. **库行为**：输出尺寸取决于传给构造函数的 `width/height` 参数和容器的 CSS 约束
2. **竞争需求**：
   - 不应在宽屏上显示过大（像素化/模糊）
   - 不应过小导致内容被裁剪
   - 不同模板有不同的最佳宽度

**最终解决方案**：

```typescript
infographicRef.current = new Infographic({
    container: containerRef.current,
    width: 500,  // 固定像素宽度
    padding: 0,
    editable: false,
});
```

配合容器的垂直内边距：
```tsx
className="py-4 [&_svg]:rounded-lg select-none"
```

### 问题 2: PNG 复制功能

**根因**：初始实现手动处理 SVG → Canvas 转换，复杂且容易出错。此外使用了浏览器 `navigator.clipboard` API，在 Electron 渲染进程中不可用。

**修复过程**：

1. `3635e4a`：使用库内置的 `toDataURL()` 方法替代 40+ 行手动转换
2. `42e2055`：从浏览器剪贴板 API 切换到 Electron 剪贴板 API
3. `68bdd06`：修正 API 名称从 `window.clipboard` 到 `window.electronClipboard`
4. `b615d61`：修复 TypeScript 错误 - `pixelRatio` 应为 `dpr`

```typescript
// 最终方案
const dataUrl = await infographicRef.current.toDataURL({ type: 'png', dpr: 2 });
await window.electronClipboard?.writeImage(dataUrl);
```

### 问题 3: 主题/背景问题

**根因**：
1. 主题检测逻辑只检查 `theme ` (带空格)，但主题块也可能是 `theme\n`
2. LLM 有时将 `theme` 块放在 `data` 块内部而非根级别
3. 硬编码的背景颜色与应用主题不匹配

**修复**：

```typescript
// 改进的主题检测
const hasTheme = finalCode.split('\n').some(line =>
    line.trim() === 'theme' || line.trim().startsWith('theme ')
);

// 透明背景
'  colorBg transparent',
```

### 问题 4: 全屏模式问题

1. **macOS 红绿灯重叠**：移除标题标签，从 `justify-between` 改为 `justify-end`
2. **工具栏干扰**：只提取 SVG 元素而非整个容器 innerHTML
3. **Electron 拖拽区域**：添加 `WebkitAppRegion: 'no-drag'`
4. **主题适配**：使用 `bg-background/95` 替代硬编码颜色

## 引起事故的原因

| 问题 | 根因 |
|------|------|
| 宽度迭代 | 库的 width 参数与 CSS 约束交互复杂 |
| PNG 复制 | 手动 SVG 转换 + 错误的剪贴板 API |
| 主题检测 | 正则匹配不全面 |
| 全屏模式 | Electron 特有行为未考虑 |

## 修复事故的 Commits（主要）

| Commit | 描述 |
|--------|------|
| `d194614` | 固定 500px 宽度 |
| `3635e4a` | 使用库的 toDataURL |
| `42e2055` | 使用 Electron 剪贴板 |
| `03b8403` | 改进主题检测 |
| `9c884e3` | 添加 no-drag 区域 |
| `f937e48` | 使用主题感知背景 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉问题** | 中 | 信息图尺寸不一致 |
| **功能损坏** | 中-高 | PNG 复制完全不工作 |
| **主题不匹配** | 低 | 背景与应用不协调 |
| **macOS 交互** | 低 | 红绿灯按钮被遮挡 |

## 经验教训

### 1. 第三方库集成需要深入理解

与 `Infographic` 库的集成经历了多次试错，因为开发者不完全理解其 width 参数与 CSS 的交互方式。

**行动项**: 在集成第三方库前，仔细阅读文档并创建最小化测试用例。

### 2. 避免手动实现库已提供的功能

PNG 复制最初使用复杂的手动 SVG → Canvas → Blob 转换，而库本身提供了 `toDataURL()` 方法。

**行动项**: 在实现复杂功能前，先检查依赖库是否已提供相应 API。

### 3. Electron 环境需要特殊处理

浏览器 API 在 Electron 渲染进程中可能不可用或行为不同。剪贴板、窗口拖拽等功能需要 Electron 特定的实现。

**行动项**: 建立 Electron vs 浏览器 API 差异文档。

### 4. 快速回滚是正确的策略

两次快速回滚（`e1b4953` 和 `d3d9ebe`）避免了问题进一步扩散。

**行动项**: 当变更引入新问题时，优先考虑回滚而非向前修复。

## 预防措施

### 短期

- [ ] 添加信息图渲染的视觉回归测试
- [ ] 记录 Infographic 库的配置最佳实践
- [ ] 添加 PNG 复制的集成测试

### 长期

- [ ] 建立组件视觉测试基础设施
- [ ] 创建第三方库集成检查清单
- [ ] 添加 Electron 特定 API 的封装层

## 相关文档

- `src/components/ai-elements/infographic-block.tsx` - 主要修改文件
- [Infographic 库文档](链接)
- [Electron 剪贴板 API](https://www.electronjs.org/docs/latest/api/clipboard)
