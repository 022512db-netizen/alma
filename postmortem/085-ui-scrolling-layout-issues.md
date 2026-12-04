# Postmortem: 界面滚动和布局问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-085 |
| **严重级别** | P2 - 中等 (界面体验问题) |
| **影响范围** | 所有使用项目侧边栏、模态对话框和滚动组件的用户 |
| **发生时间** | 2026-02-27 16:53:44 ~ 2026-02-27 17:19:20 |
| **持续时间** | 约 26 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

项目界面出现多个滚动和布局问题，主要表现在：

1. **项目侧边栏粘性标题异常**：在滚动项目列表时，分组标题的粘性行为不正确，导致标题重叠或显示错位
2. **模态对话框滚动失效**：多个模态窗口中的 ScrollArea 组件无法正确处理 flex 布局，导致内容无法滚动
3. **数字输入框滚动冲突**：数字类型输入框在容器内滚动时会意外触发数值变更
4. **ScrollArea 容器高度计算错误**：flex 布局中的滚动区域无法正确约束高度，导致布局溢出

这些问题严重影响了用户的操作体验，特别是在文件管理、Git 操作和设置配置等核心功能中。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-02-27 16:53:44 | 修复模态滚动和 scroll-area flex 使用问题 | `4c6017e0` |
| 2026-02-27 17:19:20 | 优化项目侧边栏粘性标题行为 | `aebd9330` |

## 根因分析

### 问题 1: ScrollArea 在 flex 容器中的高度约束失效

**文件**: 多个组件文件

**问题**：ScrollArea 组件在 flex 布局中缺少 `min-h-0` 类，导致无法正确计算可滚动高度

```typescript
// 问题代码
<ScrollArea className="flex-1">
    <div className="p-4">
        {/* 内容 */}
    </div>
</ScrollArea>
```

**修复**：添加 `min-h-0` 类强制 flex 子元素收缩

```typescript
// 修复代码
<ScrollArea className="flex-1 min-h-0">
    <div className="p-4">
        {/* 内容 */}
    </div>
</ScrollArea>
```

### 问题 2: 项目侧边栏粘性标题实现缺失

**文件**: `src/components/ProjectSidebar.tsx`

**问题**：项目分组标题没有实现粘性滚动效果，用户在浏览长列表时无法保持上下文

```typescript
// 问题代码 - 缺少粘性标题状态和逻辑
const [canScrollUp, setCanScrollUp] = useState(false);
const [canScrollDown, setCanScrollDown] = useState(false);
// 没有粘性标题相关状态
```

**修复**：实现完整的粘性标题机制

```typescript
// 修复代码
const [canScrollUp, setCanScrollUp] = useState(false);
const [canScrollDown, setCanScrollDown] = useState(false);
const [stickyHeader, setStickyHeader] = useState<{ workspaceId: string; workspace: Workspace | null } | null>(null);

// 添加粘性标题更新逻辑
useEffect(() => {
    const el = listParentRef.current;
    if (!el) return;

    const updateStickyHeader = () => {
        const scrollTop = el.scrollTop;
        // 计算应显示的粘性标题
        const measurements = rowVirtualizer.getMeasurements();
        // ... 完整的粘性逻辑
    };

    el.addEventListener('scroll', updateStickyHeader, { passive: true });
    return () => el.removeEventListener('scroll', updateStickyHeader);
}, [virtualItems, collapsedProjects, groupThreadCounts, rowVirtualizer]);
```

### 问题 3: 数字输入框滚动事件处理不当

**文件**: `src/components/ui/input.tsx`

**问题**：数字输入框在任何情况下都会阻止滚轮事件，导致页面滚动被阻断

```typescript
// 问题代码
const handleWheel = (e: WheelEvent) => {
    e.preventDefault();  // 总是阻止默认行为
    
    const input = e.currentTarget as HTMLInputElement;
    // 处理数值变更
};
```

**修复**：只在输入框获得焦点时才处理滚轮事件

```typescript
// 修复代码
const handleWheel = (e: WheelEvent) => {
    const input = e.currentTarget as HTMLInputElement;
    if (document.activeElement !== input) {
        // 允许父级滚动容器处理滚轮事件
        return;
    }

    e.preventDefault();  // 只在聚焦时阻止
    // 处理数值变更
};
```

### 问题 4: 虚拟列表高度估算不准确

**文件**: `src/components/ProjectSidebar.tsx`

**问题**：虚拟列表使用硬编码的高度估算值，导致滚动位置计算不准确

```typescript
// 问题代码
estimateSize: index => {
    const item = virtualItems[index];
    return item?.type === 'group-header' ? 34 : 40;  // 硬编码高度
}
```

**修复**：使用常量定义明确的高度值并改进测量

```typescript
// 修复代码
const PROJECT_GROUP_HEADER_HEIGHT = 34;
const PROJECT_THREAD_ROW_HEIGHT = 40;

estimateSize: index => {
    const item = virtualItems[index];
    return item?.type === 'group-header' ? PROJECT_GROUP_HEADER_HEIGHT : PROJECT_THREAD_ROW_HEIGHT;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `4c6017e0` | 修复模态滚动和 ScrollArea flex 使用问题 |
| `aebd9330` | 优化项目侧边栏粘性标题行为 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **滚动功能失效** | 高 | 多个模态对话框无法正常滚动查看内容 |
| **导航体验差** | 中 | 项目侧边栏缺少粘性标题，长列表导航困难 |
| **交互冲突** | 中 | 数字输入框阻止页面滚动，影响操作流畅性 |
| **布局溢出** | 低 | 部分容器高度计算不正确，内容显示不全 |

## 经验教训

### 1. Flex 布局中的滚动容器需要明确高度约束

在 flexbox 布局中，滚动容器必须有明确的高度限制才能正常工作。`min-h-0` 类是关键，它告诉 flex 子元素可以收缩到内容大小以下。

**行动项**: 建立 ScrollArea 组件使用规范，在 flex 容器中强制要求 `min-h-0`。

### 2. 虚拟列表的粘性效果需要精确的位置计算

实现粘性标题不能依赖 CSS sticky，需要基于虚拟化测量数据进行精确计算，避免估算高度带来的位置偏移。

**行动项**: 为虚拟列表组件添加内置粘性标题支持。

### 3. 事件处理需要考虑嵌套容器的交互

输入组件的事件处理不应影响父容器的正常交互，需要基于焦点状态有条件地处理事件。

**行动项**: 审查所有表单组件的事件处理逻辑，确保不干扰页面级交互。

## 预防措施

### 短期

- [ ] 为 ScrollArea 组件添加 TypeScript 类型检查，在 flex 容器中强制要求 min-h-0
- [ ] 添加虚拟列表粘性标题的自动化测试用例
- [ ] 创建输入组件事件处理的最佳实践文档

### 长期

- [ ] 重构 ScrollArea 组件，自动检测 flex 上下文并应用正确的样式类
- [ ] 开发通用的虚拟列表粘性标题 Hook，避免重复实现
- [ ] 建立组件交互冲突的静态检查工具

## 相关文档

- `src/components/ProjectSidebar.tsx` - 项目侧边栏粘性标题实现
- `src/components/artifacts/files/FileExplorer.tsx` - 文件管理器滚动修复
- `src/components/artifacts/files/previews/ExcelPreview.tsx` - Excel 预览滚动修复
- `src/components/artifacts/git/ConflictResolutionPanel.tsx` - Git 冲突解决面板滚动修复
- `src/components/artifacts/git/GitCommitDetail.tsx` - Git 提交详情滚动修复
- `src/components/artifacts/git/GitFileDiff.tsx` - Git 文件差异滚动修复
- `src/components/artifacts/git/GitPanel.tsx` - Git 面板滚动修复
- `src/components/artifacts/git/WorkspaceDiffViewer.tsx` - 工作区差异查看器滚动修复
- `src/components/artifacts/preview/PreviewContainer.tsx` - 预览容器滚动修复
- `src/components/artifacts/renderers/SvgRenderer.tsx` - SVG 渲染器滚动修复
- `src/components/mcp/MCPResourceViewer.tsx` - MCP 资源查看器滚动修复
- `src/components/prompt-apps/ExecutionHistory.tsx` - 执行历史滚动修复
- `src/components/settings/PluginsSettings.tsx` - 插件设置对话框布局修复
- `src/components/ui/input.tsx` - 输入组件滚轮事件处理修复