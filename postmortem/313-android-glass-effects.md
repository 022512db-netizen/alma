# Postmortem: Android 玻璃效果对齐 iOS

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-313 |
| **严重级别** | P3 - 轻微（视觉一致性与体验问题） |
| **影响范围** | Android 原生客户端中使用玻璃效果的界面：聊天栏、Recents 工具条、Agents 返回按钮、子代理托盘、聊天作曲器等 |
| **发生时间** | 2026-11-03 06:53 ~ 2026-11-03 11:31 |
| **持续时间** | 约 4 小时 37 分钟 |
| **修复 Commits** | 4 个 |

## 事故描述

Android 原生端的玻璃效果在多个场景下未正确对齐 iOS 26 的视觉规范，导致用户看到与 iOS 明显不一致的界面表现。具体问题包括：

1. **浅色玻璃过重**：浅色模式下的玻璃模糊半径和着色不透明度远高于 iOS，滚动到界面边缘下方的内容几乎被完全抹掉，用户无法像 iOS 那样隐约看到下层文字。
2. **阴影参数错误**：浅色玻璃阴影过窄、过于紧贴，呈现为“紧致光晕”；阴影还被绘制在形状内部，污染了半透明填充色。Recents 工具条背景还会遮住搜索栏阴影，形成硬边界。
3. **导航栈玻璃状态串扰**：所有 NavStack 页面共享同一个 `HazeState`，导致聊天页作曲器的玻璃会错误模糊到下层的 Recents 列表，模糊的会话行会从 + 按钮附近透出。
4. **聊天栏硬边位置错误**：聊天栏的硬边剪切位置和洗涤透明度与 iOS 实测值不一致，浅色工具栏玻璃也不是 iOS 上应有的纯白效果。

该事故为 P3 级别，不涉及数据丢失或安全问题，但会影响 Android 用户对应用品质的感知，并造成与 iOS 的明显视觉差异。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-03 06:53 | fix(android): light glass lets the page through as iOS 26's does | `091c64b5` |
| 2026-11-03 07:52 | fix(android): light glass casts iOS 26's wide, low shadow | `4ca022f6` |
| 2026-11-03 07:58 | fix(android): a pushed page's glass blurs only that page | `78891dc7` |
| 2026-11-03 11:31 | fix(android): chat bar's hard edge sits where iOS's does and hides what scrolls under it | `01e2a215` |

## 根因分析

### 问题 1: 浅色玻璃模糊半径与着色不透明度照搬深色模式，未对齐 iOS 26

**文件**: `android-native/app/src/main/java/me/yetone/alma/design/Motion.kt`

**Commit**: `091c64b5`

**问题**：

浅色玻璃使用了与深色模式相同的 22dp 模糊半径，并配合 0.74 的高不透明度着色。这导致滚动到聊天栏、子代理托盘或作曲器下方的文字被完全模糊掉。而 iOS 26 的浅色玻璃几乎不模糊，滚动到下方的内容仍然可以辨认，黑色文字笔画约显示为 219，底层约显示为 250。根因是开发阶段用深色模式参数直接套用于浅色模式，未根据 iOS 实测值区分处理。

```kotlin
// 问题代码
tints = listOf(HazeTint(tint ?: base.copy(alpha = if (dark) (if (toolbar) 0.82f else 0.62f) else 0.74f))),
blurRadius = 22.dp,
```

**修复**：

浅色玻璃的模糊半径降为 3dp，着色不透明度降为 0.55；深色玻璃保持 22dp 和原有不透明度不变。

```kotlin
// 修复代码
tints = listOf(HazeTint(tint ?: base.copy(alpha = if (dark) (if (toolbar) 0.82f else 0.62f) else 0.55f))),
// Light glass on iOS 26 barely blurs: text scrolled under the
// working bar still reads, its strokes at ~219 over a ~250 pane.
blurRadius = if (dark) 22.dp else 3.dp,
```

---

### 问题 2: 浅色玻璃阴影参数偏差大，且阴影绘制在形状内部

**文件**: `android-native/app/src/main/java/me/yetone/alma/design/Motion.kt`, `android-native/app/src/main/java/me/yetone/alma/threads/ThreadsView.kt`

**Commit**: `4ca022f6`

**问题**：

iOS 26 的浅色玻璃阴影是宽而低的：约 12% 黑色、sigma 约 19pt、下移约 12pt。Android 之前使用 5.5% 黑色、sigma 7，视觉上表现为紧致光晕。此外，阴影绘制时没有限制在形状外部，导致阴影被画进半透明玻璃内部，Agents 芯片填充从 iOS 的 253 被压到 247。Recents 工具条还绘制了页面背景，切断了搜索栏阴影，形成硬线。

```kotlin
// 问题代码
val clipped = this.softShadow(shape, if (dark) 0f else 0.055f).clip(shape)
```

```kotlin
// 问题代码
drawContext.canvas.nativeCanvas.drawPath(path.asAndroidPath(), paint)
```

```kotlin
// 问题代码：ThreadsView 中 Recents 工具条绘制了页面背景
modifier = if (sidebar) Modifier else Modifier.background(Theme.Surface.background),
```

**修复**：

阴影参数调整为 iOS 实测值：非深色模式 alpha 0.095、半径 37dp、下移 12dp。37dp 是因为 Skia 的 sigma 约等于 0.577 × radius。绘制阴影时先 `clipOutPath`，确保阴影只出现在形状外部。Recents 工具条移除页面背景填充，避免遮挡搜索栏阴影。

```kotlin
// 修复代码
val clipped = this.softShadow(shape, if (dark) 0f else 0.095f, 37.dp, 12.dp).clip(shape)
```

```kotlin
// 修复代码
val canvas = drawContext.canvas.nativeCanvas
canvas.save()
canvas.clipOutPath(path.asAndroidPath())
canvas.drawPath(path.asAndroidPath(), paint)
canvas.restore()
```

```kotlin
// 修复代码：ThreadsView 中 Recents 工具条不再绘制页面背景
// Clear: nothing scrolls under it (search is pinned below), and a
// page fill cut the search field's shadow off in a hard line.
```

---

### 问题 3: NavStack 所有页面共享同一个 HazeState，导致跨层模糊错误

**文件**: `android-native/app/src/main/java/me/yetone/alma/design/NavStack.kt`

**Commit**: `78891dc7`

**问题**：

NavStack 中的所有页面共享同一个 `HazeState`。因此，当聊天页被推入栈顶时，聊天作曲器的玻璃会采样并模糊到下层 Recents 列表的内容，模糊的会话行会从 + 按钮附近透出。根因是状态作用域错误：玻璃效果的状态没有按导航层级隔离，导致图层之间相互污染。

```kotlin
// 问题代码
if (id == null) root() else page(id)
```

**修复**：

为每个 NavStack 层创建独立的 `HazeState`，并通过 `CompositionLocalProvider` 注入。如果外层 `outerHaze` 为 null，则保持 null，以维持某些 sheet 关闭玻璃效果的行为。

```kotlin
// 修复代码
val outerHaze = LocalHaze.current
CompositionLocalProvider(LocalNav provides path) {
    // ...
    if (outerHaze == null) {
        if (id == null) root() else page(id)
    } else {
        val own = remember { dev.chrisbanes.haze.HazeState() }
        CompositionLocalProvider(LocalHaze provides own) {
            if (id == null) root() else page(id)
        }
    }
}
```

---

### 问题 4: 聊天栏硬边位置与洗涤透明度错误，浅色工具栏玻璃非纯白

**文件**: `android-native/app/src/main/java/me/yetone/alma/design/Ios.kt`, `android-native/app/src/main/java/me/yetone/alma/design/Motion.kt`

**Commit**: `01e2a215`

**问题**：

聊天栏硬边剪切位置之前设置为 `barPx - 4.4.dp`，但 iOS 实测值应为 `barPx + 5.dp`，即从按钮中心向下 32pt、在 54pt 栏底下方 5pt 处剪切。洗涤透明度之前根据 Android API 级别和是否有 Haze 来决定，而非根据 iOS 实际表现。这导致滚动内容的可见程度以及剪切位置都与 iOS 不一致。此外，浅色工具栏玻璃的着色不透明度 0.55 会让下方的洗涤层透出，iOS 上工具栏玻璃应为纯白。

```kotlin
// 问题代码：Ios.kt
val cut = barPx - with(d) { 4.4.dp.toPx() }
val wash = if (android.os.Build.VERSION.SDK_INT >= 31 && LocalHaze.current != null) 0.68f else 0.94f
```

```kotlin
// 问题代码：Motion.kt
tints = listOf(HazeTint(tint ?: base.copy(alpha = if (dark) (if (toolbar) 0.82f else 0.62f) else 0.55f))),
```

**修复**：

硬边剪切位置改为 `barPx + 5.dp`。洗涤透明度改为基于模式：深色 0.93、浅色 0.97。浅色工具栏玻璃的着色不透明度提升为 0.95，以隐藏其下方酒吧的滚动边缘洗涤层，使其读取为纯白。

```kotlin
// 修复代码：Ios.kt
val cut = barPx + with(d) { 5.dp.toPx() }
val wash = if (LocalDark.current) 0.93f else 0.97f
```

```kotlin
// 修复代码：Motion.kt
tints = listOf(HazeTint(tint ?: base.copy(alpha = if (dark) (if (toolbar) 0.82f else 0.62f) else if (toolbar) 0.95f else 0.55f))),
```

---

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `091c64b5` | fix(android): light glass lets the page through as iOS 26's does |
| `4ca022f6` | fix(android): light glass casts iOS 26's wide, low shadow |
| `78891dc7` | fix(android): a pushed page's glass blurs only that page |
| `01e2a215` | fix(android): chat bar's hard edge sits where iOS's does and hides what scrolls under it |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **浅色玻璃通透性失效** | 中 | 聊天栏、子代理托盘、作曲器下方滚动内容被完全模糊，用户无法预览边缘外内容 |
| **阴影效果不正确** | 低 | 阴影呈紧致光晕而非 iOS 的宽大低投影；半透明玻璃填充被阴影污染；搜索栏阴影被硬线截断 |
| **页面间视觉串扰** | 中 | 聊天页玻璃错误模糊到下层的 Recents 列表，模糊的会话行在 + 按钮附近透出 |
| **聊天栏边界不一致** | 低 | 硬边剪切位置错误，滚动内容在错误位置被隐藏；浅色工具栏玻璃非纯白 |

## 经验教训

### 1. 视觉参数必须基于 iOS 实测值，而非估算或复用其他模式参数

浅色玻璃模糊、阴影和聊天栏硬边等参数最初使用了估算值，或直接复用深色模式参数。iOS 26 的视觉效果需要通过模拟器或真机实际测量。例如，浅色玻璃模糊半径应为 3dp 而不是 22dp；聊天栏硬边应为 `barPx + 5.dp` 而不是 `barPx - 4.4.dp`。

**行动项**：建立 iOS 视觉测量规范，所有平台对齐参数必须来源于实测并记录测量条件。

### 2. 导航栈图层必须有独立的状态作用域

NavStack 中共享 `HazeState` 导致页面间玻璃效果相互污染。凡是与图层相关的状态，都应通过 `CompositionLocalProvider` 为每个图层注入独立状态。

**行动项**：审查所有 navigation stack 中共享的 `CompositionLocal` 状态，确认是否需要按层隔离。

### 3. 图形绘制必须正确处理裁剪范围

阴影绘制最初直接画出整个路径，没有排除形状内部，导致半透明玻璃填充被污染。使用 `clipOutPath` 可以确保阴影只位于形状外部。

**行动项**：为所有图形绘制辅助函数（如 `softShadow`）增加内部/外部绘制范围的单元测试。

### 4. 浅色模式和深色模式必须分开设计

浅色玻璃的视觉表现与深色模式差异很大：浅色玻璃几乎不模糊、着色更轻、阴影更明显。不能简单复用深色模式参数。

**行动项**：在代码审查中，要求所有视觉参数明确区分浅色/深色模式，并注明来源。

## 预防措施

### 短期

- [ ] 增加 Android 与 iOS 玻璃效果的截图对比测试
- [ ] 为 NavStack 每个图层创建独立 `HazeState` 的机制增加测试
- [ ] 验证 `softShadow` 在形状内部不绘制阴影
- [ ] 手工检查所有使用 `floatingChrome` 的页面：聊天栏、Recents 工具条、Agents 返回按钮、子代理托盘、聊天作曲器
- [ ] 在浅色和深色模式下分别验证滚动内容是否按 iOS 规范可见或隐藏

### 长期

- [ ] 建立 iOS 视觉测量 token 库，将模糊半径、着色不透明度、阴影参数、硬边剪切位置等集中管理
- [ ] 将玻璃效果参数从硬编码值迁移为设计系统 token
- [ ] 引入自动化视觉回归测试，覆盖多主题、多页面、滚动边缘和导航栈推入/弹出场景
- [ ] 文档化 NavStack 的状态隔离模式，避免后续页面再次共享 `HazeState`

## 相关文档

- `android-native/app/src/main/java/me/yetone/alma/design/Ios.kt` - 聊天栏 NavBar 硬边剪切与洗涤逻辑
- `android-native/app/src/main/java/me/yetone/alma/design/Motion.kt` - 玻璃效果修饰符 `floatingChrome` 与柔和阴影 `softShadow` 参数
- `android-native/app/src/main/java/me/yetone/alma/design/NavStack.kt` - 导航栈各层 `HazeState` 隔离
- `android-native/app/src/main/java/me/yetone/alma/threads/ThreadsView.kt` - Recents 工具条背景，避免遮挡搜索栏阴影