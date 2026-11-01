# Postmortem: 子代理胶囊样式与点击修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-301 |
| **严重级别** | P2 - 一般 (用户体验/可用性问题) |
| **影响范围** | iOS 端使用浮动玻璃控件的用户，尤其是发送按钮与子代理胶囊；桌面端 herdr 中查看子代理胶囊与工作栏并排的用户；iPad 端使用 Recents/Projects 列表切换的用户 |
| **发生时间** | 2026-11-01 17:25:53 ~ 17:27:49 (+0800) |
| **持续时间** | 约 2 分钟（以可追溯修复提交计算） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个平台的用户体验问题。

在 iOS 端，`FloatingChrome` 浮动玻璃修饰器默认启用了交互式玻璃。交互式玻璃会自行处理触摸事件，当它包裹或位于按钮内部时，会截获点击并播放自己的按压反馈，导致按钮的首次点击无法触发。典型表现是：

- **发送按钮**：用户点击后出现按压反馈，但消息并未发送，需要多次点击才能生效。
- **子代理胶囊**：用户点击子代理胶囊以打开列表或详情时，第一下没有反应。
- **Agent 相关按钮**：多个位于玻璃胶囊中的按钮存在同样问题。

在桌面端 herdr 中，子代理胶囊被硬编码为 `38px` 高，而旁边的工作栏只有 `35px`，导致胶囊比工作栏高出 `3px`，在视觉上明显不齐，破坏右侧操作区的整体感。

此外，同一 iOS 修复提交还顺带修复了 iPad 上 Recents/Projects 切换控件位于 iOS 26 `safeAreaBar` 上时透明材质透出底层列表行的问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-01 17:25:53 | 修复 iOS 端按钮与子代理胶囊首点失效；iPad 列表切换使用独立玻璃材质 | `fc73aace` |
| 2026-11-01 17:27:49 | 修复 herdr 端子代理胶囊与工作栏高度不一致 | `b807c393` |

## 根因分析

### 问题 1: iOS `FloatingChrome` 默认交互行为导致按钮首点失效

**文件**: `ios-native/Alma/Design/Motion.swift`

**问题**：
`FloatingChrome` 是一个 iOS 浮动玻璃材质修饰器。其 `interactive` 参数默认值为 `true`。当 `interactive = true` 时，交互式玻璃会自行处理 hit-testing 和按压动画。这种 UIKit 手势层覆盖在 SwiftUI 按钮上时，按钮的点击事件会被玻璃层截获，导致按钮首次点击只显示按压效果，而不会触发实际动作。

大量调用方此前已经手动传入 `interactive: false` 来规避该问题，但这是脆弱的：默认值仍不安全，新加入的发送按钮、子代理胶囊等调用点如果没有显式传参，就会重新踩入陷阱。

```swift
// 问题代码
struct FloatingChrome<S: Shape>: ViewModifier {
    let shape: S
    var tint: Color? = nil
    var interactive = true

    func body(content: Content) -> AnyView {
        if #available(iOS 26.1, *) {
            // ...
        }
    }
}
```

**修复**：
将 `interactive` 默认值改为 `false`，使玻璃材质默认保持静止、不拦截触摸；按钮通过 `.pressable` ButtonStyle 获得按压反馈。同时增加 `enabled` 参数，允许完全禁用玻璃装饰，便于在不需要时直接透传内容。

```swift
// 修复代码
struct FloatingChrome<S: Shape>: ViewModifier {
    let shape: S
    var tint: Color? = nil
    /// Interactive glass answers touches itself: around or inside a Button
    /// it plays its press and can keep the tap from the button, so a send
    /// or a pill took several tries (the press showing, nothing sent).
    /// Buttons get their press from `.pressable`; glass stays still.
    var interactive = false
    var enabled = true

    func body(content: Content) -> AnyView {
        if !enabled { return AnyView(content) }
        if #available(iOS 26.1, *) {
            // ...
        }
    }
}
```

默认值改变后，原来显式写 `interactive: false` 的调用点变成了冗余代码，因此大量调用点只需清理参数，行为保持不变。例如：

```swift
// 修复前：显式传 interactive: false
.floatingChrome(RoundedRectangle(cornerRadius: 16, style: .continuous), interactive: false)

// 修复后：使用新的安全默认值
.floatingChrome(RoundedRectangle(cornerRadius: 16, style: .continuous))
```

```swift
// 修复前
.floatingChrome(Capsule(), interactive: false)

// 修复后
.floatingChrome(Capsule())
```

这一改动从根上避免了“忘记传 `interactive: false` 导致按钮点击失效”的问题。

### 问题 2: 子代理胶囊固定高度与工作栏高度不一致

**文件**: `src/components/herdr/ChatView.tsx`、`src/components/herdr/Subagents.tsx`

**问题**：
子代理胶囊被硬编码为 `h-[38px]`，而同一行内的工作栏高度实际为 `35px`。父容器使用 `flex items-center`，子元素按各自内容高度排列，不会自动拉伸，导致胶囊比工作栏高出 `3px`，视觉上明显不齐。

```tsx
// 问题代码 - 父容器使用 items-center
<div className="flex items-center gap-2">
```

```tsx
// 问题代码 - 胶囊硬编码高度
'flex h-[38px] shrink-0 items-center gap-1 rounded-full border border-border/70 bg-background/95 pr-3 pl-2 shadow-sm backdrop-blur',
```

**修复**：
父容器从 `items-center` 改为 `items-stretch`，使子元素在交叉轴上拉伸到行高。同时移除胶囊的固定 `h-[38px]`，改为 `only:min-h-[38px]`，仅当胶囊作为唯一子元素时才保持 `38px` 的最小高度；当它与工作栏并排出现时，则自动适应容器高度，与工作栏完全一致。

```tsx
// 修复代码 - 父容器使用 items-stretch
{/* Stretched, so the pill stands exactly as tall as the working bar. */}
<div className="flex items-stretch gap-2">
```

```tsx
// 修复代码 - 胶囊使用弹性尺寸
'flex shrink-0 items-center gap-1 rounded-full only:min-h-[38px] border border-border/70 bg-background/95 pr-3 pl-2 shadow-sm backdrop-blur',
```

同时，组件注释也从“A small pill beside the working bar”更新为“A small pill beside the working bar, as tall as it”，明确了新的高度行为。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `fc73aace` | 修复 iOS 端发送按钮、子代理胶囊首点失效；iPad 列表切换改为独立玻璃材质 |
| `b807c393` | 修复 herdr 端子代理胶囊与工作栏高度不一致，使用 flex stretch 与 `only:min-h` |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **交互失效** | 高 | iOS 端发送按钮、子代理胶囊等玻璃控件首次点击无响应，用户需多次点击 |
| **视觉不一致** | 低 | desktop herdr 子代理胶囊比工作栏高 3px，视觉不齐 |
| **内容透出** | 中 | iPad 端 Recents/Projects 切换控件透明材质透出底层列表行，可读性下降 |
| **用户困惑** | 中 | 点击有按压反馈但无实际动作，用户难以判断是否已触发 |
| **开发一致性** | 低 | 大量调用点依赖显式 `interactive: false`，存在重复且易遗漏 |

## 经验教训

### 1. UI 修饰器的默认值必须选择安全行为

`FloatingChrome` 的 `interactive` 默认值为 `true`，导致所有未指定参数的调用点都继承了一个会截获手势的危险行为。对于可能影响触摸命中的组件，默认值应设置为不拦截、不干预；需要交互时才应显式开启。

**行动项**: 审查所有 UI 组件、修饰器的默认参数，尤其是涉及手势、点击、hit-testing 的组件，确保默认值安全。

### 2. 使用弹性布局代替硬编码尺寸

子代理胶囊的固定 `38px` 高度与相邻工作栏的 `35px` 不匹配，因为父容器使用了 `items-center`，没有让子元素拉伸。硬编码尺寸在响应式和跨组件布局中极易产生不一致。应该优先使用 `items-stretch`、`min-height`、设计 Token 等弹性约束。

**行动项**: 检查所有并排显示的子组件是否存在硬编码宽高，改为弹性尺寸或统一定义 Token。

### 3. 跨端一致性问题需要同步排查

本次问题同时出现在 iOS 原生端和桌面 web/React 端，虽然根因不同，但都影响子代理胶囊的用户体验。一个功能的多端实现可能各自引入类似问题，需要建立跨端 UI 一致性检查机制。

**行动项**: 对跨端共用的视觉组件建立验收清单，至少覆盖尺寸、交互响应、玻璃/阴影材质行为。

## 预防措施

### 短期

- [ ] 全局搜索 `.floatingChrome` 调用，确认默认行为变更后没有遗漏的交互需求。
- [ ] 回归测试 iOS 端发送按钮、子代理胶囊、Agent 工作栏的首次点击响应。
- [ ] 检查 desktop herdr 中所有 flex 行内硬编码高度，改为 `items-stretch` 或统一高度 Token。

### 长期

- [ ] 为 `FloatingChrome` 等 UI 修饰器编写单元/UI 测试，覆盖手势命中行为。
- [ ] 建立 SwiftUI 交互组件规范：玻璃、胶囊、卡片等默认不拦截触摸，按压反馈统一由 ButtonStyle 提供。
- [ ] 实现跨端 UI 组件的一致性设计系统，避免同类问题在 web/iOS/Android 分头出现。

## 相关文档

- `ios-native/Alma/Design/Motion.swift` - `FloatingChrome` 默认交互行为与 `enabled` 参数
- `src/components/herdr/ChatView.tsx` - 子代理胶囊容器布局调整
- `src/components/herdr/Subagents.tsx` - 子代理胶囊尺寸样式调整
- `ios-native/Alma/Agents/AgentChatItems.swift` - Agent 队列栈玻璃样式清理
- `ios-native/Alma/Agents/AgentPaneView.swift` - Agent 面板按钮、工作栏、重启栏、输入框等玻璃样式清理
- `ios-native/Alma/Agents/AgentScreen.swift` - Agent 屏幕胶囊按钮玻璃样式清理
- `ios-native/Alma/Agents/AgentsHomeView.swift` - 工作区栏与提示卡片玻璃样式清理
- `ios-native/Alma/App/RootView.swift` - 重连提示与本地路由提示玻璃样式清理
- `ios-native/Alma/Artifacts/ScreenFullView.swift` - 全屏视图胶囊玻璃样式清理
- `ios-native/Alma/Chat/ChatView.swift` - 聊天视图圆形按钮玻璃样式清理
- `ios-native/Alma/Chat/ComposerPickers.swift` - 选择器面板玻璃样式清理
- `ios-native/Alma/Chat/ComposerView.swift` - 输入框玻璃样式清理
- `ios-native/Alma/Chat/ImageAnnotateView.swift` - 图片标注条玻璃样式清理
- `ios-native/Alma/Chat/SubagentViews.swift` - 子代理详情按钮玻璃样式清理
- `ios-native/Alma/Threads/ThreadsView.swift` - iPad Recents/Projects 切换 safeAreaBar 玻璃修复