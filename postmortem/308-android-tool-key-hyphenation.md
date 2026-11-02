# Postmortem: 工具键换行与连字符对齐

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-308 |
| **严重级别** | P3 - 低（视觉一致性问题） |
| **影响范围** | 所有在 Android 原生客户端查看工具详情弹窗（`ToolDetailSheet`）的用户，尤其是工具参数键为长 snake_case 字符串的场景 |
| **发生时间** | 2026-11-03 01:31 ~ 2026-11-03 01:43 (+0800) |
| **持续时间** | 约 13 分钟（首次修复到最终修复的时间窗口） |
| **修复 Commits** | 2 个 |

## 事故描述

在 Android 原生客户端的聊天消息工具详情弹层中，工具的二级输入参数键（`secondaryInputs` 的 `k`）以 snake_case 形式展示在固定宽度为 96.dp 的列中。这些工具键通常较长，例如 `run_in_background`。由于 Compose 默认将带下划线的字符串视为一个不可分割的 token，在列宽不足时，系统会在任意字符处进行“紧急换行”，导致键名从单词中间被硬截断，且不会添加连字符。

第一次修复通过在 `_` 后插入零宽空格（`\u200B`）为文本增加断行机会，同时启用 `Hyphens.Auto` 和 `LineBreak.Paragraph`，解决了“从词中直接截断”的问题。但该修复仍然没有对齐 iOS TextKit 的排版行为：iOS 会在单词内部使用连字符进行断行，将 `run_in_background` 渲染为 `run_in_back-` / `ground`，而 Android 版本仍可能只是按零宽空格生硬断开，或者无法对真正溢出的单词进行连字符断行。

第二次提交引入自定义 `ToolArgKey` 组件与 `hyphenateKey` 测量函数，使用 `TextMeasurer` 精确测量每一行宽度，并手动模拟与 iOS 一致的连字符断行逻辑。同时，第二次修复还调整了 `backdropGlass` 雾玻璃背景的 tint 值，使 Android 与 iOS 的视觉填充色一致。

该问题属于纯 UI 渲染细节，不影响工具执行、权限处理、会话数据或任何安全相关流程。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-03 01:31 | fix(android): tool-sheet keys wrap at their words, not mid-word without a hyphen | `b164ceda` |
| 2026-11-03 01:43 | fix(android): tool keys hyphenate like iOS (run_in_back-/ground); lightbox glass matches iOS's fill | `65b9df99` |

## 根因分析

### 问题 1: Compose 默认将 snake_case 字符串视为单一不可断 token

**文件**: `android-native/app/src/main/java/me/yetone/alma/chat/MessageRow.kt`

**问题**：工具键名是 `snake_case` 格式，没有空格，而下划线也不是 Compose 默认的断行机会。在固定 96.dp 宽度的列中，长键名超过可用宽度时，Compose 只能执行字符级紧急断行，导致单词中间被硬截断且没有连字符。

```kotlin
// 问题代码 - 原始实现
T(k, IosFont.caption.semibold, Sys.secondaryLabel, Modifier.width(96.dp).padding(top = 3.dp))
```

这里 `k` 是类似 `run_in_background` 的字符串，`T` 是项目中的文本组件封装。由于没有显式设置 `hyphens` 或 `lineBreak`，Compose 无法在 `_` 处或单词内部合理断行。

**修复（第一版，不完整）**：第一次提交通过在 `_` 后插入零宽空格，并启用 `Hyphens.Auto` 和 `LineBreak.Paragraph` 来缓解问题。

```kotlin
// 第一次修复代码
// iOS hyphenates a snake_case key inside its words ("run_in_back-ground");
// Android's hyphenator only sees words, so a zero-width break after each
// underscore hands it "background" on its own.
T(k.replace("_", "_\u200B"), IosFont.caption.semibold.copy(
    hyphens = androidx.compose.ui.text.style.Hyphens.Auto,
    lineBreak = androidx.compose.ui.text.style.LineBreak.Paragraph
), Sys.secondaryLabel, Modifier.width(96.dp).padding(top = 3.dp))
```

该修复提供了断行机会，但零宽空格只是“每个下划线处都能断”，断行粒度过粗，无法保证与 iOS TextKit 的单词内连字符行为一致。

### 问题 2: 零宽空格断行无法复现 iOS 的单词内连字符断行

**文件**: `android-native/app/src/main/java/me/yetone/alma/chat/MessageRow.kt`

**问题**：第一版修复后，文本仍然无法像 iOS 一样将长单词 `background` 断成 `back-` / `ground`。原因在于 Android 的 `Hyphens.Auto` 不会把带下划线的整个 token 当作可进一步连字符断开的对象；零宽空格只能提供粗粒度断点，真正溢出的单词段仍无法被正确拆分。

**修复**：第二次提交移除了第一版的内联零宽空格方案，改为调用自定义 `ToolArgKey(k)` 组件：

```kotlin
// 修复代码 - 替换为自定义组件
ToolArgKey(k)
```

`ToolArgKey` 使用 `TextMeasurer` 精确测量文本宽度，并在需要时调用 `hyphenateKey` 进行手动断行：

```kotlin
/** A tool-argument key in its 96pt column. iOS (TextKit) hyphenates a
 *  snake_case key inside its words ("run_in_back-" / "ground"); Android's
 *  hyphenator won't look inside a token with underscores, so the key is laid
 *  out here: whole `word_` pieces fill a line, and the piece that overflows
 *  is handed to the hyphenator alone to find where it may be split. */
@Composable
private fun ToolArgKey(key: String) {
    val style = IosFont.caption.semibold
    val measurer = androidx.compose.ui.text.rememberTextMeasurer()
    val maxPx = with(androidx.compose.ui.platform.LocalDensity.current) { 96.dp.roundToPx() }
    val text = remember(key, maxPx, style) { hyphenateKey(key, style, maxPx, measurer) }
    T(text, style, Sys.secondaryLabel, Modifier.width(96.dp).padding(top = 3.dp))
}
```

核心断行逻辑先按 `_` 将字符串拆成 `word_` 片段，然后逐片填行；当某个片段溢出时，单独对该片段使用 `Hyphens.Auto` 与 `Hyphens.None` 两种测量结果进行对比，确认这是真正的连字符断点，而不是过窄行高导致的字符级回退断行：

```kotlin
private fun hyphenateKey(key: String, style: androidx.compose.ui.text.TextStyle, maxPx: Int, m: androidx.compose.ui.text.TextMeasurer): String {
    fun w(s: String) = if (s.isEmpty()) 0 else m.measure(s, style, maxLines = 1, softWrap = false).size.width
    if (w(key) <= maxPx) return key
    val hyphenated = style.copy(hyphens = androidx.compose.ui.text.style.Hyphens.Auto)
    val plain = style.copy(hyphens = androidx.compose.ui.text.style.Hyphens.None)
    val lines = mutableListOf<String>()
    var cur = ""
    var pieces = Regex("[^_]+_*|_+").findAll(key).map { it.value }.toMutableList()
    while (pieces.isNotEmpty()) {
        val p = pieces.removeAt(0)
        if (w(cur + p) <= maxPx) { cur += p; continue }
        val word = p.trimEnd('_')
        val room = maxPx - w(cur)
        if (word.length >= 5 && room > 0) {
            val c = androidx.compose.ui.unit.Constraints(maxWidth = room)
            val h = m.measure(word, hyphenated, constraints = c)
            val split = h.getLineEnd(0)
            // A real hyphenation point, not the character break a too-narrow
            // line falls back to, and at least two letters on each side.
            if (h.lineCount > 1 && split in 2..word.length - 2 && split != m.measure(word, plain, constraints = c).getLineEnd(0)) {
                lines += cur + word.substring(0, split) + "-"
                cur = ""
                pieces.add(0, p.substring(split))
                continue
            }
        }
        if (cur.isNotEmpty()) { lines += cur; cur = ""; pieces.add(0, p) } else { lines += p }
    }
    if (cur.isNotEmpty()) lines += cur
    return lines.joinToString("\n")
}
```

这段实现等价于把整行填满，直到某个 `word_` 片段溢出，再把该片段单独交给连字符引擎处理，从而得到与 iOS 一致的 `run_in_back-` / `ground` 效果。

### 问题 3: 光箱雾玻璃背景填充值与 iOS 不一致

**文件**: `android-native/app/src/main/java/me/yetone/alma/design/Motion.kt`

**问题**：`backdropGlass` 使用 `HazeTint(Color.White.copy(alpha = 0.1f))`，在黑色背景上产生的灰阶值约为 `(25,25,25)`。而 iOS 光箱在黑色背景上的视觉填充色目标值是 `(19,19,19)`。两者存在明显视觉差异。

```kotlin
// 问题代码
backgroundColor = Color.Black,
// 0.06 read ~240 over a white page against iOS's ~250.
tints = listOf(HazeTint(Color.White.copy(alpha = 0.1f))),
```

**修复**：将 alpha 调整为 `0.075f`，使 Android 在黑色背景上的白色叠加结果接近 iOS 的 `(19,19,19)`：

```kotlin
// 修复代码
backgroundColor = Color.Black,
// The lightbox's chrome over its black ground: iOS reads (19,19,19).
tints = listOf(HazeTint(Color.White.copy(alpha = 0.075f))),
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b164ceda` | fix(android): tool-sheet keys wrap at their words, not mid-word without a hyphen |
| `65b9df99` | fix(android): tool keys hyphenate like iOS (run_in_back-/ground); lightbox glass matches iOS's fill |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **工具键可读性** | 低 | 长 snake_case 工具键在 Android 端从单词中间硬截断，缺少连字符，用户不易阅读 |
| **跨平台视觉一致性** | 低 | Android 与 iOS 对相同工具键的换行位置不一致，影响体验统一性 |
| **光箱玻璃背景** | 低 | Android 雾玻璃背景填充色偏亮，与 iOS 设计系统存在可感知差异 |
| **功能影响** | 无 | 不影响工具调用、权限处理、会话数据或任何业务逻辑 |

## 经验教训

### 1. 跨平台文本排版必须基于实际测量，而不是依赖零宽字符修补

第一次修复使用 `_` 后插入零宽空格，虽然解决了“单词中间硬截断”的紧急问题，但没有真正对齐 iOS 的排版行为。文本断行和连字符涉及测量、字体、语言和平台差异，不能靠简单字符串替换完成。

**行动项**: 在 Android 与 iOS 之间建立固定宽度文本排版对比的视觉回归测试，覆盖长 snake_case 键等典型场景。

### 2. 自定义排版逻辑必须显式处理边界条件

`hyphenateKey` 中的边界检查非常重要：区分 `Hyphens.Auto` 的真实连字符断点和 `Hyphens.None` 的字符级回退断点，限制单词长度和断点位置，避免在过窄空间内产生奇怪的断行结果。

**行动项**: 为 `hyphenateKey` 增加单元测试，覆盖短单词、长单词、连续下划线、首尾下划线、不同字体缩放等边界场景。

### 3. 设计系统值应由单一事实来源管理

`HazeTint` 的 alpha 值最初写在代码注释中，值与注释之间存在漂移风险。`0.1f` 与 iOS 目标值不一致，说明视觉常量的维护缺乏统一来源。

**行动项**: 将 `backdropGlass` 等视觉 tint 值集中到设计 token 或配置文件中，并记录目标平台对应的精确值。

## 预防措施

### 短期

- [ ] 为 `hyphenateKey` 添加单元测试，覆盖长 snake_case 键、连续下划线、短词、过窄空间等场景
- [ ] 将 Android 与 iOS 的 `ToolDetailSheet` 截图加入视觉回归测试基线
- [ ] 审查 `Motion.kt` 中其他与 iOS 对齐的视觉常量，确认是否存在类似偏差

### 长期

- [ ] 建立跨端设计 token 单源管理，自动生成 Android Compose 与 iOS 样式常量
- [ ] 将 `ToolArgKey` 提炼为通用连字符文本组件，供其他固定宽度列或跨平台文案场景复用
- [ ] 沉淀 Compose 与 iOS TextKit 在断行、连字符、字体渲染方面的差异文档，降低后续跨端视觉修复成本

## 相关文档

- `android-native/app/src/main/java/me/yetone/alma/chat/MessageRow.kt` - 工具详情弹窗、`ToolArgKey`、`hyphenateKey` 断行与连字符逻辑
- `android-native/app/src/main/java/me/yetone/alma/design/Motion.kt` - `backdropGlass` HazeStyle 雾玻璃背景 tint
- Commit `b164ceda` - 第一次修复：零宽空格断行与 `Hyphens.Auto`
- Commit `65b9df99` - 最终修复：自定义连字符断行与光箱玻璃填充色对齐