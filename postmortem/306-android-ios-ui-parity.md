# Postmortem: 安卓界面与iOS视觉一致性修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-306 |
| **严重级别** | P3 - 一般 (视觉一致性问题) |
| **影响范围** | 所有使用 Android 原生客户端的用户；涉及聊天 Markdown、代码查看、终端、导航栏、文件预览、Agent 工作状态、分段控件、项目排序设置等界面 |
| **发生时间** | 2026-11-02 ~ 2026-11-02 |
| **持续时间** | 约 2 小时（集中修复窗口） |
| **修复 Commits** | 6 个 |

## 事故描述

Android 原生客户端在多个核心界面与 iOS 存在可测量的视觉偏差，用户在安卓设备上看到与 iOS 明显不一致的界面表现。问题主要集中在排版和组件绘制层面：

1. **等宽字体推进宽度不匹配**：JetBrains Mono 的默认字符推进为 0.6em，而 iOS 使用的 SF Mono 为 0.618em。这导致 Android 上代码列宽约窄 4%，长代码行出现可感知的漂移。
2. **源文件查看页面和文件错误状态不一致**：开发调试页的源文件查看器在深色模式下绘制了错误的背景色；文件加载失败时"Try Again"按钮使用了带边框的按钮样式，与 iOS `ContentUnavailableView` 的原生按钮不一致。
3. **源代码、终端和分段控件标题不符合 iOS 规范**：代码行高未固定为 SF Mono 的 19.33pt；Tab 缩进未按 UIKit 的 28pt 制表符停止位展开；终端绘制越界覆盖了整个窗口；分段控件标题缺少 UISegmentedControl 的内边距和截断行为；ini/toml 高亮器错误地将值部分着色。
4. **Markdown 文本和行内代码样式偏差**：Markdown 默认使用 Compose 的 LocalContentColor，而非 iOS 的 `Sys.label`（UIKit label 颜色）；行内代码错误地应用了 0.9em 字号和背景填充，iOS 实际绘制为全尺寸、无背景。
5. **长按消息预览渐隐完全失效**：`drawWithContent` 放在 `.layout` 内部，导致渐隐在未裁切高度上绘制，被裁切后用户完全看不到渐隐效果。
6. **禁用按钮文字颜色过浅**：项目排序设置中的"Restore Computer Order"在禁用时使用了 `Sys.tertiaryLabel`，但 iOS 的禁用 List 按钮应为 `Sys.secondaryLabel`。
7. **导航栏滚动边缘和标题定位问题**：滚动边缘过度依赖模糊效果，在模拟器上渲染为平面 scrim，无法形成 iOS 26 的柔和渐隐；导航栏标题在未居中时紧贴返回按钮，而非位于返回按钮和尾随按钮之间的居中位置。
8. **Agent 工作状态指示器错误**：Android 使用了普通 Spinner，iOS 使用"galaxy"星点旋转动画；且状态切换缺少动画过渡。
9. **终端底部安全区处理错误**：终端网格绘制未剪裁，且底部仅使用 `imePadding`，未正确处理导航栏安全区，导致网格颜色污染整个窗口。

这是一个涉及用户视觉体验和跨平台品牌一致性的 P3 问题，虽然没有数据风险，但会影响用户对应用品质的感知，并可能导致用户误判代码缩进、消息状态等界面信息。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 11-02 20:16 | 修复导航栏软滚动边缘、标题居中、galaxy 工作指示器 | `dc08d978` |
| 11-02 20:49 | 修复禁用 Restore Computer Order 颜色 | `9c043afa` |
| 11-02 21:02 | 修复 Markdown 文本、行内代码及长按预览渐隐 | `c34170b4` |
| 11-02 21:18 | 修复源代码视图、终端和分段标题 | `bad51c9c` |
| 11-02 21:46 | 修复源文件查看页面和文件错误状态 | `6903bdf5` |
| 11-02 22:14 | 修复等宽字体推进匹配 SF Mono (0.618em) | `4e168be9` |

## 根因分析

### 问题 1：等宽字体推进宽度不匹配 SF Mono

**文件**: `android-native/app/src/main/java/me/yetone/alma/design/Type.kt`, `android-native/app/src/main/java/me/yetone/alma/markdown/MarkdownBlocks.kt`

**问题**：Android 使用 JetBrains Mono 替代 SF Mono，但未补偿两者字符推进宽度差异。JetBrains Mono 推进为 0.6em，SF Mono 为 0.618em。在 16pt 字号下实测分别为 9.52dp 和 9.89dp，导致 Android 上代码每列窄约 4%，长行累计漂移。Tab 展开逻辑也使用了错误的 9.6f 推进值。

```kotlin
// 问题代码 — Type.kt
val Mono = FontFamily(
    Font(R.font.jetbrainsmononerdfontmono_regular, FontWeight.Normal),
    Font(R.font.jetbrainsmononerdfontmono_bold, FontWeight.Bold),
)
// ...
letterSpacing = if (mono) 0.em else tracking(size),
// ...
val TextStyle.monospaced get() = copy(fontFamily = Mono, letterSpacing = 0.em)

// 问题代码 — MarkdownBlocks.kt
val x = col * 9.6f
val stop = (kotlin.math.floor(x / 28f) + 1) * 28f
val n = kotlin.math.round((stop - x) / 9.6f).toInt().coerceAtLeast(1)
```

**修复**：引入 `MonoTracking = 0.02.em` 补偿推进差异，并在所有 mono 样式中应用。Tab 展开改用 9.89pt 推进值。

```kotlin
// 修复代码 — Type.kt
val MonoTracking = 0.02.em

fun sysFont(size: Int, weight: FontWeight = FontWeight.Normal, mono: Boolean = false): TextStyle {
    // ...
    letterSpacing = if (mono) MonoTracking else tracking(size),
    // ...
}
val TextStyle.monospaced get() = copy(fontFamily = Mono, letterSpacing = MonoTracking)

// 修复代码 — MarkdownBlocks.kt
val x = col * 9.89f
val stop = (kotlin.math.floor(x / 28f) + 1) * 28f
val n = kotlin.math.round((stop - x) / 9.89f).toInt().coerceAtLeast(1)
```

---

### 问题 2：源文件查看页面和文件错误状态

**文件**: `android-native/app/src/main/java/me/yetone/alma/app/DevSurfaces.kt`, `android-native/app/src/main/java/me/yetone/alma/design/Ios.kt`, `android-native/app/src/main/java/me/yetone/alma/artifacts/FilePreviewView.kt`, `android-native/app/src/main/java/me/yetone/alma/agents/AgentFilesSheet.kt`

**问题**：开发调试页的源文件查看器在 `NavigationStack` 页面中绘制的背景是 `Theme.Surface`，但 iOS 页面绘制的是系统背景（深色模式下为纯黑），导致深色模式可见的错误底色。同时，`NavigationStack` 内联栏较高，缺少 6dp 间距补偿。文件加载错误时，"Try Again"使用了 `BorderedButton`（带边框和填充），而 iOS `ContentUnavailableView` 的按钮是纯文本 15pt 按钮。

```kotlin
// 问题代码 — DevSurfaces.kt
Column(Modifier.fillMaxSize()) {
    NavBar(title = { NavTitle(File(path).name) }, modifier = Modifier.statusBarsPadding())
    SourceView(text, "ini")
}

// 问题代码 — FilePreviewView.kt / AgentFilesSheet.kt
ContentUnavailable("Couldn't open", "doc.questionmark", err) {
    BorderedButton("Try Again") { scope.launch { load() } }
}
```

**修复**：显式设置系统背景并添加 6dp 间距；新增 `UnavailableActionButton` 组件，实现 iOS 风格的纯文本按钮。

```kotlin
// 修复代码 — DevSurfaces.kt
Column(Modifier.fillMaxSize().background(Sys.systemBackground)) {
    NavBar(title = { NavTitle(File(path).name) }, modifier = Modifier.statusBarsPadding())
    Spacer(Modifier.height(6.dp))
    SourceView(text, "ini")
}

// 修复代码 — Ios.kt
@Composable
fun UnavailableActionButton(text: String, onClick: () -> Unit) {
    Box(Modifier.offset(y = (-2).dp).pressable { onClick() }) {
        T(text, IosFont.subheadline.copy(lineHeight = 20.sp), Theme.Text.primary)
    }
}

// 修复代码 — FilePreviewView.kt / AgentFilesSheet.kt
ContentUnavailable("Couldn't open", "doc.questionmark", err) {
    UnavailableActionButton("Try Again") { scope.launch { load() } }
}
```

---

### 问题 3：源代码行高、Tab 展开、终端绘制和分段控件

**文件**: `android-native/app/src/main/java/me/yetone/alma/artifacts/FilePreviewView.kt`, `android-native/app/src/main/java/me/yetone/alma/artifacts/TerminalView.kt`, `android-native/app/src/main/java/me/yetone/alma/design/Controls.kt`, `android-native/app/src/main/java/me/yetone/alma/design/Type.kt`, `android-native/app/src/main/java/me/yetone/alma/markdown/MarkdownBlocks.kt`

**问题**：这一组问题集中在代码查看和终端界面：

- **代码行高**：`IosFont.code` 未固定行高，Compose 使用 JetBrains Mono 的自然行高（更高），而 iOS 的 SF Mono 16pt 行距为 19.33pt。这会导致行高不一致。
- **Tab 展开**：`SourceView` 构建源行时直接传入原文，未调用 `expandTabs`，导致代码视图中的 Tab 按 Android 默认 20px 跳格，与 iOS 的 28pt 停止位不一致。
- **终端绘制越界**：`TerminalHostView.onDraw` 中 `drawColor` 未做 `clipRect`，Compose 在未剪裁的容器中承载视图，导致网格背景色绘制到了整个窗口（包括头部）。
- **终端底部安全区**：底部仅使用 `imePadding`，未合并导航栏安全区，不能像 SwiftUI 视图一样让网格停在底部安全区之上。
- **分段控件标题**：`SegmentedPicker` 标题未内边距且截断行为不符合 `UISegmentedControl`，在窄屏上标题直接溢出或紧贴边缘。
- **toml 高亮错误**：`Highlighter` 将 toml 中 `=` 后面的值错误地标记为 `Scope.Attr`，而 hljs 的 ini 语法只对键着色，值应保持为纯文本（除非是字面量、数字或字符串）。

```kotlin
// 问题代码 — Type.kt
val code = sysFont(16, mono = true)

// 问题代码 — FilePreviewView.kt
val attr = if (text.length > 40_000) AnnotatedString(text) else Highlighter.attributed(text, language, dark)

// 问题代码 — TerminalView.kt
canvas.drawColor(bg)

// 问题代码 — TerminalView.kt
Column(Modifier.fillMaxSize().imePadding()) {
    TerminalHost(session, api, state, lineMode, Modifier.weight(1f).fillMaxWidth())
    if (lineMode) TerminalLineBar(state)
}

// 问题代码 — Controls.kt
T(label(o), IosFont.footnote.copy(fontWeight = if (i == index) FontWeight.SemiBold else FontWeight.Medium), Sys.label, maxLines = 1)

// 问题代码 — MarkdownBlocks.kt
fam == Family.Toml && (nextNonSpace == ':' || nextNonSpace == '=') -> Scope.Attr
```

**修复**：

```kotlin
// 修复代码 — Type.kt
val code = sysFont(16, mono = true).copy(lineHeight = 19.33.sp)

// 修复代码 — FilePreviewView.kt
val expanded = expandTabs(text)
val attr = if (expanded.length > 40_000) AnnotatedString(expanded) else Highlighter.attributed(expanded, language, dark)

// 修复代码 — TerminalView.kt
canvas.clipRect(0, 0, width, height)
canvas.drawColor(bg)

// 修复代码 — TerminalView.kt
val bottom = WindowInsets.ime.union(WindowInsets.navigationBars)
Column(Modifier.fillMaxSize().windowInsetsPadding(bottom)) {
    TerminalHost(session, api, state, lineMode, Modifier.weight(1f).fillMaxWidth())
    if (lineMode) TerminalLineBar(state)
}

// 修复代码 — Controls.kt
T(
    label(o), IosFont.footnote.copy(fontWeight = if (i == index) FontWeight.SemiBold else FontWeight.Medium), Sys.label,
    Modifier.padding(horizontal = 4.5.dp), maxLines = 1,
)

// 修复代码 — MarkdownBlocks.kt
fam == Family.Toml -> if (nextNonSpace == '=') Scope.Attr else if (w in literals) Scope.Literal else null
```

另外，`fitLines` 从私有改为 internal，并在 `SourceView`、`HighlightedCode` 中应用，使行高钳制生效。

---

### 问题 4：Markdown 文本和行内代码绘制不一致；长按预览渐隐失效

**文件**: `android-native/app/src/main/java/me/yetone/alma/markdown/MarkdownBlocks.kt`, `android-native/app/src/main/java/me/yetone/alma/chat/MessageRow.kt`

**问题**：

- **Markdown 文本颜色**：Compose 默认使用 `LocalContentColor`，但 iOS 的 MarkdownUI 绘制时使用自己的 `.primary` 颜色（UIKit label：亮色下纯黑，暗色下纯白），而非应用的 `foregroundStyle`。这导致 Markdown 文本颜色与环境不匹配。
- **行内代码样式**：原实现为行内 Code 应用了 `fontSize = 0.9.em` 和 `background = codeBg`，但 Swift 的 `.markdownTextStyle(\.code)` 只应用了等宽字体变体；实测 iOS 行内代码为全尺寸、无背景填充。
- **长按预览渐隐**：`MessagePreview` 的 `drawWithContent` 位于 `.layout` 内部，在完整消息高度上计算渐变，而 `.layout` 随后裁切到 cap 高度，导致渐变完全被隐藏。

```kotlin
// 问题代码 — MarkdownBlocks.kt
is Code -> withStyle(SpanStyle(fontFamily = Mono, fontSize = 0.9.em, background = codeBg, letterSpacing = 0.em)) { append(n.literal) }

// 问题代码 — MarkdownBlocks.kt（MarkdownText 开头）
Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
    // ...
}

// 问题代码 — MessageRow.kt
Modifier
    .layout { m, c ->
        val p = m.measure(c.copy(maxHeight = Constraints.Infinity))
        val cap = maxHeight.roundToPx()
        tall = p.height > cap
        val h = min(p.height, cap)
        layout(p.width, h) { p.place(0, 0) }
    }
    .clipToBounds()
    .background(fill)
    .drawWithContent {
        drawContent()
        // 渐隐只在完整高度上绘制，之后被裁切
    }
```

**修复**：

```kotlin
// 修复代码 — MarkdownBlocks.kt
// MarkdownText 中
CompositionLocalProvider(LocalContentColor provides Sys.label) {
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        // ...
    }
}

// 修复代码 — MarkdownBlocks.kt 行内代码
is Code -> withStyle(SpanStyle(fontFamily = Mono, letterSpacing = 0.em)) { append(n.literal) }

// 修复代码 — MessageRow.kt
Modifier
    // 将 drawWithContent 移到 layout 之前，使其看到裁切后的高度
    .drawWithContent {
        drawContent()
        // 渐隐现在基于 cap 后的高度
    }
    .layout { m, c ->
        val p = m.measure(c.copy(maxHeight = Constraints.Infinity))
        val cap = maxHeight.roundToPx()
        tall = p.height > cap
        val h = min(p.height, cap)
        layout(p.width, h) { p.place(0, 0) }
    }
    .clipToBounds()
    .background(fill)
```

---

### 问题 5：禁用按钮文字颜色错误

**文件**: `android-native/app/src/main/java/me/yetone/alma/threads/ProjectOrderView.kt`

**问题**：`Restore Computer Order` 在禁用状态使用了 `Sys.tertiaryLabel`，但 iOS 的禁用 List 按钮实测为 `secondaryLabel`（白色背景上 RGB 约 140），`tertiaryLabel` 颜色过浅，导致可读性下降且与 iOS 不一致。

```kotlin
// 问题代码
T("Restore Computer Order", IosFont.body, if (followsMac) Sys.tertiaryLabel else Theme.accent)
```

**修复**：

```kotlin
// 修复代码
T("Restore Computer Order", IosFont.body, if (followsMac) Sys.secondaryLabel else Theme.accent)
```

---

### 问题 6：导航栏软滚动边缘、标题定位和 Agent 工作状态

**文件**: `android-native/app/src/main/java/me/yetone/alma/design/Ios.kt`, `android-native/app/src/main/java/me/yetone/alma/agents/AgentsHomeView.kt`, `android-native/app/src/main/java/me/yetone/alma/app/AlmaMessagingService.kt`

**问题**：这一组问题影响导航栏和 Agent 状态显示：

- **滚动边缘**：原实现依赖 `navEdgeBlur()` 的模糊效果形成滚动边缘渐隐。在没有 RenderEffect 支持的模拟器上，模糊退化为平面 scrim，无法形成 iOS 26 的柔和 wash，导致滚动文字直接撞上标题/副标题。
- **标题定位**：当标题未居中时，原逻辑将标题左对齐在返回按钮之后（`t.place(lw, ...)`），但 iOS `UINavigationBar` 将标题居中于返回按钮和尾随组之间的空白区域。实测聊天场景下，标题中心位于 `(back + group) / 2`。
- **Agent 工作状态**：原使用普通 `Spinner`，iOS 使用"galaxy"星点旋转动画，且状态切换无动画过渡。
- **FCM 日志缺失**：`onMessageReceived` 未记录任何消息到达日志，不利于排查。

```kotlin
// 问题代码 — Ios.kt（NavBar 滚动边缘，片段）
if (scrollEdge != null) Modifier.navEdgeBlur().drawBehind {
    drawRect(
        Brush.verticalGradient(
            0f to edge, (1f - fade) to edge, 1f to edge.copy(alpha = 0f),
        )
    )
}

// 问题代码 — Ios.kt（NavBarLayout 标题定位，片段）
t.place(if (centred) (w - t.width) / 2 else lw, (h - t.height) / 2)

// 问题代码 — AgentsHomeView.kt
AgentStatus.Working -> Spinner(SpinnerSize.small, color = Theme.accent)
```

**修复**：

```kotlin
// 修复代码 — Ios.kt（NavBar 滚动边缘）
val blurEnd = at(-4f)
Box(
    Modifier.fillMaxWidth().height(with(d) { h.toDp() })
        .navEdgeBlur(blurEnd, h)
        .drawBehind {
            drawRect(
                Brush.verticalGradient(
                    0f to scrollEdge,
                    at(-2f) to scrollEdge,
                    at(2f) to scrollEdge.copy(alpha = 0.6f),
                    at(6f) to scrollEdge.copy(alpha = 0.22f),
                    at(10f) to scrollEdge.copy(alpha = 0.05f),
                    1f to scrollEdge.copy(alpha = 0f),
                ),
            )
        },
)

// 修复代码 — Ios.kt（NavBarLayout 标题定位）
t.place(if (centred) (w - t.width) / 2 else lw + (room - t.width) / 2, (h - t.height) / 2)

// 修复代码 — AgentsHomeView.kt
AgentStatus.Working -> AgentWorkingIndicator()
// 添加 AnimatedContent 实现状态切换动画
```

其中 `AgentWorkingIndicator` 实现了 iOS galaxy 指示器：多个星点以不同半径和角速度围绕中心旋转，每个星点带弧形拖尾。

---

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `dc08d978` | 修复导航栏软滚动边缘、标题居中、galaxy 工作指示器，添加 FCM 日志 |
| `9c043afa` | 修复禁用 Restore Computer Order 使用 secondaryLabel |
| `c34170b4` | 修复 Markdown 文本颜色、行内代码样式，长按预览渐隐位置 |
| `bad51c9c` | 修复源代码行高、Tab 展开、终端裁剪/安全区、分段控件标题、toml 高亮 |
| `6903bdf5` | 修复源文件查看页面背景、文件错误状态按钮样式 |
| `4e168be9` | 修复等宽字体推进匹配 SF Mono (0.618em)，Tab 展开使用 9.89pt 推进 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **代码排版偏差** | 中 | 代码列宽窄约 4%，长行漂移；代码行高不一致 |
| **Tab 缩进错误** | 中 | 代码视图内 Tab 缩进按 Android 20px 而非 iOS 28pt 停止位，缩进视觉错位 |
| **深色模式背景错误** | 低 | 源文件查看页面在深色模式下背景色错误 |
| **错误重试按钮样式不一致** | 低 | "Try Again"按钮带边框和填充，而非 iOS 纯文本按钮 |
| **Markdown 行内代码样式偏差** | 低 | 行内代码显示为 0.9em 字号且带背景，与 iOS 全尺寸无背景不一致 |
| **长按消息预览无渐隐** | 低 | 长消息预览底部渐隐完全消失，用户感觉内容被生硬截断 |
| **禁用按钮文字过浅** | 低 | "Restore Computer Order"禁用时使用 tertiaryLabel，可读性差 |
| **导航栏滚动边缘失效** | 中 | 模拟器上滚动边缘退化为平面 scrim，滚动文字撞上标题/副标题 |
| **导航栏标题位置偏差** | 低 | 标题紧贴返回按钮而非居中于两侧按钮之间 |
| **Agent 工作状态指示器不一致** | 低 | 使用普通 Spinner 而非 iOS galaxy 动画，状态切换无过渡 |
| **终端底部安全区问题** | 低 | 终端网格绘制越界，未停在底部安全区之上 |
| **FCM 日志缺失** | 低 | 无法诊断推送消息到达情况 |

## 经验教训

### 1. 视觉对齐需要精确测量并固化平台差异

iOS 和 Android 即使使用相同磅值的字体，字符推进、行高、间距仍可能不同。不能在 Android 端假设 JetBrains Mono 可以无缝替代 SF Mono。必须通过实测 iOS 的排版参数（如 SF Mono 16pt 行距为 19.33pt，推进为 0.618em），并在代码中以命名常量（如 `MonoTracking`）固化这些差异。

**行动项**: 建立跨平台字体度量对照表，并在 `Type.kt` 中集中管理字体推进、行高和字距参数。

### 2. 不要依赖模糊等平台渲染特性作为唯一视觉保障

导航栏滚动边缘原实现依赖 `hazeEffect` 模糊。在没有 RenderEffect 的模拟器或低端设备上，模糊会降级为平面 scrim，导致设计意图完全失效。应始终提供不依赖模糊的降级方案（如渐变 wash），并验证模拟器和真机两种环境。

**行动项**: 对所有依赖模糊/渲染特效的 UI 组件建立降级渲染策略，并在模拟器和真机上进行视觉回归测试。

### 3. Compose 修饰符顺序决定绘制与裁剪语义

`drawWithContent` 放在 `.layout` 内部导致渐隐在正确的高度上不可见，根因是修饰符链的顺序语义：`.layout` 修改了测量高度，而 `.drawWithContent` 必须在 `.layout` 之前才能看到裁切后的尺寸。这类问题不会被编译器捕获，只能通过视觉验证发现。

**行动项**: 在代码评审中对包含 `.layout`、`.drawWithContent`、`.clipToBounds` 的链式修饰符进行专项检查，并添加视觉回归测试覆盖长消息预览。

### 4. iOS 控件行为需要逐项对照实现

分段控件标题内边距、禁用按钮颜色、ContentUnavailableView 按钮样式等细节，都需要逐项对照 iOS 系统控件的实际测量值实现，不能凭直觉使用默认值或通用样式。

**行动项**: 在安卓端组件库中为 iOS 对应控件建立对照规范文档，并定期进行视觉审计。

## 预防措施

### 短期

- [ ] 对安卓端所有等宽字体使用场景添加视觉回归测试，覆盖不同字号和长代码行
- [ ] 在模拟器和真机上验证导航栏滚动边缘的渐变效果
- [ ] 添加长消息预览渐隐的视觉回归测试
- [ ] 对文件预览错误状态、禁用按钮、分段控件标题进行 iOS 对照截图审计

### 长期

- [ ] 建立跨平台 UI 一致性检查清单，纳入每个新组件的开发流程
- [ ] 在 CI 中集成 Android 与 iOS 的对比截图测试，自动检测视觉偏差
- [ ] 将视觉常量（字体推进、行高、间距、安全区）集中管理，避免散落在多个文件
- [ ] 定期审查 Compose 修饰符链中的绘制、测量和裁剪顺序，开发静态分析规则检测常见误用

## 相关文档

- `android-native/app/src/main/java/me/yetone/alma/design/Type.kt` — 字体族、行高、字距管理，等宽字体推进补偿
- `android-native/app/src/main/java/me/yetone/alma/markdown/MarkdownBlocks.kt` — Markdown 渲染、代码高亮、Tab 展开、行高钳制
- `android-native/app/src/main/java/me/yetone/alma/agents/AgentFilesSheet.kt` — 代理文件预览错误状态按钮
- `android-native/app/src/main/java/me/yetone/alma/app/DevSurfaces.kt` — 开发调试页源文件查看器
- `android-native/app/src/main/java/me/yetone/alma/artifacts/FilePreviewView.kt` — 文件预览和源代码视图
- `android-native/app/src/main/java/me/yetone/alma/artifacts/TerminalView.kt` — 终端视图绘制和安全区处理
- `android-native/app/src/main/java/me/yetone/alma/design/Ios.kt` — iOS 风格组件库、导航栏、UnavailableActionButton
- `android-native/app/src/main/java/me/yetone/alma/design/Controls.kt` — 分段控件标题内边距和截断
- `android-native/app/src/main/java/me/yetone/alma/chat/MessageRow.kt` — 消息行和长按预览渐隐
- `android-native/app/src/main/java/me/yetone/alma/threads/ProjectOrderView.kt` — 项目排序视图禁用按钮颜色
- `android-native/app/src/main/java/me/yetone/alma/agents/AgentsHomeView.kt` — Agent 工作状态 galaxy 指示器
- `android-native/app/src/main/java/me/yetone/alma/app/AlmaMessagingService.kt` — FCM 消息到达日志