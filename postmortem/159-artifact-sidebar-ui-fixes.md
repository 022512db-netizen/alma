# Postmortem: 工件侧边栏UI修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-159 |
| **严重级别** | P3 - 一般 (用户体验缺陷，无数据丢失或安全风险) |
| **影响范围** | 所有使用“工件”功能侧边栏的用户 |
| **发生时间** | 2026-07-17 前 ~ 2026-07-18 |
| **持续时间** | 约 24 小时 (从首次发现到全部修复) |
| **修复 Commits** | 2 个 |

## 事故描述

工件侧边栏存在两个独立的 UI 缺陷，严重影响用户的交互体验：

1. **浮动导轨点击失效 (Dead Click)**  
   当工作区绑定尚未完全就绪（例如线程切换后的短暂竞态期）时，点击侧边栏的浮动展开轨道没有任何响应。`effectiveIsOpen` 将用户打开意图与绑定健康状态（`isOpen && !isStale && !!workspaceId`）耦合在一起，导致任何绑定竞态都将点击事件静默吞没，直到用户手动刷新页面。该问题被称为“死点击楔形”，是用户反馈的高频问题。

2. **标签计数徽章撑高标签栏高度**  
   标签页头部的未提交变更与文件写入数量徽章使用了固定的 `min-w-[16px]` 与 `h-[16px]` 像素尺寸，与其内部文字大小不匹配，且未控制行高，导致徽章元素高度超出父容器预期，将整个标签栏高度撑大，造成视觉跳动与对齐异常。

两个问题均属于 UI 层缺陷，未造成数据泄漏或安全风险，但严重降低了工件的可用性与操作流畅度。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-17 10:37 | 修复标签计数徽章撑高标签高度的问题 | `9e016a6b` |
| 2026-07-18 15:24 | 修复浮动导轨因绑定竞态导致的死点击问题，并引入自我绑定恢复机制 | `c1379c28` |

## 根因分析

### 问题 1: 侧边栏打开条件误将异步绑定状态作为前置条件

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`

**问题**：  
`effectiveIsOpen` 被定义为 `isOpen && !isThreadStale && !!workspaceId`，错误地将侧边栏的可见性预置在了“工作区绑定完全就绪”之上。当线程切换、`workspaceId` 异步更新或 `threadId` 与 URL 参数短暂不一致时，`effectiveIsOpen` 变为 `false`，侧边栏虽然显示为关闭，但其内在的打开意图 `isOpen` 仍为 `true`。用户点击浮动导轨时，由于 `effectiveIsOpen` 从逻辑上切断了所有交互入口，点击被彻底忽略，产生“死点击”循环，直到页面完全重载才能恢复。

**根因代码**：

```typescript
// 问题代码 —— 将异步绑定状态强耦合入打开条件
const isThreadStale = !!urlThreadId && !!threadId && threadId !== urlThreadId;
const effectiveIsOpen = isOpen && !isThreadStale && !!workspaceId;
```

**修复**：  
将 `effectiveIsOpen` 直接等同于 `isOpen`，保证用户打开意图永远生效。当工作区绑定未就绪时，内容区显示加载占位符，并启动 **自我绑定恢复机制**：通过轮询线程工作区信息并调用 `initWorkspace`，每 1.5 秒重试直至绑定收敛。此外，`initWorkspace` 恢复保存状态时，仅允许打开侧边栏，不再能关闭一个用户明确打开的侧边栏，避免状态覆盖。

**修复代码**：

```typescript
// 修复代码 —— 打开意图无条件生效，缺失绑定以占位符替代
const workspaceReady = !!workspaceId && !isThreadStale;
const effectiveIsOpen = isOpen;

// 自我绑定恢复
const ensureWorkspaceBound = useCallback(async () => {
    // 解析线程所属工作区并调用 initWorkspace
    // ... 读取线程、workspace、初始化绑定 ...
}, [urlThreadId, workspaceId, threadId, initWorkspace]);

useEffect(() => {
    if (!isOpen || workspaceReady || !urlThreadId) return;
    void ensureWorkspaceBound();
    const interval = setInterval(() => void ensureWorkspaceBound(), 1500);
    return () => clearInterval(interval);
}, [isOpen, workspaceReady, urlThreadId, ensureWorkspaceBound]);
```

内容区渲染逻辑也随之调整：

```tsx
{!workspaceReady ? (
    <div className="flex-1 flex flex-col items-center justify-center gap-3 text-muted-foreground">
        <Loader2 className="size-5 animate-spin" />
        <div className="text-xs">Preparing workspace…</div>
    </div>
) : (
    // ... 原有标签页内容 ...
)}
```

### 问题 2: 徽章固定像素尺寸破坏父容器弹性布局

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`

**问题**：  
未提交变更与文件写入计数徽章使用了固定的 `min-w-[16px] h-[16px]`（值为 16px），但内部文字为 `text-[10px]`，行高继承自全局（通常 > 1.2），导致实际内容高度超过 16px。Flex 容器无法压缩该溢出，将整个标签栏高度撑大，形成布局抖动。同时硬编码像素尺寸破坏了 Tailwind 的响应式体系。

**根因代码**：

```tsx
// 问题代码 —— 固定像素高度与文字大小不匹配，缺行高控制
<span className="min-w-[16px] h-[16px] px-1 flex items-center justify-center rounded-full bg-primary text-primary-foreground text-[10px] font-medium">
    {uncommittedCount > 99 ? '99+' : uncommittedCount}
</span>
```

**修复**：  
使用 Tailwind 内置的 `min-w-4 h-4`（对应 1rem = 16px），并添加 `leading-none` 强制行高为 1，确保徽章高度完全由盒模型控制，不会因文字默认行高溢出。同时采用 `leading-none` 更清晰表达 UI 意图。

**修复代码**：

```tsx
// 修复代码 —— 使用相对单位并锁定行高
<span className="min-w-4 h-4 px-1 flex items-center justify-center rounded-full bg-primary text-primary-foreground text-[10px] leading-none font-medium">
    {uncommittedCount > 99 ? '99+' : uncommittedCount}
</span>
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `c1379c28` | 修复浮动导轨死点击：解耦打开条件，增加自我绑定恢复与加载占位符 |
| `9e016a6b` | 修复标签计数徽章撑高标签高度：调整尺寸单位并锁定行高 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能失效** | 高 | 用户在切换线程后点击工件侧边栏导轨无任何反应，必须刷新页面 |
| **视觉干扰** | 低 | 标签计数徽章导致标签栏高度异常，界面布局跳动 |
| **信任度下降** | 中 | “点击无效”让用户认为功能未完成或存在严重 Bug，降低对工件的使用意愿 |

## 经验教训

### 1. 避免将异步依赖直接作为 UI 可操作性的前置条件

UI 的显示/隐藏状态（`isOpen`）与业务数据的就绪状态（`workspaceId` 有效）是两个正交的维度。将其混合在同一表达式中会导致短暂的竞态而彻底切断用户交互路径，形成“静默失败”——用户感知为无响应，而非明确的加载反馈。

**行动项**: 对所有存在异步初始化的 UI 面板进行审查，将“打开条件”与“数据就绪”解耦，始终先打开外壳，内层以加载占位符或骨架屏过渡。

### 2. 固定像素尺寸在复合弹性布局中极易引发溢出

在 Flex/Grid 容器中，内部元素的固定像素高度与字体大小、行高不匹配时，会产生不可预料的溢出，破坏容器尺寸假设。此类问题在本地开发时不易察觉，但在不同字体渲染环境或缩放比例下会放大。

**行动项**: 制定 UI 样式规范：在弹性容器内尽量避免使用硬编码像素高度，优先使用 Tailwind 的 `h-*` 等相对单位类；对内联计数徽章等紧凑元素，强制设置 `leading-none`。

### 3. 为关键交互路径建立“自我恢复”机制

浮动导轨的死点击问题暴露了以往过度依赖外部（`ChatLayout`）初始化的脆弱性。任何外部效应的延迟或丢失都可能使 UI 陷入不可恢复的死状态。

**行动项**: 核心 UI 组件应在挂载时主动检查其依赖项的就绪状态，并在缺失时启动自我恢复或修复流程，而非仅仅等待外部推动。

## 预防措施

### 短期
- [ ] 对 `effectiveIsOpen` 模式进行全局审计，排查是否有其他面板/侧边栏使用了类似的绑定耦合逻辑
- [ ] 为工件侧边栏增加集成测试，覆盖线程切换后立即点击导轨的场景（包括模拟工作区绑定延迟）
- [ ] 添加工件侧边栏打开时的加载占位符 UI 的视觉回归测试

### 长期
- [ ] 抽象出“异步面板壳层”（`AsyncPanelShell`）组件，统一处理“立即打开 + 内部占位 + 自我初始化”的模式，避免各处重复实现
- [ ] 在 E2E 测试中加入工作区异步绑定的延迟场景，确保所有交互路径均可恢复
- [ ] 将 Tailwind 的固定像素类（如 `w-[16px]`）纳入 lint 提示，在 MR 中标记审批

## 相关文档

- `src/components/artifacts/ArtifactSidebar.tsx` - 工件侧边栏主组件，包含打开逻辑、标签栏、浏览器宿主等
- `src/contexts/ArtifactWorkspaceContext.tsx` - 工作区上下文，提供 `initWorkspace` 等绑定方法