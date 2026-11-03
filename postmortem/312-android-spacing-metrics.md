# Postmortem: Android 间距与行高对齐 iOS

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-312 |
| **严重级别** | P3 - 一般 (视觉一致性问题) |
| **影响范围** | Android 原生客户端中 Agents 首页、工作区文件行、Settings、Threads 列表、Chat Composer、顶部工具栏等界面 |
| **发生时间** | 2026-11-03 05:53 ~ 2026-11-03 13:53 (CST) |
| **持续时间** | 约 8 小时 |
| **修复 Commits** | 8 个 |

## 事故描述

Android 原生客户端在复刻 iOS 26 界面时，多个页面的间距、行高、图标尺寸和文本排版与 iOS 等尺寸截图存在系统性偏差。该问题不属于功能性故障，未造成崩溃、数据丢失或安全问题，但在视觉还原层面表现为：

1. **Agents 首页间距偏差**：`Needs You` header 位置和卡片底部留白与 iOS 相差 1pt 左右。
2. **布局边距未适配设备宽度**：Agents 首页在 402pt 宽设备上使用了 Plus/Max 的 20pt 边距，而 UIKit 在 414pt 以下使用 16pt。
3. **Workspace 文件行高偏差**：文件行实际高度为 52.33pt，而 iOS 为 52.0pt；文件夹 glyph 绘制偏大。
4. **Settings 页面漂移**：多个 Section 间距误差累积，到 Terminal Font 页面时整体位置已漂移约 8.7pt；`Add a Device` 列表行的 icon/title 排列未按 iOS 的 leading icon column 布局。
5. **中文字体回退导致行高不一致**：中文标题的聊天行比英文标题高约 1.7pt，行高随文字脚本变化。
6. **顶部工具栏与输入区未对齐**：`display`、`gearshape` 等 SF Symbols 的矢量或尺寸不准确；导航胶囊宽度、send 按钮安全间距与 iOS 不同，导致输入区文字换行位置不吻合。

该问题由一批视觉对齐修复 Commit 解决，修复方式主要是将估算常量替换为基于 iOS 26 等尺寸截图实测的数值，并通过文本 pitch、tracking、非对称 padding 等手段消除 Android 平台差异。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-03 05:53 | 修复 Terminal Font、Color Scheme 子页面起始位置偏高，并补充 dev hooks | `c90dcec1` |
| 2026-11-03 06:26 | 对齐顶部工具栏、composer、send 按钮与 SF 符号尺寸 | `7e8ccc5a` |
| 2026-11-03 06:33 | 对齐 Settings Appearance 行高与 Agents 行高 | `652d0ee7` |
| 2026-11-03 06:46 | 修复 chat/agent 行高受脚本字体回退影响的问题 | `47f1f283` |
| 2026-11-03 07:10 | 对齐 Settings Section 间距，修复页面累计漂移 | `e8e8b419` |
| 2026-11-03 12:49 | 修复 Settings 列表 label 与 13pt footnote 宽度 | `06a35d99` |
| 2026-11-03 13:11 | 修复 Agents 首页边距适配与 Workspace 文件行高 | `7cef2e19` |
| 2026-11-03 13:53 | 对齐 Needs You header 上下间距 | `f5f62e9b` |

## 根因分析

### 核心问题：UI 常量与文本度量未以 iOS 等尺寸实测值为基准

Android 端大量使用人工估算的 `dp` 常量来复刻 iOS 布局，这些常量在开发时未与 iOS 26 等尺寸截图进行统一 overlay 验证。与此同时，Android 的文本布局会受字体回退、字体实际 metrics、dp 到物理像素取整等影响，导致即使字号正确，最终行高、字宽和间距仍会与 iOS 不同。

### 问题 1: Agents 首页 header 与 Settings Section 间距使用近似常量

**文件**: `AgentsHomeView.kt`、`design/Ios.kt`、`settings/SettingsView.kt`

**问题**：`HomeHeaderTop`、`HomeHeaderBottom` 以及 `IosSection` 的底部 spacer 均为估计值，与 iOS 实测值相差 1~2pt。由于 Settings 页面有多个 Section，这些误差会逐级累积，最终到 Terminal Font 页面产生 8.7pt 的整体漂移。

```kotlin
// 问题代码
private val HomeHeaderTop = 8.dp
private val HomeHeaderBottom = 24.dp

Spacer(Modifier.height(if (footer != null) 7.5.dp else 20.dp))

.padding(top = 11.dp + 54.dp + 8.dp).iosBottomSafeArea(),
```

**修复**：直接采用 iOS 26 截图实测值，并将相关常量标注出处。

```kotlin
// 修复代码
// Measured against iOS 26 shots: "Needs You" sits 7pt under the list's top
// inset and its cards end 25pt above the first section's header.
private val HomeHeaderTop = 7.dp
private val HomeHeaderBottom = 25.dp

// Measured in Settings: card to card is 58pt across a header on iOS 26.
Spacer(Modifier.height(if (footer != null) 7.5.dp else 18.2.dp))

.padding(top = 11.dp + 54.dp + 5.7.dp).iosBottomSafeArea(),
```

### 问题 2: Agents 首页横向边距固定 20dp，Workspace 行高未按物理像素取整

**文件**: `android-native/app/src/main/java/me/yetone/alma/agents/AgentsHomeView.kt`、`android-native/app/src/main/java/me/yetone/alma/artifacts/WorkspaceSheet.kt`

**问题**：
- `HomeMargin` 固定为 `20.dp`，但 UIKit 在设备宽度低于 414pt 时使用 16pt 的 layout margin。
- Workspace 文件行与变更行两侧各 `6.5.dp` 的 padding，在 3x 屏上取整后总高度为 157px；iOS 实际为 156px。
- 文件夹 glyph 使用 `12.dp`，但由于 SF Symbol 实际 ink 宽度和 Compose 绘制差异，视觉上偏大约 8%。

```kotlin
// 问题代码
private val HomeMargin = 20.dp

Row(
    Modifier.fillMaxWidth().padding(vertical = 6.5.dp),
    ...
)

Sym(kind.symbol, 12.dp, if (folder) Theme.accent else Sys.secondaryLabel)
```

**修复**：
- 将 `HomeMargin` 改为基于屏幕宽度的 `@Composable` 值。
- Workspace 行使用非对称 padding，使总高度精确落在 156px。
- 文件夹 glyph 尺寸调整为 `11.1dp`，更接近 SF 12pt semibold 的实际 ink 宽度。

```kotlin
// 修复代码
private val HomeMargin: androidx.compose.ui.unit.Dp
    @Composable get() = if (
        androidx.compose.ui.platform.LocalConfiguration.current.screenWidthDp >= 414
    ) 20.dp else 16.dp

// iOS pitches these rows 52.0pt (156px at 3x). Each padding rounds to
// whole pixels: 6.5 a side made 157, 6.35 a side 155; one of each, 156.
Row(
    Modifier.fillMaxWidth().padding(top = 6.35.dp, bottom = 6.5.dp),
    ...
)

// SF's 12pt semibold folder inks 13pt wide; Sym at 12 drew 14.
Sym(kind.symbol, 11.1.dp, if (folder) Theme.accent else Sys.secondaryLabel)
```

### 问题 3: Settings 列表 Label 未实现 iOS leading icon column，13pt 文本字宽未校准

**文件**: `design/Ios.kt`、`design/Type.kt`、`settings/SettingsView.kt`

**问题**：
- `IosLabel` 默认使用 `Arrangement.spacedBy(8.dp)`，但 iOS 的 `Label` 在 List row 中会把 icon 放在一个 leading column 中，title 位于行的文本 inset 上。
- Inter 在 13pt 时比 SF Text 宽约 3%，导致 Settings footer 在 Android 上的换行位置和 iOS 不一致。

```kotlin
// 问题代码
fun IosLabel(
    text: String,
    symbol: String,
    style: TextStyle = IosFont.body,
    color: Color = Color.Unspecified
) {
    Row(verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Sym(symbol, style, color)
        T(text, style, color, maxLines = 1)
    }
}

size == 13 -> -0.08f / 13
```

```kotlin
// 问题代码
IosLabel("Add a Device", "plus", IosFont.body, Theme.Text.primary)
```

**修复**：
- 为 `IosLabel` 增加 `listRow` 模式，按 iOS 的 leading column 布局 icon 和 title。
- 将 13pt 文本的 tracking 调整为 `-0.27f / 13`，补偿 Inter 比 SF Text 宽出的部分。
- `Add a Device` 行启用 `listRow = true`。

```kotlin
// 修复代码
fun IosLabel(
    text: String,
    symbol: String,
    style: TextStyle = IosFont.body,
    color: Color = Color.Unspecified,
    listRow: Boolean = false
) {
    if (listRow) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.width(23.6.dp).height(20.dp),
                contentAlignment = Alignment.Center) {
                Sym(symbol, 20.6.dp, color,
                    Modifier.wrapContentSize(unbounded = true))
            }
            Spacer(Modifier.width(17.1.dp))
            T(text, style, color, maxLines = 1)
        }
        return
    }
    Row(verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Sym(symbol, style, color)
        T(text, style, color, maxLines = 1)
    }
}

size == 13 -> -0.27f / 13
```

```kotlin
// 修复代码
IosLabel("Add a Device", "plus", IosFont.body,
    Theme.Text.primary, listRow = true)
```

### 问题 4: Chat 与 Agents 行高受字体回退影响，未固定为 SF 行框

**文件**: `AgentsHomeView.kt`、`ThreadsView.kt`

**问题**：Compose 中 trimmed 的单行 `Text` 会采用实际回退字体的行高。当中文标题触发 fallback 字体时，行高会比英文标题高约 1.7pt，导致同一列表中不同脚本的行高不一致。

```kotlin
// 问题代码
T(tab.displayName, IosFont.body, Theme.Text.primary,
    Modifier.weight(1f, fill = false), maxLines = 1)

T(tabSubtitle(tab, lead, panes.size), IosFont.footnote,
    Sys.secondaryLabel, maxLines = 1)

Column(Modifier.fillMaxWidth().padding(vertical = 2.dp),
    verticalArrangement = Arrangement.spacedBy(3.dp)) {
    ...
    T(thread.displayTitle, IosFont.body.medium,
        Theme.Text.primary, maxLines = 1)
}
```

**修复**：显式 `pitch` 行高为 SF 的自有行高 `1.193em`，确保每一行无论使用拉丁字符还是中文都保持相同的 line box；同时微调内边距和列间距。

```kotlin
// 修复代码
T(tab.displayName,
    IosFont.body.pitch((17 * 1.193f).sp),
    Theme.Text.primary, Modifier.weight(1f, fill = false), maxLines = 1)

T(tabSubtitle(tab, lead, panes.size),
    IosFont.footnote.pitch((13 * 1.193f).sp),
    Sys.secondaryLabel, maxLines = 1)

private val RowTitle = IosFont.body.medium.pitch((17 * 1.193f).sp)
private val RowSubtitle = IosFont.subheadline.pitch((15 * 1.193f).sp)

Column(Modifier.fillMaxWidth()
    .padding(top = 3.1.dp, bottom = 1.4.dp),
    verticalArrangement = Arrangement.spacedBy(2.5.dp)) {
    ...
    T(thread.displayTitle, RowTitle, Theme.Text.primary, maxLines = 1)
}
```

### 问题 5: Settings Appearance 行与 Agents 行高度拆分不精确

**文件**: `SettingsView.kt`、`AgentsHomeView.kt`

**问题**：Settings 的 Appearance 行原先使用 `vertical = 10.dp`，Agents 行原先使用 `vertical = 15.dp`，两者均未按照 iOS 等尺寸截图的行高和内边距拆分，导致行高