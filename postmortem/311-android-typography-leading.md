# Postmortem: Android 字体与文本换行对齐 iOS

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-311 |
| **严重级别** | P3 - 低 (视觉/排版一致性问题) |
| **影响范围** | Android 原生客户端所有使用 `IosFont` 文本样式的界面，包括聊天转录、Markdown 渲染、设置页、终端字体选择器、Composer 输入框、搜索框、弹窗输入框等 |
| **发生时间** | 2026-11-03 04:52 ~ 2026-11-03 14:44 (CST) |
| **持续时间** | 约 9 小时 52 分钟（修复过程） |
| **修复 Commits** | 4 个 |

## 事故描述

Android 客户端在移植 iOS 视觉规范时，文本排版与 iOS 存在系统性偏差。主要表现为：

- **多行文本行距错误**：`IosFont` 中的 `body`、`footnote`、`subheadline` 等样式只使用了字体自身高度（约 1.193em），未采用 iOS Dynamic Type 的 leading。17pt 正文在 iOS 上换行后每行 22pt，而 Android 上约为 20.28pt，逐行累积后高度明显偏矮。
- **换行位置不一致**：iOS TextKit 允许在 "magpie-releases" 这类单词中的连字符后断行，而 Android 默认断行器不会在此处断行，导致同一段文本在两端换行位置不同。
- **内置 Inter 字体垂直度量错误**：打包的 Inter 使用原始垂直度量（ascender 1984），而 iOS 使用的 SF Pro 度量是 ascender 1950 / descender -494，导致 Android 每行行高更高、基线偏低，整个聊天转录逐行漂移。
- **部分精确间距失效**：在字体度量变化后，文件行、section 页脚、终端字体行等手测间距未同步更新；13pt 字距修正也因先前的过度修正导致 footer 换行数量与 iOS 不符。

这是一个视觉一致性问题，不影响数据安全、用户隐私或核心业务逻辑，但对 Android 端 UI 与 iOS 的像素级对齐和阅读体验造成了可感知的偏差。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-03 04:52 | 引入 Dynamic Type leading，使多行文本按 iOS 样式换行；同时新增 `.natural` 给输入框使用 | `8e41fea5` |
| 2026-11-03 05:05 | 修正输入框也应使用文本样式 leading，删除 `.natural`；增加 `ALMA_DEV_COMPOSER_TEXT` 测试钩子 | `0b975907` |
| 2026-11-03 13:32 | 回调 13pt 字距修正值，修复终端字体行距 | `05a64e76` |
| 2026-11-03 14:44 | 更换 Inter 字体垂直度量为 SF 度量，加入 iOS 风格连字符断行，修正 footer 与文件行间距 | `db728acf` |

## 根因分析

### 问题 1: IosFont 文本样式未按 iOS Dynamic Type leading 换行

**文件**: `android-native/app/src/main/java/me/yetone/alma/design/Type.kt`

**相关 Commits**: `8e41fea5`, `0b975907`

**问题**：`IosFont` 所有样式原来都通过 `sysFont()` 创建，而 `sysFont()` 的 `lineHeight` 被设置为字体自身线条高度（约 `fontSize * 1.193`）。SwiftUI 的 `Font.body`、`.footnote` 等不仅有字号，还带有 Apple 的 Dynamic Type 行距表；例如 17pt body 的 leading 是 22pt，13pt footnote 的 leading 是 18pt。Android 侧缺少这段 leading，导致多行文本的行距和最终高度与 iOS 不一致。

```kotlin
// 问题代码：所有样式只使用 sysFont，lineHeight 为字体自身高度
object IosFont {
    val largeTitle = sysFont(34)
    val title = sysFont(28)
    val title2 = sysFont(22)
    val title3 = sysFont(20)
    val headline = sysFont(17, FontWeight.SemiBold)
    val body = sysFont(17)
    val callout = sysFont(16)
    val subheadline = sysFont(15)
    val footnote = sysFont(13)
    val caption = sysFont(12)
    val caption2 = sysFont(11)
}
```

**修复**：新增 `textStyle(size, leading)`，为每个 `IosFont` 样式设置 iOS 对应的 leading；同时使用 `LineHeightStyle.Alignment.Center` 和 `Trim.Both`，使单行高度保持字体高度，多行则按 leading 步进。

```kotlin
// 修复代码：按 Apple Dynamic Type 表设置 leading
private fun textStyle(size: Int, leading: Int, weight: FontWeight = FontWeight.Normal) =
    sysFont(size, weight).copy(
        lineHeight = maxOf(leading.toFloat(), leading(size)).sp,
        lineHeightStyle = LineHeightStyle(LineHeightStyle.Alignment.Center, LineHeightStyle.Trim.Both),
    )

object IosFont {
    val largeTitle = textStyle(34, 41)
    val title = textStyle(28, 34)
    val title2 = textStyle(22, 28)
    val title3 = textStyle(20, 25)
    val headline = textStyle(17, 22, FontWeight.SemiBold)
    val body = textStyle(17, 22)
    val callout = textStyle(16, 21)
    val subheadline = textStyle(15, 20)
    val footnote = textStyle(13, 18)
    val caption = textStyle(12, 16)
    val caption2 = textStyle(11, 13)
}
```

### 问题 2: 文本输入框曾错误使用 `.natural` 行距

**文件**: `android-native/app/src/main/java/me/yetone/alma/design/Type.kt` 及多个 `BasicTextField` 调用处

**相关 Commits**: `8e41fea5`（引入错误假设），`0b975907`（修正）

**问题**：在 `8e41fea5` 中，为了让文本输入框（`BasicTextField`）不受 leading 影响，额外定义了 `.natural`，表示“字体自身行高，无 text-style leading”，并将聊天 Composer、搜索框、弹窗输入框、终端输入行等多处 `BasicTextField` 改为 `IosFont.body.natural`。但这不符合 iOS 的 `UITextView`/`UITextField` 行为：文本输入框换行时也应使用文本样式的 leading。该中间态会造成输入框多行高度偏小，与静态文本又出现新的不对齐。

```kotlin
// 问题代码：0b975907 之前，BasicTextField 使用 natural
val style = IosFont.body.natural.copy(color = Theme.Text.primary)
```

**修复**：`0b975907` 删除了 `.natural` 扩展，所有 `BasicTextField` 恢复使用 `IosFont.*` 的默认 leading。

```kotlin
// 修复代码：输入框与文本样式使用同一 leading
val style = IosFont.body.copy(color = Theme.Text.primary)
```

同时删除了 `Type.kt` 中的：

```kotlin
// 错误假设：输入框应使用字体自身行高
/** The font's own line height, no text-style leading: text fields (UITextView). */
val TextStyle.natural get() = copy(lineHeight = (fontSize.value * 1.193f).sp, lineHeightStyle = tight)
```

### 问题 3: Android 断行规则与 TextKit 对连字符断行不一致

**文件**: `android-native/app/src/main/java/me/yetone/alma/markdown/MarkdownBlocks.kt`

**相关 Commit**: `db728acf`

**问题**：UAX #14 允许在单词内部的连字符后断行，iOS TextKit 会对 “magpie-releases” 这类文本在 `-` 后换行。Android 默认断行器只有在开启自动连字（hyphenation）时才会在连字符后断行；但开启 hyphenation 后会错误地拆分普通英文单词，而 iOS 不会。因此两端换行位置不同。

```kotlin
// 问题代码：直接追加原始文本，不处理连字符断行机会
is org.commonmark.node.Text -> append(n.literal)
```

**修复**：仅在显示层插入零宽空格（U+200B），使 Android 断行器获得与 TextKit 等价的断行机会；复制文本仍使用原始消息，不影响用户复制内容。

```kotlin
// 修复代码：在字母间连字符后插入零宽空格
is org.commonmark.node.Text -> append(breakAfterHyphens(n.literal))

/**
 * UAX #14 lets a line break after a hyphen ("magpie-" / "releases"), and
 * TextKit does; Android's line breaker only breaks there when it hyphenates,
 * and turning hyphenation on would also split plain English words, which
 * iOS never does. A zero-width space after a hyphen between letters gives
 * the same break. Display only: copying uses the message's own text.
 */
private val hyphenInWord = Regex("(?<=\\p{L})-(?=\\p{L})")
internal fun breakAfterHyphens(s: String): String =
    if ('-' in s) s.replace(hyphenInWord, "-\u200B") else s
```

### 问题 4: 内置 Inter 字体垂直度量未对齐 SF Pro

**文件**: `android-native/app/src/main/res/font/inter_*.ttf`, `android-native/app/src/main/java/me/yetone/alma/design/Type.kt`

**相关 Commit**: `db728acf`

**问题**：打包的 Inter 字体文件使用 Inter 自身的垂直度量：ascender 1984；而 iOS 使用的 SF Pro 垂直度量是 ascender 1950（hhea 与 OS/2 typo）和 descender -494。使用 Inter 自身度量时，每行布局比 SwiftUI 在 3x 缩放下一个像素更高，基线低 0.25pt，在长对话转录中逐行累积后产生明显偏差。

**修复**：替换所有 `inter_*.ttf` 字体文件为携带 SF Pro 垂直度量（ascender 1950, descender -494）的 Inter 字体，并在 `Type.kt` 中增加注释说明原因。字体替换后，Android 每行高度和基线与 iOS 对齐，后续手动间距修正才得以成立。

```kotlin
// 修复代码：字体度量说明
// The bundled Inter files carry SF Pro's vertical metrics: ascender 1950
// (hhea and OS/2 typo; Inter ships 1984), descender -494 as both. With
// Inter's own, every line laid out a pixel taller than SwiftUI's at 3x and
// its baseline 0.25pt lower, which piled up down a transcript.
val Inter = FontFamily(
    Font(R.font.inter_regular, FontWeight.Normal),
    Font(R.font.inter_italic, FontWeight.Normal, FontStyle.Italic),
    // ...
)
```

### 问题 5: 13pt 字距修正过量，导致 footer 换行位置错误

**文件**: `android-native/app/src/main/java/me/yetone/alma/design/Type.kt`

**相关 Commit**: `05a64e76`

**问题**：为了让 13pt Inter 文本总宽接近 SF Text，先前的修正将字距设为 `-0.27f / 13`。该值过强，导致 Color Scheme 页面的 footer 在 Android 上断成两行，而 iOS 上同样内容断成三行。原因是 13pt 下 Inter 与 SF Text 的宽度差异约 2%，不应使用约 3% 宽度差对应的字距。

```kotlin
// 问题代码：13pt 字距过度收紧
size == 13 -> -0.27f / 13
```

**修复**：对四个 iOS footer 线宽进行重新拟合（Settings 与 Color Scheme），最终将 13pt 字距调整为 `-0.135f / 13`，满足两个页面的 footer 都在与 iOS 相同位置断行。

```kotlin
// 修复代码：回调到拟合值，保留 iOS 断行位置
// Inter at 13 sets ~2% wider than SF Text, which moved footers' line
// breaks. Fitted to four iOS footer lines (Settings, Color Scheme):
// -0.13..-0.16pt a glyph; -0.135 keeps both footers breaking where iOS
// does (-0.12..-0.15 does). 15 and 17 measure within 1% as they are.
size == 13 -> -0.135f / 13
```

### 问题 6: 手测精确间距未随字体度量同步更新

**文件**: `android-native/app/src/main/java/me/yetone/alma/settings/SettingsView.kt`, `android-native/app/src/main/java/me/yetone/alma/artifacts/WorkspaceSheet.kt`, `android-native/app/src/main/java