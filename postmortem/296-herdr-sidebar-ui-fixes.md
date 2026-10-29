# Postmortem: Herdr 侧边栏界面修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-296 |
| **严重级别** | P2 - 中等 (界面体验问题) |
| **影响范围** | 使用 Herdr 桌面端侧边栏、计算机菜单、工作栏以及 Alma/Herdr 切换开关的所有用户 |
| **发生时间** | 2026-10-30 04:06 ~ 2026-10-30 04:11 (修复提交窗口) |
| **持续时间** | 约 5 分钟（修复提交窗口），问题自相关功能上线以来即存在 |
| **修复 Commits** | 4 个 |

## 事故描述

本次事故包含四个独立的界面（UI/UX）缺陷，均位于 Herdr 侧边栏及相邻组件中，影响了用户操作的流畅性和视觉一致性：

1. **计算机菜单选择自动跳回**：用户在侧边栏计算机菜单中选择“这台 Mac”时，选择会立即跳回原来的计算机，需要多次操作才能成功切换。
2. **侧边栏间距不一致**：主机名、项目名与第一个分区标题之间的垂直间距不均匀，破坏了视觉节奏。
3. **工作栏显示通用旋转图标**：桌面端工作栏使用通用的 `Loader2` 旋转图标，而非 iOS 端特有的 Alma 打字动画，降低了品牌一致性和辨识度。
4. **Alma/Herdr 切换开关问题**：侧边栏切换时，开关没有从旧位置滑动到新位置的过渡动画，并且 ProjectSidebar 中的开关因标题栏高度不同而出现垂直偏移。

这些问题均属于界面体验范畴，未造成数据丢失或安全风险，但对用户体验和产品专业度产生了负面影响。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-30 04:06:54 | 修复工作栏 Alma 打字动画 | `97607350` |
| 2026-10-30 04:06:54 | 修复 Alma/Herdr 切换开关滑动与对齐 | `e0ce2151` |
| 2026-10-30 04:09:50 | 修复侧边栏间距不一致 | `7037d57a` |
| 2026-10-30 04:11:53 | 修复计算机菜单选择跳回 | `f72c1b37` |

## 根因分析

### 问题 1: 计算机菜单选择被副作用覆盖导致自动跳回

**文件**: `src/pages/AgentsPage.tsx`

**问题**：`AgentsPage` 使用 `useEffect` 将路由参数中的主机 ID 同步到全局状态 `hosts.selected`。但该副作用同时依赖于 `hosts.selected`，当用户手动选择新计算机时，`hosts.selected` 先发生变化，此时路由尚未更新（仍指向旧计算机）。副作用检测到 `hosts.selected !== params.host`，误认为需要按路由纠正选择，于是再次调用 `herdrHosts.select(params.host)`，将选择重置为旧计算机。

```typescript
// 问题代码
useEffect(() => {
    if (params.host && hosts.ready && hosts.selected !== params.host && hosts.hosts.some(h => h.id === params.host)) herdrHosts.select(params.host);
}, [params.host, hosts.ready, hosts.selected, hosts.hosts]);
```

**修复**：引入 `useRef` 记录上次已跟随的路由参数，并将 `hosts.selected` 从依赖数组中移除。副作用现在只在路由参数变化时执行，不再响应选择状态的变化。

```typescript
// 修复代码
const followed = useRef<string | null>(null);
useEffect(() => {
    if (!params.host) followed.current = null;
    if (!params.host || !hosts.ready || followed.current === params.host) return;
    if (!hosts.hosts.some(h => h.id === params.host)) return;
    followed.current = params.host;
    herdrHosts.select(params.host);
}, [params.host, hosts.ready, hosts.hosts]);
```

### 问题 2: 主机、项目与首个分区标题之间间距不一致

**文件**: `src/components/herdr/HerdrSidebar.tsx`

**问题**：设计意图是在主机名、项目名和第一个分区标题之间保持约 20px 的“墨迹到墨迹”间距。但原代码中主机容器使用了 `mb-[2px]`，项目容器使用了 `mb-[10px]`，导致实际间距不均匀，视觉上出现拥挤或过大的空白。

```typescript
// 问题代码
<div className="relative z-10 mx-[8px] mt-[14px] mb-[2px] flex h-[28px] shrink-0 items-center gap-[2px]">
...
{workspaces.length > 1 && (
    <div className="relative z-10 mx-[8px] mb-[10px] flex shrink-0">
```

**修复**：调整底部外边距，使每个元素下方的间距加起来达到约 20px：主机容器 `mb-[8px]`，项目容器 `mb-[5px]`。

```typescript
// 修复代码
<div className="relative z-10 mx-[8px] mt-[14px] mb-[8px] flex h-[28px] shrink-0 items-center gap-[2px]">
...
{workspaces.length > 1 && (
    <div className="relative z-10 mx-[8px] mb-[5px] flex shrink-0">
```

### 问题 3: 工作栏使用通用旋转图标而非 Alma 打字动画

**文件**: `src/components/herdr/PaneBars.tsx`, `src/index.css`, `src/assets/alma-busy.png` (新增)

**问题**：桌面端 `WorkingBar` 使用通用的 `Loader2` 旋转图标，而 iOS 端的 `WorkingBar` 使用的是 AlmaBusy 精灵图动画（32 帧，8×4 排列，4 秒循环）。这导致桌面端与移动端体验不一致，且无法传达“Alma 正在打字”的特定状态。

```typescript
// 问题代码（PaneBars.tsx）
<Loader2 className="size-3.5 shrink-0 animate-spin text-muted-foreground" strokeWidth={2.5} />
<span className="min-w-0 flex-1 truncate text-left text-[13px] text-foreground">{activity ?? t('herdr.pane.working')}</span>
```

**修复**：新增 `AlmaBusy` 组件，使用 `alma-busy.png` 精灵图作为背景图，通过 CSS `steps()` 动画逐帧播放。同时将文本颜色调整为 `text-muted-foreground`，与 iOS 端一致。

```typescript
// 修复代码（PaneBars.tsx）
function AlmaBusy() {
    return <span aria-hidden className="alma-busy size-6 shrink-0" style={{ backgroundImage: `url(${almaBusyUrl})` }} />;
}
...
<AlmaBusy />
<span className="min-w-0 flex-1 truncate text-left text-[13px] text-muted-foreground">{activity ?? t('herdr.pane.working')}</span>
```

```css
/* 修复代码（index.css 关键部分） */
@keyframes alma-busy-x {
    to { background-position-x: calc(800% / 7); }
}
@keyframes alma-busy-y {
    to { background-position-y: calc(400% / 3); }
}
.alma-busy {
    background-size: 800% 400%;
    background-position: 0 0;
    animation:
        alma-busy-x 1s steps(8) infinite,
        alma-busy-y 4s steps(4) infinite;
}
@media (prefers-reduced-motion: reduce) {
    .alma-busy { animation: none; }
}
```

### 问题 4: Alma/Herdr 切换开关跨侧边栏无滑动动画且垂直偏移

**文件**: `src/components/herdr/SidebarSideToggle.tsx`, `src/components/ProjectSidebar.tsx`

**问题**：每个侧边栏都渲染自己的 `SidebarSideToggle` 实例。当用户在侧边栏间切换时，新实例挂载，开关滑块直接出现在目标位置，没有从上一个位置滑动的过渡动画。此外，`ProjectSidebar` 的标题栏高度比其它侧边栏短约 4px，导致开关垂直位置偏高，切换时出现明显的视觉跳动。

```typescript
// 问题代码（SidebarSideToggle.tsx 关键部分）
<span
    aria-hidden
    className="absolute top-[2px] bottom-[2px] left-[2px] w-[calc(50%-2px)] rounded-[7px] bg-background shadow-[0_1px_2px_rgba(0,0,0,0.12)] transition-transform duration-[160ms] ease-out dark:bg-muted dark:shadow-[0_1px_2px_rgba(0,0,0,0.35)]"
    style={{ transform: agents ? 'translateX(100%)' : 'translateX(0)' }}
/>
```

```typescript
// 问题代码（ProjectSidebar.tsx）
<SidebarSideToggle className="pt-2" />
```

**修复**：在 `SidebarSideToggle` 中使用模块级变量 `shownAgents` 记住上一次的开关状态，并在 `useLayoutEffect` 中先设置初始 transform 为上一状态，强制重排后再设置目标状态，从而产生滑动动画。同时调整 `ProjectSidebar` 中的内边距为 `pt-[calc(1.25rem-7px)]`，使开关在所有侧边栏中垂直对齐到同一高度（3rem）。

```typescript
// 修复代码（SidebarSideToggle.tsx 关键部分）
let shownAgents: boolean | null = null;
...
const thumbRef = useRef<HTMLSpanElement>(null);
useLayoutEffect(() => {
    const thumb = thumbRef.current;
    if (!thumb) return;
    const at = (side: boolean) => (side ? 'translateX(100%)' : 'translateX(0)');
    if (!thumb.style.transform && shownAgents !== null && shownAgents !== agents) {
        thumb.style.transform = at(shownAgents);
        void thumb.offsetWidth; // 提交起始位置，使后续变化产生过渡
    }
    thumb.style.transform = at(agents);
    shownAgents = agents;
}, [agents]);
...
<span
    ref={thumbRef}
    aria-hidden
    className="absolute top-[2px] bottom-[2px] left-[2px] w-[calc(50%-2px)] rounded-[7px] bg-background shadow-[0_1px_2px_rgba(0,0,0,0.12)] transition-transform duration-[280ms] ease-[cubic-bezier(0.32,0.72,0,1)] motion-reduce:transition-none dark:bg-muted dark:shadow-[0_1px_2px_rgba(0,0,0,0.35)]"
/>
```

```typescript
// 修复代码（ProjectSidebar.tsx）
<SidebarSideToggle className="pt-[calc(1.25rem-7px)]" />
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `f72c1b37` | fix(herdr): picking This Mac in the computer menu no longer snaps back |
| `7037d57a` | fix(herdr): even spacing between the host, project and first section lines |
| `97607350` | fix(herdr): the working bar shows Alma typing, as on iOS |
| `e0ce2151` | fix(herdr): the Alma/Herdr toggle slides across sidebars and stays put |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **操作困扰** | 中 | 选择“这台 Mac”后菜单自动跳回，用户需多次点击才能完成切换，影响效率 |
| **视觉不一致** | 低 | 侧边栏主机、项目与分区标题间距不均匀，降低界面精致度 |
| **品牌体验** | 低 | 工作栏显示通用旋转图标而非 Alma 打字动画，弱化了产品特色 |
| **交互不连贯** | 低 | 切换侧边栏时 Alma/Herdr 开关无滑动过渡，且垂直位置偏移，造成视觉跳动 |

## 经验教训

### 1. 副作用依赖必须精确区分数据源与状态源

在 `AgentsPage` 中，副作用同时依赖路由参数和内部状态 `hosts.selected`，形成了反馈回路：用户手动改变选择 → 状态变化 → 副作用误判为路由需要同步 → 重新选择旧值。正确做法是让副作用只依赖真正的数据源（路由参数），并利用 `useRef` 避免重复处理。

**行动项**: 审查所有使用 `useEffect` 同步路由与内部状态的代码，确保依赖数组不包含被同步的状态本身，并补充路由变化与手动操作的单元测试。

### 2. 视觉间距与动画细节需要设计约束

间距不均和动画缺失反映出缺少统一的设计 token 和视觉回归检查。手动调整单个组件的外边距容易导致不一致，而动画细节（如跨组件过渡）则需要从组件生命周期层面考虑。

**行动项**: 建立侧边栏等核心组件的设计规范文档，使用统一间距 token；引入视觉回归测试，覆盖不同侧边栏和状态下的截图对比。

### 3. 跨组件实例的状态记忆需要谨慎处理

`SidebarSideToggle` 使用模块级变量 `shownAgents` 来记住上次开关状态，以便跨实例进行动画。这种做法虽在本次修复中有效，但存在潜在风险（如 SSR、多窗口或并发渲染下的状态串扰），需要更规范的解决方案。

**行动项**: 评估是否应将 `shownAgents` 提升至 React Context 或全局状态管理（如 Zustand），并添加跨侧边栏切换的 E2E 测试，确保动画与状态一致。

## 预防措施

### 短期

- [ ] 为 `AgentsPage` 的路由同步逻辑添加单元测试，覆盖手动选择计算机、路由参数变化、主机列表加载等场景。
- [ ] 为 `HerdrSidebar` 的间距添加截图测试，确保不同项目数量下间距均匀。
- [ ] 为 `SidebarSideToggle` 添加跨侧边栏切换的 E2E 测试，验证滑动动画和垂直对齐。
- [ ] 为 `WorkingBar` 的 `AlmaBusy` 动画添加 `prefers-reduced-motion` 下的降级测试。

### 长期

- [ ] 建立统一的设计 token 系统（间距、动画时长、缓动曲线等），并在组件中强制执行。
- [ ] 引入视觉回归测试框架（如 Playwright screenshot testing），覆盖关键 UI 组件。
- [ ] 审查所有 `useEffect` 依赖数组，利用 ESLint 规则 `react-hooks/exhaustive-deps` 并结合人工复核，避免多余依赖引发副作用循环。
- [ ] 评估跨组件实例状态记忆的标准化方案，避免使用裸模块级变量。

## 相关文档

- `src/pages/AgentsPage.tsx` - 计算机选择与路由同步逻辑
- `src/components/herdr/HerdrSidebar.tsx` - 侧边栏主机/项目/分区间距
- `src/components/herdr/PaneBars.tsx` - 工作栏 Alma 打字动画显示
- `src/assets/alma-busy.png` - Alma 打字精灵图 (32 帧，8×4 排列)
- `src/index.css` - AlmaBusy 动画关键帧及减少动画支持
- `src/components/herdr/SidebarSideToggle.tsx` - Alma/Herdr 切换开关动画逻辑
- `src/components/ProjectSidebar.tsx` - ProjectSidebar 中开关垂直对齐