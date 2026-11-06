# Postmortem: Herdr 卡片文件夹名称显示修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-342 |
| **严重级别** | P3 - 一般（视觉/信息展示问题） |
| **影响范围** | iOS/Android 原生端查看 Herdr 个人卡片的用户；小屏设备、长工作区名与开启辅助功能/大字体时影响更明显 |
| **发生时间** | 2026-11-07 01:10 ~ 01:14 (+0800) |
| **持续时间** | 约 4 分钟（修复提交窗口；缺陷本身为既有展示问题） |
| **修复 Commits** | 2 个 |

## 事故描述

Herdr 卡片的工作区磁贴在展示当前工作目录时，使用了被中间截断的路径字符串，例如 `~/workspa…rojects/alma`。该路径显示在工作区名 "alma" 下方，与该名称重复，没有提供额外信息；当工作区名称与实际文件夹名不一致时，用户无法从磁贴中直接看出文件夹名。同时，磁贴所在行强制将两个磁贴并排并通过单行截断显示，长名称在窄屏、大字体或可访问性设置下被砍断或挤压。

iOS 修复提交 `fec83ff4` 将语义逻辑抽成 `folder(cwd:workspace:)`，并引入自适应布局 `TileRow`，使磁贴在“两列等宽仍能完整显示”时并排，否则自动堆叠。Android 提交 `45bdec31` 以同样的方式移植修复，并为双端补充了对应测试。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-07 01:10 | fix(ios): Herdr 卡片工作区磁贴显示文件夹名而非截断路径 | `fec83ff4` |
| 2026-11-07 01:14 | fix(android): 移植 iOS 修复，实现相同展示与布局逻辑 | `45bdec31` |

## 根因分析

### 问题 1: Workspace 磁贴使用截断后的 cwd 路径，缺少语义信息

**文件**: `ios-native/Alma/Personal/PersonalHerdrCard.swift`, `android-native/app/src/main/java/me/yetone/alma/personal/PersonalHerdrCard.kt`

**问题**：Workspace 磁贴的详情在 iOS/Android 上直接使用 `pane?.shortCwd`。`shortCwd` 返回中间截断的路径字符串，如 `~/workspa…rojects/alma`。当工作区名称正好是路径的最后一个组成部分时，该详情只是重复并破坏了工作区名；当工作区名称与文件夹名不同时，用户依然无法得到直接的文件夹名，因为看到的仍是截断的完整路径。

```swift
// 问题代码（iOS）
HStack(alignment: .top, spacing: 8) {
    tile("Workspace", made.workspace, detail: pane?.shortCwd)
    // ...
}

if let detail {
    Text(detail)
        .font(.system(size: 12))
        .foregroundStyle(Theme.Personal.muted)
        .lineLimit(1)
        .truncationMode(.middle)
}
```

```kotlin
// 问题代码（Android）
Row(Modifier.height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
    Tile("Workspace", made.workspace, detail = pane?.shortCwd)
    // ...
}

detail?.let { T(it, sysFont(12), Theme.Personal.muted, maxLines = 1, overflow = TextOverflow.MiddleEllipsis) }
```

**修复**：新增 `folder(cwd:workspace:)` 静态函数，返回语义明确的文件夹名：去掉尾部分隔符；将用户主目录统一为 `~`；将根目录统一为 `/`；当文件夹名与工作区名大小写不敏感相同时返回 `nil`（避免重复显示）。视图层改为展示该返回值，不再展示截断路径。

```swift
// 修复代码（iOS）
static func folder(cwd: String?, workspace: String) -> String? {
    guard var cwd, !cwd.isEmpty else { return nil }
    while cwd.count > 1, cwd.hasSuffix("/") { cwd.removeLast() }
    let home = cwd == "~" || cwd.wholeMatch(of: /\/(Users|home)\/[^\/]+/) != nil
    let name = cwd == "/" ? "/" : home ? "~" : (cwd as NSString).lastPathComponent
    return name.caseInsensitiveCompare(workspace) == .orderedSame ? nil : name
}

let workspace = tile(
    "Workspace",
    made.workspace,
    detail: HerdrChatMade.folder(cwd: pane?.cwd, workspace: made.workspace)
)

Label(detail, systemImage: "folder")
    .labelStyle(FolderLabel())
    .lineLimit(2)
```

```kotlin
// 修复代码（Android）
fun folder(cwd: String?, workspace: String): String? {
    var c = cwd?.takeIf { it.isNotEmpty() } ?: return null
    while (c.length > 1 && c.endsWith("/")) c = c.dropLast(1)
    val home = c == "~" || Regex("/(Users|home)/[^/]+").matches(c)
    val name = if (c == "/") "/" else if (home) "~" else c.substringAfterLast('/')
    return if (name.equals(workspace, ignoreCase = true)) null else name
}

Tile("Workspace", made.workspace, detail = HerdrChatMade.folder(pane?.cwd, made.workspace))

detail?.let {
    Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        Sym("folder", 10.dp, Theme.Personal.muted, Modifier.padding(top = 1.dp))
        T(it, sysFont(12), Theme.Personal.muted, maxLines = 2)
    }
}
```

### 问题 2: 等宽并排布局强制单行截断，没有堆叠回退

**文件**: `ios-native/Alma/Personal/PersonalHerdrCard.swift`, `android-native/app/src/main/java/me/yetone/alma/personal/PersonalHerdrCard.kt`

**问题**：旧布局使用 `HStack`/`Row` 将 Workspace 和 Status 两个磁贴并排放置，磁贴内部的值与详情文本被限制为单行，并在文本溢出时使用中间截断。对于长工作区名、长文件夹名或大字体，布局不会自动切换为上下堆叠，导致信息被裁掉或挤压。

```swift
// 问题代码（iOS）
Text(value)
    .font(.system(size: 15, weight: .semibold))
    .foregroundStyle(Theme.Personal.ink)
    .lineLimit(1)
```

```kotlin
// 问题代码（Android）
T(value, sysFont(15, FontWeight.SemiBold), Theme.Personal.ink, maxLines = 1)
```

**修复**：引入自定义布局 `TileRow`。它先计算“两列等宽时每个磁贴是否放得下自身固有宽度”；如果可以，则保持两列并排；否则改为上下堆叠。同时将 headline 从 3 行降为 2 行，值从 1 行放宽为 2 行，详情从单行中间截断改为带文件夹图标的两行文本，不再截断。

```swift
// 修复代码（iOS）
private struct TileRow: Layout {
    var spacing: CGFloat = 8

    private func column(_ width: CGFloat?, _ subviews: Subviews) -> CGFloat? {
        guard let width, !subviews.isEmpty else { return nil }
        let col = (width - spacing * CGFloat(subviews.count - 1)) / CGFloat(subviews.count)
        return subviews.allSatisfy { $0.sizeThatFits(.unspecified).width <= col + 0.5 } ? col : nil
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? subviews.map { $0.sizeThatFits(.unspecified).width }.reduce(0, +) + spacing * CGFloat(max(subviews.count - 1, 0))
        if let col = column(width, subviews) {
            return CGSize(width: width, height: subviews.map { $0.sizeThatFits(ProposedViewSize(width: col, height: nil)).height }.max() ?? 0)
        }
        let heights = subviews.map { $0.sizeThatFits(ProposedViewSize(width: width, height: nil)).height }
        return CGSize(width: width, height: heights.reduce(0, +) + spacing * CGFloat(max(subviews.count - 1, 0)))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        if let col = column(bounds.width, subviews) {
            for (i, v) in subviews.enumerated() {
                v.place(at: CGPoint(x: bounds.minX + CGFloat(i) * (col + spacing), y: bounds.minY), proposal: ProposedViewSize(width: col, height: bounds.height))
            }
            return
        }
        var y = bounds.minY
        for v in subviews {
            let h = v.sizeThatFits(ProposedViewSize(width: bounds.width, height: nil)).height
            v.place(at: CGPoint(x: bounds.minX, y: y), proposal: ProposedViewSize(width: bounds.width, height: h))
            y += h + spacing
        }
    }
}
```

```kotlin
// 修复代码（Android）
@Composable
private fun TileRow(content: @Composable () -> Unit) {
    Layout(content) { measurables, constraints ->
        val gap = 8.dp.roundToPx()
        val width = constraints.maxWidth
        val n = measurables.size.coerceAtLeast(1)
        val col = (width - gap * (n - 1)) / n
        if (measurables.all { it.maxIntrinsicWidth(Constraints.Infinity) <= col }) {
            val h = measurables.maxOf { it.maxIntrinsicHeight(col) }
            val placeables = measurables.map { it.measure(Constraints.fixed(col, h)) }
            layout(width, h) { placeables.forEachIndexed { i, p -> p.place(i * (col + gap), 0) } }
        } else {
            val placeables = measurables.map { it.measure(Constraints.fixed(width, it.maxIntrinsicHeight(width))) }
            layout(width, placeables.sumOf { it.height } + gap * (placeables.size - 1)) {
                var y = 0
                placeables.forEach { it.place(0, y); y += it.height + gap }
            }
        }
    }
}
```

### 问题 3: 缺少文件夹语义与多尺寸布局的自动化覆盖

**文件**: `ios-native/AlmaTests/HerdrCardFolderTests.swift`, `android-native/app/src/test/java/me/yetone/alma/personal/HerdrCardFolderTest.kt`

**问题**：修复前没有覆盖 `folder(cwd:workspace:)` 这类语义函数的测试，也没有小屏、大字体、深浅色外观的视觉回归测试，导致该展示问题在双端长期存在。

**修复**：提交新增了 `HerdrCardFolderTests.swift` 和 `HerdrCardFolderTest.kt`，验证：

- 工作区名与文件夹名相同时返回 `nil`
- 路径含尾部 `/` 时仍能正确比较
- `nil`/空路径返回 `nil`
- 工作区名与文件夹名不同时返回文件夹名
- 主目录路径返回 `~`，根目录返回 `/`

iOS 侧还新增了 `testCardsReadWholeOnNarrowAndLargeText` 截图测试，覆盖 320/375/393 宽度、深色/浅色外观和默认/辅助功能 1 号字体，确保证卡在极端条件下可读。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `fec83ff4` | fix(ios): 新增 `folder(cwd:workspace:)`，替换 `shortCwd`，加入 `TileRow` 与 `FolderLabel`，补充 `HerdrCardFolderTests` |
| `45bdec31` | fix(android): 移植相同修复，新增 `folder` 与 `TileRow`，替换 `MiddleEllipsis`，补充 `HerdrCardFolderTest` |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **信息缺失** | 中 | 当工作区名与实际文件夹名不一致时，用户无法从 Workspace 磁贴直接获取文件夹名 |
| **可读性下降** | 中 | `~/workspa…rojects/alma` 等中截断路径把单词从中间砍断，增加阅读负担 |
| **信息冗余** | 低 | 工作区名已是文件夹名时，详情仍显示被截断的完整路径，无附加价值 |
| **布局问题** | 中 | 窄屏、大字体或长名称下，并排磁贴无法自动堆叠，文本被截断或挤压 |
| **可访问性** | 低-中 | 单行截断文本在大字体下可读性差，影响辅助功能用户体验 |

## 经验教训

### 1. 展示层不应消费“已经截断”的字符串

`shortCwd` 把“展示成什么样子”的决策提前到了数据提供方。Workspace 磁贴需要的是“这个聊天实际在哪个文件夹工作”的语义答案，而不是一个被中间截断的路径。新增的 `folder(cwd:workspace:)` 将数据语义与展示样式分离，视图层再负责字体、图标、行数和折行。

**行动项**: 审查所有 `short*`、`truncated*` 一类辅助属性；如果它们被用于信息展示而非简单的像素保护，改为语义清晰的领域方法。

### 2. 名称、路径类文本应默认折行而非截断

工作区名、文件夹名、路径、标题都是用户需要完整读取的关键信息。旧代码的 `lineLimit(1)`/`maxLines=1` 加上 `MiddleEllipsis` 直接破坏了这些信息。新实现将值、详情放宽到两行，并通过 `TileRow` 在不合适并排时自动堆叠，保证文本完整。

**行动项**: 在 UI 规范中明确：路径、名称、项目名等文本最多两行且默认折行；禁止在没有完整语义说明的情况下对这类文本使用中间截断。

### 3. 同一视觉缺陷要在双端同步修复，并补齐对等测试

本次 iOS 先修，Android 紧随移植，但两侧现在都有相同的文件夹语义函数、自适应布局和单元测试，iOS 还额外有截图测试。跨平台 UI 缺陷不能只修一端。

**行动项**: 对涉及 iOS/Android 双端展示的缺陷，PR 模板应要求列出双端实现策略和测试覆盖；若逻辑可以共享，优先抽象为跨平台模块。

## 预防措施

### 短期

- [ ] 审查双端 Herdr 卡片是否还有其他 `MiddleEllipsis`、`maxLines=1`、`lineLimit(1)` 误用。
- [ ] 将 `HerdrCardFolderTests.swift` 与 `HerdrCardFolderTest.kt` 纳入 CI，防止 `folder` 逻辑回归。
- [ ] 将 iOS 截图测试覆盖的 320/375/393 宽度、深浅色、动态字体组合纳入常规 UI 回归用例。

### 长期

- [ ] 将 `folder(cwd:workspace:)` 逻辑抽取到共享模块或跨平台库，减少 Swift/Kotlin 双端漂移。
- [ ] 建立组件库自适应布局规范，推广 `TileRow` 这类“先尝试并排、放不下则堆叠”的布局模式。
- [ ] 引入关键卡片的跨平台视觉回归测试，覆盖动态字体与辅助功能场景。

## 相关文档

- `ios-native/Alma/Personal/PersonalHerdrCard.swift` - 新增 `folder(cwd:workspace:)`、`TileRow`、`FolderLabel`，替换 `shortCwd`
- `ios-native/AlmaTests/HerdrCardFolderTests.swift` - 文件夹语义测试与多尺寸/深色外观截图测试
- `android-native/app/src/main/java/me/yetone/alma/personal/PersonalHerdrCard.kt` - Android 端 `folder`、`TileRow` 与文件夹图标显示
- `android-native/app/src/test/java/me/yetone/alma/personal/HerdrCardFolderTest.kt` - Android 端文件夹语义测试