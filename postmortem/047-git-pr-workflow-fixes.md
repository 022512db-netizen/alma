# Postmortem: Git PR功能优化和修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-047 |
| **严重级别** | P2 - 中等 (功能性问题，影响用户体验) |
| **影响范围** | 所有使用 Git PR 功能的用户，特别是 worktree 工作区用户 |
| **发生时间** | 2026-02-05 |
| **持续时间** | 约 34 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

Git PR 工作流存在多个影响用户体验的问题：

1. **状态显示错误**：Git ahead/behind 计算不准确，推送完成后仍显示"Push"按钮而非"Merge"按钮
2. **数据统计错误**：Diff 统计不包含子代理消息，导致修改行数统计不完整
3. **资源清理问题**：删除或归档 worktree 后，相关线程未正确清理
4. **UI响应性差**：用户需要手动刷新才能看到 Git 状态更新
5. **消息流体验差**：流式消息生成时缺少自动滚动

这些问题主要影响开发者的 Git 工作流效率，特别是在使用 PR 功能时会造成混淆和额外的手动操作。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-02-05 18:08:42 | 修复 Git PR 工作流 UX 和线程清理 | `0f18992` |
| 2026-02-05 18:42:58 | 优化项目侧边栏 UI 和修复 diff 统计计算 | `f717446` |

## 根因分析

### 问题 1: Git ahead/behind 计算逻辑错误

**文件**: `electron/gitService.ts`

**问题**：Git 状态计算使用了错误的比较分支。对于 PR 工作流，系统比较的是本地分支与上游基础分支（如 origin/main）的差异，而不是与远程 PR 分支（origin/<branch>）的差异。这导致即使代码已推送到远程 PR 分支，ahead 计数仍然显示与主分支的距离。

```typescript
// 问题代码 - 直接使用 upstream 分支进行比较
// 缺少针对 PR 分支的特殊处理逻辑
```

**修复**：重新设计比较逻辑，优先使用 `origin/<branch>` 进行比较，只有当远程分支不存在时才回退到 upstream。

```typescript
// 修复代码
// 首先尝试使用 origin/<branch> - 这是推送状态的正确参考
if (branch && defaultRemote) {
    const branchRef = `${defaultRemote}/${branch}`;
    try {
        await runGit(workspacePath, ['rev-parse', '--verify', branchRef]);
        remoteRef = branchRef;
        console.log('[GitService] getStatus: using branch remote ref:', remoteRef);
    } catch {
        // 远程分支不存在，回退到 upstream
        remoteRef = upstream;
        console.log('[GitService] getStatus: branch remote ref not found, using upstream:', remoteRef);
    }
}

// 使用 rev-list 重新计算精确的 ahead/behind
const aheadOutput = await runGit(workspacePath, ['rev-list', '--count', `${remoteRef}..HEAD`]);
const behindOutput = await runGit(workspacePath, ['rev-list', '--count', `HEAD..${remoteRef}`]);
```

### 问题 2: Diff 统计数据不完整

**文件**: `electron/server.ts`

**问题**：diff 统计计算只考虑了直接消息（direct messages），忽略了子代理消息（subagent messages），导致通过工具执行的文件修改未被统计。

```typescript
// 问题代码
const messages = databaseService.getMessagesByThreadId(threadId);
// 只处理直接消息，忽略子代理消息
```

**修复**：同时获取直接消息和子代理消息进行统计。

```typescript
// 修复代码
// 包含直接消息和子代理消息
const directMessages = databaseService.getMessagesByThreadId(threadId);
const subagentMessages = databaseService.getSubagentMessagesByThreadId(threadId);
const allMessages = [...directMessages, ...subagentMessages];
```

### 问题 3: 资源清理时序错误

**文件**: `electron/server.ts`

**问题**：删除工作区时，由于外键约束，相关线程的 `workspaceId` 被自动设置为 null，导致后续无法正确查找和清理相关线程。

```typescript
// 问题代码 - 先删除工作区，再查找线程
databaseService.deleteWorkspace(id);

if (action === 'archive') {
    // 此时线程的 workspaceId 已经被设为 null，查找失败
    const threads = databaseService.getThreadsByWorkspaceId(id);
}
```

**修复**：在删除工作区之前先获取相关线程。

```typescript
// 修复代码
// 在删除工作区之前获取线程（外键设置 workspaceId 为 null）
const threads = action === 'archive' ? databaseService.getThreadsByWorkspaceId(id) : [];

// 删除 git worktree
databaseService.deleteWorkspace(id);

if (action === 'archive') {
    // 归档（删除）与此工作区相关的线程
    for (const thread of threads) {
        databaseService.deleteThread(thread.id);
    }
}
```

### 问题 4: 缺少状态更新机制

**文件**: `src/components/artifacts/git/GitPRSection.tsx`, `src/services/workspaceApiClient.ts`

**问题**：Git 状态更新依赖用户手动刷新，推送后用户无法及时看到状态变化。

**修复**：添加自动轮询机制和可选的远程获取功能。

```typescript
// 修复代码 - 自动轮询
useEffect(() => {
    if (!prInfo || prInfo.state !== 'OPEN' || ahead === 0 || hasChanges) {
        return;
    }

    let interval: ReturnType<typeof setInterval> | null = null;
    
    const startPolling = () => {
        if (interval) return;
        // 每 5 秒轮询检查 ahead 是否变为 0
        interval = setInterval(() => {
            if (document.visibilityState === 'visible') {
                onRefresh();
            }
        }, 5000);
    };
}, [prInfo?.state, ahead, hasChanges, onRefresh]);
```

### 问题 5: 流式消息缺少自动滚动

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：消息生成过程中内容高度变化时，用户需要手动滚动查看新内容。

**修复**：监控内容高度变化并自动滚动到底部。

```typescript
// 修复代码
useEffect(() => {
    if (!isLoading || !isAtBottomRef.current) return;

    let animationFrameId: number;
    let lastScrollSize = virtuaRef.current?.scrollSize ?? 0;

    const checkAndScroll = () => {
        const vlist = virtuaRef.current;
        if (!vlist) {
            animationFrameId = requestAnimationFrame(checkAndScroll);
            return;
        }

        const currentScrollSize = vlist.scrollSize;

        // 如果内容高度增加且应该在底部，滚动到底部
        if (currentScrollSize > lastScrollSize && isAtBottomRef.current) {
            vlist.scrollTo(currentScrollSize);
        }

        lastScrollSize = currentScrollSize;
        animationFrameId = requestAnimationFrame(checkAndScroll);
    };

    animationFrameId = requestAnimationFrame(checkAndScroll);

    return () => {
        cancelAnimationFrame(animationFrameId);
    };
}, [isLoading]);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `0f18992` | 修复 Git PR 工作流 UX 和线程清理：ahead/behind 计算逻辑、自动轮询、资源清理、自动滚动 |
| `f717446` | 优化项目侧边栏 UI 和修复 diff 统计：包含子代理消息、UI 布局优化 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **状态显示错误** | 中 | 推送完成后仍显示错误的按钮状态，需要手动刷新 |
| **统计数据不准确** | 中 | Diff 统计不包含工具执行的修改，影响代码审查 |
| **资源泄漏** | 中 | 删除工作区后相关线程未清理，占用存储空间 |
| **用户体验差** | 低 | 需要手动刷新和滚动，操作不够流畅 |

## 经验教训

### 1. Git 工作流的状态管理复杂性

Git 的分支比较逻辑在不同工作流中有不同的语义。对于 PR 工作流，用户关心的是本地与远程 PR 分支的同步状态，而不是与基础分支的差异。需要针对不同场景使用正确的比较基准。

**行动项**: 建立 Git 状态计算的测试用例，覆盖不同工作流场景。

### 2. 数据统计的完整性

统计功能必须考虑所有可能的数据源，包括通过不同路径生成的数据（如子代理消息）。不完整的统计会误导用户对工作量的判断。

**行动项**: 审查所有统计功能，确保数据源的完整性。

### 3. 资源清理的时序问题

数据库操作的外键约束会在删除时自动修改相关记录，必须在约束生效前获取需要的数据。删除操作应该考虑级联影响。

**行动项**: 制定数据删除操作的标准流程，明确时序要求。

### 4. 实时性与性能的平衡

自动更新提升用户体验，但需要考虑性能影响。应该基于窗口可见性和实际需求进行智能轮询。

**行动项**: 建立轮询机制的最佳实践指南。

## 预防措施

### 短期

- [ ] 添加 Git PR 工作流的端到端测试
- [ ] 审查所有数据统计功能的完整性
- [ ] 建立资源清理操作的检查清单
- [ ] 添加状态更新的性能监控

### 长期

- [ ] 设计统一的实时状态管理架构
- [ ] 实现基于 WebSocket 的实时 Git 状态推送
- [ ] 建立数据完整性验证的自动化测试框架
- [ ] 重构资源清理为事务性操作

## 相关文档

- `electron/gitService.ts` - Git 状态计算和分支比较逻辑
- `electron/server.ts` - API 端点和数据统计、资源清理逻辑  
- `src/components/VirtualizedMessageList.tsx` - 虚拟化消息列表和自动滚动
- `src/components/artifacts/git/GitPRSection.tsx` - PR 状态显示和自动轮询
- `src/components/artifacts/git/GitPanel.tsx` - Git 面板和状态刷新
- `src/components/ProjectSidebar.tsx` - 项目侧边栏 UI 和 diff 统计显示
- `src/services/workspaceApiClient.ts` - 工作区 API 客户端和 Git 状态获取