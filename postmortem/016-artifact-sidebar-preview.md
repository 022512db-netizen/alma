# Artifact Sidebar 与 Preview 功能问题事故报告

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故ID** | 016-artifact-sidebar-preview |
| **严重程度** | P2 (中等) - 影响用户体验但不影响核心功能 |
| **影响范围** | Artifact Sidebar UI、代码预览、Preview Server、线程切换状态管理 |
| **时间范围** | 2025-12-15 ~ 2025-12-25 |
| **修复提交数** | 20 |
| **影响组件** | ArtifactSidebar, FilePreview, CodeRenderer, PreviewServerManager, ChatLayout, ArtifactWorkspaceContext |

## 事故描述

Artifact Sidebar 和 Preview 功能在发布后暴露了一系列 UI 体验和稳定性问题。这些问题涵盖了四个主要方面:

1. **Sidebar 布局与交互问题**: 包括与 macOS traffic lights 的重叠、工具栏按钮的遮挡、resize 拖拽卡顿、自动展开行为干扰用户、宽度限制不合理等
2. **代码预览渲染问题**: 流式输出时的闪烁、代码自动换行而非水平滚动、缺少行号显示等
3. **Preview Server 稳定性问题**: 端口检测不全面导致 ERR_EMPTY_RESPONSE 错误、服务器启动后立即停止、进程清理不完整
4. **线程切换状态问题**: 切换线程时显示错误线程的 artifact、workspace 初始化竞态条件、文件监听器不可靠

## 时间线

| 时间 | 事件 | 提交 |
|------|------|------|
| 2025-12-15 21:30 | 发现切换线程时 artifact panel 未正确清理 | `b781323` |
| 2025-12-16 23:23 | 发现 Preview Server 启动后立即停止 | `9600dc7` |
| 2025-12-16 23:31 | 发现 sidebar resize 拖拽时性能卡顿 | `b0efc79` |
| 2025-12-16 23:35 | 修复图标与 auto-select tool 冲突 | `c465379` |
| 2025-12-17 01:18 | 发现端口检测遗漏 IPv6 导致 ERR_EMPTY_RESPONSE | `c963da8` |
| 2025-12-17 01:22 | 发现线程切换时 workspace 未正确重新初始化 | `cc480e4` |
| 2025-12-17 01:26 | 发现文件监听器更新不可靠 | `29c84cc` |
| 2025-12-17 01:30 | 发现线程过渡动画期间显示错误线程的 artifact | `23d9849` |
| 2025-12-17 12:52 | 添加代码预览行号支持 | `808b61f` |
| 2025-12-17 12:57 | 修复代码预览自动换行问题 | `bf87aca`, `059dcc8` |
| 2025-12-17 13:04 | 修复行号区域换行问题 | `8310122` |
| 2025-12-18 23:40 | 发现流式输出时代码预览闪烁 | `61979d8` |
| 2025-12-25 18:13 | 修复 sidebar 自动展开干扰用户 | `bb6bd69` |
| 2025-12-25 19:56 | 修复浮动图标与用户消息重叠 | `db64264` |
| 2025-12-25 20:06 | 修复从最大宽度拖拽缩小时的 snap 问题 | `7eb003d` |
| 2025-12-25 20:12 | 移除硬性最大宽度限制 | `aa1ac5c` |
| 2025-12-25 20:22 | 修复与 macOS traffic lights 重叠 | `382c0b3` |
| 2025-12-25 20:24 | 增加左侧 padding 避开工具栏按钮 | `738f020` |
| 2025-12-25 20:26 | 优化仅在左侧 sidebar 折叠时避开工具栏 | `3c79e75` |

## 根因分析

### 1. Sidebar 布局与 macOS Traffic Lights 重叠

**问题**: 当 Artifact Sidebar 扩展到接近全屏宽度时，header 内容会被 macOS 的红绿灯按钮遮挡。

**根因**: 初始设计未考虑 sidebar 可能扩展到窗口左侧区域与系统 UI 重叠的场景。

**修复代码** (`382c0b3`, `738f020`, `3c79e75`):

```tsx
// ArtifactSidebar.tsx - 动态计算左侧 padding
<div
    className="flex items-center justify-between border-b border-border px-3 h-10 flex-shrink-0"
    style={{
        // Add left padding when sidebar extends into toolbar area (only when left sidebar is collapsed)
        // When left sidebar is expanded, toolbar buttons move right with it
        paddingLeft: sidebarCollapsed ? Math.max(12, 170 - (window.innerWidth - width)) : 12,
    }}
>
```

### 2. Sidebar Resize 性能卡顿

**问题**: 拖拽调整 sidebar 宽度时出现明显卡顿和延迟。

**根因**: 每次 mousemove 事件都触发 React state 更新，导致组件频繁重渲染。同时 CSS transition 在拖拽期间仍然生效，加剧了卡顿。

**修复代码** (`b0efc79`):

```tsx
// 使用 requestAnimationFrame 和直接 DOM 操作
const handleMouseMove = (e: MouseEvent) => {
    const newWidth = Math.max(ARTIFACT_PANEL_DEFAULTS.minWidth,
        Math.min(ARTIFACT_PANEL_DEFAULTS.maxWidth, window.innerWidth - e.clientX));
    pendingWidthRef.current = newWidth;

    // Update DOM directly for smooth dragging, skip React state
    if (containerRef.current) {
        containerRef.current.style.width = `${newWidth}px`;
    }
};

const handleMouseUp = () => {
    // Sync final width to React state
    if (pendingWidthRef.current !== null) {
        setWidth(pendingWidthRef.current);
        pendingWidthRef.current = null;
    }
    setIsResizing(false);
};

// 禁用拖拽期间的 CSS transition
<div
    className={cn(
        'flex-shrink-0 border-l border-border bg-background relative',
        !isResizing && 'transition-[width] duration-200',
        isResizing && 'select-none'
    )}
>
```

### 3. 流式输出时代码预览闪烁

**问题**: AI 流式输出文件内容时，代码预览区域出现明显闪烁。

**根因**: SyntaxHighlighter 在每次内容更新时都会重新解析整个代码内容。同时使用 `useDeferredValue` 导致 `isStreaming` 标志与实际内容不同步。

**修复代码** (`61979d8`):

```tsx
// CodeRenderer.tsx - 流式输出时使用纯文本渲染
if (artifact.isStreaming) {
    return (
        <ScrollArea className="h-full" ref={scrollRef}>
            <pre
                className="font-mono text-sm overflow-hidden"
                style={{
                    margin: 0,
                    padding: '1rem',
                    fontSize: '0.8125rem',
                    background: 'transparent',
                    whiteSpace: 'pre-wrap',
                    color: isDark ? '#abb2bf' : '#383a42',
                }}
            >
                {artifact.content}
            </pre>
        </ScrollArea>
    );
}

// FilePreview.tsx - 流式输出时使用原始内容而非 deferred value
const deferredContent = useDeferredValue(rawContent);
const displayContent = isStreaming ? rawContent : deferredContent;
```

### 4. Preview Server 端口冲突导致 ERR_EMPTY_RESPONSE

**问题**: Preview Server 偶尔无法正常启动，浏览器显示 ERR_EMPTY_RESPONSE 错误。

**根因**: 端口可用性检测仅检查 IPv4 loopback (127.0.0.1)，未检查 IPv6 loopback (::1) 和所有 IPv4 接口 (0.0.0.0)。当其他进程在不同接口上占用同一端口时，会导致冲突。

**修复代码** (`c963da8`):

```typescript
// previewServerManager.ts - 全面检查端口可用性
const isPortAvailable = async (port: number): Promise<boolean> => {
    // Check IPv4 loopback
    const ipv4Available = await isPortAvailableOnHost(port, '127.0.0.1');
    if (!ipv4Available) return false;

    // Check IPv6 loopback (if supported)
    try {
        const ipv6Available = await isPortAvailableOnHost(port, '::1');
        if (!ipv6Available) return false;
    } catch {
        // IPv6 might not be supported, that's OK
    }

    // Also check 0.0.0.0 (all IPv4 interfaces)
    const allInterfacesAvailable = await isPortAvailableOnHost(port, '0.0.0.0');
    if (!allInterfacesAvailable) return false;

    return true;
};
```

### 5. 线程切换时显示错误线程的 Artifact

**问题**: 在带有动画的线程切换过程中，新线程可能显示旧线程的 artifact 内容。

**根因**: Effect 使用 `currentThread` 初始化 workspace，但在动画过渡期间 `currentThread` 可能仍指向旧数据，而 URL 已经变更。

**修复代码** (`23d9849`):

```tsx
// ChatLayout.tsx - 添加 thread ID 验证
useEffect(() => {
    const initArtifactWorkspace = async () => {
        // Ensure currentThread matches the URL threadId to avoid race conditions
        // during thread transitions with animation delays
        if (currentThread?.id !== threadId) {
            console.log('[ChatLayout] Skipping artifact init - thread ID mismatch:', {
                currentThreadId: currentThread?.id,
                urlThreadId: threadId,
            });
            return;
        }
        // ... rest of initialization
    };
    initArtifactWorkspace();
}, [threadId, currentThread?.id, currentThread?.enableArtifacts, currentThread?.artifactWorkspaceId, initWorkspace]);
```

### 6. Workspace 切换时未正确重新初始化

**问题**: 切换到不同线程后，artifact sidebar 显示的文件树仍是前一个线程的内容。

**根因**: 使用模块级变量 `globalInitializedWorkspaceId` 防止重复初始化，但该逻辑未考虑 React state 可能与 global state 不同步的情况。

**修复代码** (`cc480e4`):

```tsx
// ArtifactWorkspaceContext.tsx
const initWorkspace = useCallback(
    async (newWorkspaceId: string, newWorkspacePath: string, enableArtifacts: boolean) => {
        if (globalInitializing) {
            console.log('[ArtifactWorkspace] Skipping - initialization in progress');
            return;
        }

        // If already initialized with the same workspace AND React state matches, just refresh
        if (globalInitializedWorkspaceId === newWorkspaceId && workspaceId === newWorkspaceId) {
            console.log('[ArtifactWorkspace] Same workspace, refreshing file tree:', newWorkspaceId);
            refreshFileTree();
            return;
        }
        // ... proceed with full initialization
    },
    [refreshFileTree, workspaceId]  // 添加 workspaceId 依赖
);
```

## 用户影响

1. **macOS 用户**: Sidebar 扩展时内容被系统 UI 遮挡，无法正常操作 tabs
2. **所有用户**: Resize 拖拽体验差，卡顿明显
3. **所有用户**: 流式输出时代码闪烁影响阅读
4. **所有用户**: Preview 功能偶发不可用，需要手动重试
5. **频繁切换线程的用户**: 可能看到错误线程的文件内容，造成困惑
6. **所有用户**: Sidebar 自动展开干扰正常对话流程
7. **所有用户**: 代码预览缺少行号，不便于讨论具体代码行

## 经验教训

### 做得好的方面

1. **快速响应**: 问题发现后能够快速定位并修复
2. **渐进式修复**: 采用小步提交，每个 commit 专注解决一个具体问题
3. **添加调试日志**: 在关键路径添加日志便于问题追踪
4. **性能优化意识**: 使用 requestAnimationFrame 和直接 DOM 操作优化交互体验

### 需要改进的方面

1. **跨平台测试不足**: macOS 特有的 traffic lights 问题在开发时未被发现
2. **状态同步复杂性**: 多个 context 和 global state 的同步逻辑容易出现竞态
3. **网络环境考虑不周**: 端口检测未考虑 IPv4/IPv6 双栈环境
4. **流式渲染优化**: 未充分考虑频繁更新对复杂组件 (如 SyntaxHighlighter) 的性能影响
5. **用户体验设计**: 自动展开 sidebar 的设计决策未充分考虑用户习惯

## 预防措施

### 短期措施

1. [ ] 添加 macOS 特定 UI 元素的视觉回归测试
2. [ ] 建立 Preview Server 的健康检查机制
3. [ ] 为状态同步逻辑添加单元测试
4. [ ] 在 CI 中添加 IPv6 环境的测试

### 长期措施

1. [ ] 重构状态管理，减少 global state 与 React state 的混用
2. [ ] 建立 sidebar 组件的性能基准测试
3. [ ] 引入 E2E 测试覆盖线程切换场景
4. [ ] 制定跨平台 UI 测试规范，确保 macOS/Windows/Linux 一致性
5. [ ] 对于频繁更新的场景，建立流式渲染的最佳实践指南

---

*报告生成时间: 2025-12-25*
*报告作者: 自动生成*
