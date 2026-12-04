# Postmortem: UI界面显示问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-032 |
| **严重级别** | P3 - 中等 (用户体验问题) |
| **影响范围** | 所有使用工件工作区和聊天界面的用户 |
| **发生时间** | 2026-01-12 ~ 2026-01-13 |
| **持续时间** | 约 20 小时 |
| **修复 Commits** | 4 个 |

## 事故描述

本次事故涉及多个UI界面显示和交互问题，影响用户的正常操作体验：

1. **隐藏文件设置丢失**：文件树刷新时隐藏文件的显示设置被重置，用户需要重新切换设置
2. **图标状态错误**：隐藏文件切换按钮的图标显示与实际状态相反，造成用户困惑
3. **滚动按钮定位错误**：输入框高度变化时，滚动到底部按钮的位置没有正确更新
4. **权限请求残留**：删除消息后，相关的权限请求UI元素没有清理，导致工具状态指示器异常显示

这些问题虽然不影响核心功能，但显著降低了用户体验质量。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-12 15:56 | 修复消息删除时权限请求残留 | `522dff5` |
| 01-12 16:31 | 修复滚动按钮跟随输入框高度变化 | `e860680` |
| 01-12 18:41 | 修复隐藏文件切换图标状态显示 | `44936c2` |
| 01-13 11:40 | **主要修复**：文件树刷新时保持隐藏文件设置 | `7e28b9e` |

## 根因分析

### 问题 1: 文件树刷新时状态丢失

**文件**: `src/contexts/ArtifactWorkspaceContext.tsx`, `src/services/workspaceApiClient.ts`

**问题**：刷新文件树时没有传递当前的 `showHiddenFiles` 设置，导致API调用重置为默认值。同时存在闭包陷阱问题，回调函数中访问的状态值可能是过期的。

```typescript
// 问题代码 - 没有传递当前设置
async function refreshFileTree() {
    const data = await workspaceApiClient.getWorkspaceFiles(wsId);
    // showHiddenFiles 设置丢失
}

// API 客户端缺少参数支持
async getWorkspaceFiles(workspaceId: string): Promise<{ files: FileTreeNode[]; workspacePath: string }> {
    return this.request(`/api/workspaces/${workspaceId}/files`);
}
```

**修复**：使用 `useRef` 跟踪最新状态值，并在API调用时传递当前设置。

```typescript
// 修复代码 - 使用 ref 避免闭包陷阱
const showHiddenFilesRef = useRef(false);

const setShowHiddenFiles = useCallback((show: boolean) => {
    setShowHiddenFilesState(show);
    showHiddenFilesRef.current = show; // 同步更新 ref
}, []);

// 刷新时使用最新的设置
const data = await workspaceApiClient.getWorkspaceFiles(wsId, {
    showHiddenFiles: showHiddenFilesRef.current,
});

// API 支持可选参数
async getWorkspaceFiles(workspaceId: string, options?: { showHiddenFiles?: boolean }) {
    const params = new URLSearchParams();
    if (options?.showHiddenFiles) {
        params.set('showHiddenFiles', 'true');
    }
    const query = params.toString();
    return this.request(`/api/workspaces/${workspaceId}/files${query ? `?${query}` : ''}`);
}
```

### 问题 2: 图标状态逻辑错误

**文件**: `src/components/artifacts/files/FileExplorer.tsx`

**问题**：切换按钮的图标逻辑颠倒，当隐藏文件可见时显示 "眼睛关闭" 图标，当隐藏文件不可见时显示 "眼睛" 图标，与用户期望相反。

```typescript
// 问题代码 - 逻辑颠倒
{showHiddenFiles ? <EyeOff className="size-3" /> : <Eye className="size-3" />}
```

**修复**：修正图标显示逻辑，让图标表示当前状态而非操作结果。

```typescript
// 修复代码 - 图标表示当前状态
{showHiddenFiles ? <Eye className="size-3" /> : <EyeOff className="size-3" />}
```

### 问题 3: 滚动按钮定位不准确

**文件**: `src/pages/Chat.tsx`

**问题**：使用 `ResizeObserver` 的 `contentRect.height` 获取的是内容区域高度，不包括边框和内边距，导致滚动按钮定位不准确。同时缺少对用户手动拖拽调整文本框高度的响应。

```typescript
// 问题代码 - 使用 contentRect 高度不准确
const resizeObserver = new ResizeObserver(entries => {
    for (const entry of entries) {
        setInputHeight(entry.contentRect.height); // 不包括边框
    }
});
```

**修复**：使用 `getBoundingClientRect()` 获取完整的边框盒高度，并添加拖拽调整的回调处理。

```typescript
// 修复代码 - 使用 getBoundingClientRect 获取完整高度
const resizeObserver = new ResizeObserver(() => {
    const height = inputContainer.getBoundingClientRect().height;
    setInputHeight(height);
});

// 添加拖拽调整回调
const handleTextareaHeightChange = useCallback(() => {
    requestAnimationFrame(() => {
        const inputContainer = inputContainerRef.current;
        if (inputContainer) {
            setInputHeight(inputContainer.getBoundingClientRect().height);
        }
    });
}, []);

// 绑定到文本框组件
<AutoResizeTextarea
    onHeightChange={handleTextareaHeightChange}
/>
```

### 问题 4: 消息删除后状态清理不完整

**文件**: `src/pages/Chat.tsx`

**问题**：WebSocket 消息处理中缺少对 `message_deleted` 事件的处理，导致删除消息后其关联的权限请求状态没有被清理，UI中继续显示工具状态指示器。

```typescript
// 问题代码 - 缺少消息删除处理
// WebSocket 消息处理器中没有 message_deleted 分支
```

**修复**：添加 `message_deleted` 事件处理，清理关联的权限请求状态。

```typescript
// 修复代码 - 添加消息删除事件处理
else if (message.type === 'message_deleted') {
    const data = message.data as { id: string; threadId?: string };
    const deletedMessageId = data.id;
    setPendingPermissionRequests(prev => {
        const next = new Map(prev);
        let hasChanges = false;
        for (const [toolCallId, request] of prev) {
            if (request.messageId === deletedMessageId) {
                next.delete(toolCallId);
                hasChanges = true;
            }
        }
        return hasChanges ? next : prev;
    });
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `522dff5` | 修复消息删除时权限请求UI残留问题 |
| `e860680` | 修复滚动按钮无法跟随输入框高度变化 |
| `44936c2` | 修正隐藏文件切换按钮图标状态显示 |
| `7e28b9e` | **主要修复**：保持文件树刷新时的隐藏文件设置 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **设置重置** | 中 | 文件树刷新时隐藏文件设置丢失 |
| **视觉混淆** | 低 | 切换按钮图标与实际状态不符 |
| **定位错误** | 低 | 滚动按钮位置在输入框调整后不准确 |
| **状态残留** | 中 | 删除消息后工具状态指示器异常显示 |

## 经验教训

### 1. 状态传递的完整性

在异步操作和API调用中，必须确保所有相关状态都被正确传递。特别是在刷新操作中，应该保持用户的当前设置和偏好。

**行动项**: 审查所有刷新和重载操作，确保用户设置的持久性。

### 2. React闭包陷阱的防范

在异步回调和事件处理中，状态值可能因为闭包而过期。使用 `useRef` 可以确保访问到最新的状态值。

**行动项**: 建立使用 useRef 处理异步状态访问的开发规范。

### 3. UI图标的语义一致性

图标应该表示当前状态，而不是点击后的结果状态。保持图标语义的一致性对用户体验至关重要。

**行动项**: 制定UI图标使用规范，统一图标的语义表达方式。

### 4. 事件清理的完整性

在处理数据删除或状态变更时，必须清理所有相关的UI状态和副作用，避免出现悬空引用。

**行动项**: 为所有删除操作添加完整的状态清理检查清单。

## 预防措施

### 短期

- [ ] 添加文件树操作的状态持久性测试
- [ ] 审查所有切换按钮的图标语义一致性
- [ ] 验证所有ResizeObserver使用的准确性
- [ ] 检查WebSocket事件处理的完整性

### 长期

- [ ] 实现状态管理的最佳实践指南
- [ ] 建立UI组件的设计系统规范
- [ ] 添加UI回归测试覆盖关键交互场景
- [ ] 实现自动化的状态清理验证机制

## 相关文档

- `src/contexts/ArtifactWorkspaceContext.tsx` - 工件工作区上下文管理
- `src/services/workspaceApiClient.ts` - 工作区API客户端
- `src/components/artifacts/files/FileExplorer.tsx` - 文件浏览器组件
- `src/pages/Chat.tsx` - 聊天页面主组件