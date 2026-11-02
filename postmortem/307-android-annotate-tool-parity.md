# Postmortem: Android 标注工具与 iOS 对齐

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-307 |
| **严重级别** | P3 - 轻微（界面一致性与跨平台开发者体验问题） |
| **影响范围** | Android 原生版标注工具用户：使用绘图工具、调色板选色功能；以及使用 `ALMA_DEV_ANNOTATE` 进行开发/自动化截图的工程师 |
| **发生时间** | 2026-11-03 01:54:54 ~ 2026-11-03 01:58:32 |
| **持续时间** | 约 3 分 38 秒 |
| **修复 Commits** | 2 个 |

## 事故描述

Android 原生版标注工具在多个细节上与 iOS 版本不对齐，主要表现为：

1. **绘制工具图标错误**：Draw 工具使用 Lucide 的 `LineSquiggle`（循环波浪线），而不是 iOS SF Symbols 的 `scribble`（单笔画长斜线 + 折返 + 带钩的小锯齿），导致用户难以将图标与 iOS 版本对应。
2. **调色板选中颜色环不可见**：在调色板中，选中颜色的白色圆环被填充色覆盖或挤压，用户无法清晰识别当前选中的颜色。
3. **开发环境变量未生效**：`ALMA_DEV_ANNOTATE` 环境变量存在，但 `ChatView` 入口忽略该标志，不能像 iOS 那样直接打开标注编辑器，影响开发调试与自动化截图。

该问题不涉及数据损坏、崩溃或安全风险，但影响 Android 端标注工具的视觉一致性和开发效率，属于跨端对齐类问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-03 01:54:54 | 修复标注调色板选中颜色环被填充色覆盖；`ALMA_DEV_ANNOTATE` 可像 iOS 一样打开标注编辑器 | `9b0d237a` |
| 2026-11-03 01:58:32 | 将 Draw 工具图标从 Lucide `LineSquiggle` 替换为手写实现的 iOS `scribble` 字形 | `4e1663b9` |

## 根因分析

### 问题 1：绘图工具图标映射使用了错误的 Lucide 符号

**文件**：`android-native/app/src/main/java/me/yetone/alma/design/Sym.kt`

**问题**：  
`Sym.kt` 的符号映射在约第 149 行将名称 `"scribe"` 直接映射到 Lucide 的 `LineSquiggle`。虽然两者在语义上都可翻译为“涂鸦”，但实际视觉差异很大：Lucide 的 `LineSquiggle` 是一个带环的波浪线，而 iOS SF Symbols 的 `scribe` 是一条长斜线向上折返后向下、再带一个小锯齿和尾部钩子的单笔画图形。直接复用现有 Lucide 符号导致 Android 端 Draw 工具与 iOS 视觉不一致。

```kotlin
// 问题代码
"scribble" -> SymIcons.LineSquiggle
```

**修复**：  
新增 `ScribbleSymbol.kt`，手写复刻 iOS SF Symbol 的 `scribe` 路径数据，并在 `Sym.kt` 中将 `"scribe"` 指向新的 `ScribbleSymbol.Scribble`。

```kotlin
// 修复代码：Sym.kt
"scribble" -> ScribbleSymbol.Scribble

// 修复代码：新增 ScribbleSymbol.kt
internal object ScribbleSymbol {
    private const val D = "M3.2 14.3L13.3 5.3C14.8 4 17.2 4.6 16.4 6.8L9 16.3C8.2 17.5 9.4 18.6 10.4 17.7" +
        "L16.2 12.9C17.4 12 18.6 13.2 17.8 14.4L16.6 17.6C16.1 19 17.8 20.2 18.9 19.3L20.6 17.8"

    val Scribble: ImageVector by lazy {
        ImageVector.Builder(
            name = "scribble",
            defaultWidth = 24.dp,
            defaultHeight = 24.dp,
            viewportWidth = 24f,
            viewportHeight = 24f,
        ).apply {
            addPath(
                addPathNodes(D),
                stroke = SolidColor(Color.Black),
                strokeLineWidth = 1.9f,
                strokeLineCap = StrokeCap.Round,
                strokeLineJoin = StrokeJoin.Round,
            )
        }.build()
    }
}
```

### 问题 2：调色板选中颜色环被填充色覆盖

**文件**：`android-native/app/src/main/java/me/yetone/alma/chat/ImageAnnotateView.kt`

**问题**：  
在调色板项中，外层 `Box` 固定为 `22.dp`，但选中环希望显示为 `28.dp`（比色块大 3dp）。在 Compose 的固定尺寸容器中，子组件尺寸会被父容器约束，并且绘制顺序上选中环先绘制、色块后绘制，导致 `28.dp` 的白色圆环被后续 `22.dp` 色块遮挡或压缩，用户看不到选中颜色标识。

```kotlin
// 问题代码
Box(
    Modifier.size(22.dp).scale(s)
        .then(if (selected) Modifier.padding(0.dp) else Modifier),
    contentAlignment = Alignment.Center,
) {
    if (selected) Box(Modifier.size(28.dp).border(2.dp, Color.White, CircleShape))
    Box(Modifier.size(22.dp).clip(CircleShape).background(c).border(1.dp, Color.Black.copy(alpha = 0.25f), CircleShape))
}
```

**修复**：  
将外层 `Box` 扩大到 `28.dp`，选中环改用 `fillMaxSize()` 填满外层，色块仍然保持 `22.dp`。这样白色圆环可以露出 3dp 的边缘，且不再被色块绘制覆盖。

```kotlin
// 修复代码
// The ring sits 3dp outside the swatch, so the box is 28dp:
// inside a 22dp one it was squeezed under the fill.
Box(
    Modifier.size(28.dp).scale(s),
    contentAlignment = Alignment.Center,
) {
    if (selected) Box(Modifier.fillMaxSize().border(2.dp, Color.White, CircleShape))
    Box(Modifier.size(22.dp).clip(CircleShape).background(c).border(1.dp, Color.Black.copy(alpha = 0.25f), CircleShape))
}
```

### 问题 3：`ALMA_DEV_ANNOTATE` 未接入 ChatView 开发入口

**文件**：`android-native/app/src/main/java/me/yetone/alma/chat/ChatView.kt`

**问题**：  
`ChatView` 的 `LaunchedEffect(Unit)` 原先只解析 `ALMA_DEV_SCREEN` 环境变量，并且只处理 `models`、`workspace`、`lightbox` 三种值。即使系统已有 `DevFlags.annotate` 标志，也没有默认分支或独立入口去打开标注编辑器。这导致设置 `ALMA_DEV_ANNOTATE` 时无法像 iOS 的对应开发流程那样直接进入图片标注场景，影响开发调试和截图任务。

```kotlin
// 问题代码
when (DevFlags.env("ALMA_DEV_SCREEN")) {
    "models" -> showModelPicker = true
    "workspace" -> showWorkspace = true
    "lightbox" -> repeat(40) {
        val url = model.messages.flatMap { it.parts }
            .firstOrNull { it.kind == PartKind.File && (it.mediaType ?: "").startsWith("image/") }?.url
        val image = url?.let { me.yetone.alma.support.ImageCache.image(it, app.api) }
        if (url != null && image != null) {
            lightbox.show(image, url)
            return@LaunchedEffect
        }
        delay(250)
    }
}
```

**修复**：  
在没有显式 `ALMA_DEV_SCREEN` 时，如果 `DevFlags.annotate` 为真，则将屏幕解析为 `"annotate"`；在 `"annotate"` 场景下，传入 `annotating = true` 打开标注编辑器，从而与 iOS 开发入口行为对齐。

```kotlin
// 修复代码
val screen = DevFlags.env("ALMA_DEV_SCREEN") ?: if (DevFlags.annotate) "annotate" else null
when (screen) {
    "models" -> showModelPicker = true
    "workspace" -> showWorkspace = true
    "lightbox", "annotate" -> repeat(40) {
        val url = model.messages.flatMap { it.parts }
            .firstOrNull { it.kind == PartKind.File && (it.mediaType ?: "").startsWith("image/") }?.url
        val image = url?.let { me.yetone.alma.support.ImageCache.image(it, app.api) }
        if (url != null && image != null) {
            lightbox.show(image, url, annotating = screen == "annotate")
            return@LaunchedEffect
        }
        delay(250)
    }
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `9b0d237a` | 修复标注调色板选中颜色环显示：外层 Box 扩大至 28dp，选中环填充外层；`ALMA_DEV_ANNOTATE` 打开标注编辑器，行为对齐 iOS |
| `4e1663b9` | 将 Android 标注 Draw 工具图标从 Lucide `LineSquiggle` 替换为手写实现的 iOS `scribble` 字形 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **调色板选中状态不可见** | 中 | 用户在调色板中无法清楚看到当前选中的颜色，尤其相邻颜色接近时容易误选 |
| **图标识别不一致** | 低 | Draw 工具图标与 iOS 版本明显不同，用户跨端使用时产生识别成本 |
| **开发/截图流程中断** | 低 | 使用 `ALMA_DEV_ANNOTATE` 的开发者和自动化任务无法直接进入标注编辑器 |
| **数据/安全性** | 无 | 本次问题不涉及数据丢失、泄漏或安全问题 |

## 经验教训

### 1. 跨平台图标对齐不能只依赖符号名映射

同一语义名称在不同图标集之间可能存在显著视觉差异。Lucide 的 `LineSquiggle` 与 SF Symbols 的 `scribe` 虽然都可对应“涂鸦”，但图形结构完全不同。直接按名称映射会导致视觉不一致。

**行动项**：对所有 Android 端使用 Lucide 符号映射到 iOS SF Symbol 的位置进行视觉抽查，建立“符号名称 → 视觉截图”对照表，而不只是名称列表。

### 2. Compose 固定尺寸容器中的子组件必须受约束

Compose 中，父容器固定尺寸会约束子组件测量。若子组件需要比父容器更大，必须扩大父容器尺寸；否则子组件会被强制压缩，或由于绘制顺序被后续组件覆盖。

**行动项**：在 UI 代码评审中，重点检查固定 `size()` 的 `Box`/`Row` 内部是否存在大于父容器的子组件，以及装饰性边框是否预留外部空间。

### 3. 开发者开关应统一入口，避免标志散落

`DevFlags.annotate` 已经存在，但 `ChatView` 的开发入口只解析 `ALMA_DEV_SCREEN`，没有查看 `DevFlags.annotate`。开发者标志如果没有统一的消费入口，新标志很容易被遗漏。

**行动项**：将开发环境标志的解析集中到一个统一模块或 `when` 入口，让 UI 层不必自行拼接多个 `DevFlags` 判断，减少“标志存在但未生效”的问题。

## 预防措施

### 短期

- [ ] 对 Android 标注工具的调色板选中环、Draw 工具图标进行截图对比 iOS，确认视觉一致。
- [ ] 检查 `Sym.kt` 中其他直接映射到 Lucide 的 SF Symbol 名称，评估是否存在类似视觉不匹配。
- [ ] 验证 `ALMA_DEV_ANNOTATE` 在不设置 `ALMA_DEV_SCREEN` 时能打开标注编辑器，并进入 `annotating` 状态。
- [ ] 为调色板选中态、图标映射添加简单的 UI 测试或手动验收清单。

### 长期

- [ ] 建立跨平台图标资产一致性机制：要么统一图标集，要么为不一致的 SF Symbol 提供自定义 Android 矢量实现。
- [ ] 将开发者环境标志解析集中到统一模块，避免在多个 UI 文件中手动解析。
- [ ] 增加 Android 端标注工具的视觉回归测试和 iOS 截图比对机制，防止后续迭代再次引入不对齐问题。

## 相关文档

- `android-native/app/src/main/java/me/yetone/alma/design/ScribbleSymbol.kt` - 新增 iOS 风格 `scribble` 手写字形，供 Draw 工具使用
- `android-native/app/src/main/java/me/yetone/alma/design/Sym.kt` - 符号名到 Android `ImageVector` 的映射注册处
- `android-native/app/src/main/java/me/yetone/alma/chat/ChatView.kt` - 聊天视图开发环境入口及 `lightbox`/`annotate` 展示逻辑
- `android-native/app/src/main/java/me/yetone/alma/chat/ImageAnnotateView.kt` - 标注编辑器调色板 UI，选中颜色环布局所在文件