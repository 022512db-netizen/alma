# Postmortem: Android 菜单与弹窗对齐 iOS

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-310 |
| **严重级别** | P2 - 中等 (视觉/交互一致性问题) |
| **影响范围** | Android 端所有使用菜单、上下文菜单、确认弹窗与新会话的用户 |
| **发生时间** | 2026-11-03 09:08 ~ 2026-11-03 10:52 |
| **持续时间** | 约 1 小时 44 分钟 |
| **修复 Commits** | 10 个 |

## 事故描述

Android 端在 iOS 26 对齐检查中被发现大量菜单与弹窗行为偏离 iOS 规范，涉及 20 个文件。问题集中在以下几个方面：

1. **菜单锚定偏移错误**：多处 `IosMenu` 调用使用了硬编码的 `DpOffset`（如 44dp、48dp、50dp、52dp），导致菜单悬浮在触发按钮之外，而不是像 iOS 26 那样从按钮"长出来"并覆盖按钮本身。
2. **上下文菜单架构错误**：长按消息时，预览内容会被强制居中到屏幕中央，并伴随 0.35 的深色遮罩，而不是像 iOS 的 `.contextMenu { } preview: { }` 那样在消息原位上方升起预览、菜单居中置于其下。
3. **确认弹窗缺少 iOS 26 造型要素**：确认对话框缺少 popover 的尾巴（tail）、发丝级描边（hairline rim）与正确的深色玻璃（glass）质感。
4. **图标语义错误**：`square.stack` 被错误映射到 Layers 图标、`sparkle` 使用空心描边而非实心四角星、菜单中的 Control Computer 使用带层级填充的 Display 而非单色轮廓版。
5. **向上展开菜单排序错误**：节段式菜单（sectioned menu）在向上展开时被整体逆序，导致 Model/Effort 顺序颠倒。
6. **New Chat 功能缺失**：新会话无法以"无项目"（No project）身份创建，会被电脑端默认项目自动认领。

该问题属于视觉/交互一致性与部分功能缺陷，无数据丢失或安全风险，故定级 P2。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-03 09:08 | fix(android): menus open where iOS opens them; New Chat can start outside any project | `168e33d9` |
| 2026-11-03 09:40 | fix(android): agent rows and space chips open iOS context menus; SF bell glyphs | `65be8fad` |
| 2026-11-03 09:56 | fix(android): a message's menu previews it in place, as iOS does | `99732778` |
| 2026-11-03 10:08 | fix(android): the Agents toolbar menus grow out of their buttons, as iOS does | `58fde134` |
| 2026-11-03 10:15 | fix(android): a pane's More menu covers its button in the text colour, as iOS | `4d589cb1` |
| 2026-11-03 10:23 | fix(android): title menus open over the title, as iOS does | `e79de269` |
| 2026-11-03 10:27 | fix(android): sheet toolbar menus open over their button, as iOS 26 | `c0082255` |
| 2026-11-03 10:32 | fix(android): agent model menu opens over its button, sections in order | `5b4371fe` |
| 2026-11-03 10:35 | fix(android): screen width and display menus open over their buttons | `c410303f` |
| 2026-11-03 10:52 | fix(android): confirmation popovers get iOS 26's tail, rim and glass | `8712b5a0` |

## 根因分析

### 问题 1: 菜单使用硬编码偏移导致与按钮脱节

**文件**: `AgentPaneView.kt`, `AgentsHomeView.kt`, `AgentFilesSheet.kt`, `WorkspaceSheet.kt`, `NewProjectSheet.kt`, `ScreenLiveView.kt`, `AgentScreen.kt`, `ComposerView.kt`

**问题**：初始开发时，开发者用经验值把菜单摆放在按钮"下方约 44-52dp 处"。但 iOS 26 的菜单是**从按钮长出并覆盖按钮本身**（top/bottom level 对齐），而非挂在按钮外。这导致所有工具栏菜单、标题菜单、sheet 菜单看起来都与按钮脱节。

**问题代码**（`WorkspaceSheet.kt`）：
```kotlin
offset = DpOffset(0.dp, 50.dp),
```

**修复代码**：
```kotlin
// iOS 26 grows a bar button's menu over the button.
```

**另一处**（`AgentPaneView.kt`）：
```kotlin
// 问题代码
offset = DpOffset(0.dp, 48.dp),
offset = DpOffset(0.dp, (-44).dp),

// 修复代码
offset = DpOffset(0.dp, 0.dp),
// Over the button, as iOS opens it.
```

### 问题 2: IosMenu 对节段式菜单做了错误的逆序处理

**文件**: `design/Ios.kt`

**问题**：`IosMenu` 为向上展开的菜单统一执行 `items.asReversed()`。这对普通菜单正确（靠近按钮的行应是第一项），但对带 header 的节段式菜单（如 brain 菜单的 Model / Effort 两节）整体逆序会让节段顺序颠倒。iOS 26 对节段式菜单保持节段内部顺序，仅将整个节段块向上对齐。

**问题代码**：
```kotlin
// `.automatic` menu order does: measured on the composer's "+", the first
// item ("Photos & Videos") is the row nearest the button, at the bottom.
val upward = alignment == Alignment.BottomStart || alignment == Alignment.BottomEnd || alignment == Alignment.BottomCenter
val ordered = if (upward) items.asReversed() else items
```

**修复代码**：
```kotlin
// Sectioned menus keep their order (measured: the brain menu's Model
// section stays on top, Effort under it, though it opens upward).
val ordered = if (upward && items.none { it.header }) items.asReversed() else items
```

### 问题 3: 消息上下文菜单使用居中 Dialog，未实现 iOS 的原地预览

**文件**: `chat/MessageRow.kt`, `agents/AgentChatItems.kt`, `design/Ios.kt`

**问题**：`MessageContextMenu` 使用一个 `DialogProperties(usePlatformDefaultWidth = false)` 的全屏 Dialog，用 `contentAlignment = Alignment.Center` 把"预览 + 菜单"固定在屏幕中心，并用 0.35 的黑色遮罩压暗整页。iOS 26 的 `.contextMenu` 是：预览在原消息位置上方原地升起（自带 16pt 上浮），菜单居中置于预览下方，页面仅轻微变暗。

**问题代码**：
```kotlin
internal fun MessageContextMenu(items: List<MenuItem>, alignEnd: Boolean, onDismiss: () -> Unit, preview: @Composable () -> Unit) {
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        var shown by remember { mutableStateOf(false) }
        LaunchedEffect(Unit) { shown = true }
        val dim by animateFloatAsState(if (shown) 0.35f else 0f, tween(200), label = "menu-dim")
        Box(
            Modifier.fillMaxSize()
                .background(Color.Black.copy(alpha = dim))
                .clickable(remember { MutableInteractionSource() }, null) { onDismiss() },
            contentAlignment = Alignment.Center,
        ) {
```

**修复代码**：
```kotlin
internal fun MessageContextMenu(items: List<MenuItem>, alignEnd: Boolean, anchor: ContextMenuAnchor, onDismiss: () -> Unit, preview: @Composable () -> Unit) {
    // iOS `.contextMenu { } preview: { }` on a message: the preview stands
    // over the message, its text where the message's was (the preview's
    // 16pt padding above it), the menu centred under it.
    IosContextMenu(
        true, onDismiss, items, anchor,
        previewBackground = Color.Transparent, previewShape = RoundedCornerShape(18.dp),
        menuCentered = true, ownSize = true, previewEnd = alignEnd, previewTop = if (alignEnd) 0.dp else (-16).dp,
        preview = preview,
    )
}
```

### 问题 4: 确认弹窗缺少 iOS 26 的 popover 尾巴、描边与玻璃质感

**文件**: `design/Ios.kt`, `settings/SettingsView.kt`, `settings/VoiceInputSettings.kt`

**问题**：`IosConfirmationDialog` 使用简单圆角矩形，缺少 iOS 26 popover 的三个关键视觉要素：卡片底部中央的尾巴、深色玻璃上的发丝级高光描边、更深的深色玻璃色值（旧值 `0xFF2C2C2E` 明显偏灰偏亮）。

**问题代码**：
```kotlin
.shadow(30.dp, RoundedCornerShape(32.dp), ambientColor = Color.Black.copy(alpha = 0.2f))
.clip(RoundedCornerShape(32.dp))
.background(if (dark) Color(0xFF2C2C2E).copy(alpha = 0.97f) else Color(0xFFF7F7F7).copy(alpha = 0.97f))
```

**修复代码**：
```kotlin
.shadow(30.dp, shape, ambientColor = Color.Black.copy(alpha = 0.2f))
.clip(shape)
.background(if (dark) Color(0xFF181C1D) else Color(0xFFF7F7F7).copy(alpha = 0.97f))
.border(1.dp, if (dark) Color.White.copy(alpha = 0.15f) else Color.Black.copy(alpha = 0.06f), shape)
```

同时新增了 popover 尾巴形状：
```kotlin
/** How far a popover's tail reaches below its card. */
private val PopoverTail = 13.dp

/** A 32pt-cornered card with iOS 26's popover tail under its centre:
 *  29pt across where it leaves the card, eased shoulders, a rounded tip. */
private val PopoverTailShape = object : androidx.compose.ui.graphics.Shape {
    override fun createOutline(
        size: Size,
        layoutDirection: androidx.compose.ui.unit.LayoutDirection,
        density: androidx.compose.ui.unit.Density,
    ) = androidx.compose.ui.graphics.Outline.Generic(Path().apply { tailPath(size, density.density) })
}
```

### 问题 5: MenuRow 尺寸、内衬与图标颜色未对齐 iOS 26 测量值

**文件**: `design/Ios.kt`

**问题**：菜单行采用 44dp 高度、18dp 水平内衬、30dp 图标槽宽，而 iOS 26 实测为 42pt 行高、图标居中于 35pt 处、标题起始于 60pt 处。图标颜色逻辑也错误：破坏性菜单项的 glyph 应该保持应用强调色，仅标题变红，旧实现把 glyph 也染成了红色。

**问题代码**：
```kotlin
private fun MenuRow(item: MenuItem, color: Color, bold: Boolean = false, trailing: String? = null, onClick: () -> Unit) {
    val iconColor = if (item.enabled && !item.destructive && !item.checked && color == Sys.label) Theme.accent else color
    Row(
        Modifier.fillMaxWidth().heightIn(min = 44.dp)
            .pressableRow(item.enabled) { onClick() }
            .padding(horizontal = 18.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.width(30.dp)) {
            when {
                item.checked -> Sym("checkmark", 15.dp, color)
                item.symbol != null -> Sym(item.symbol, 16.dp, color)
                item.icon != null -> item.icon.invoke(color)
            }
        }
```

**修复代码**：
```kotlin
private fun MenuRow(item: MenuItem, color: Color, bold: Boolean = false, leading: Boolean = true, trailing: String? = null, onClick: () -> Unit) {
    // Measured on iOS 26 (composer "+"): 42pt rows, the symbol centred 35pt
    // in from the panel's edge in the app's tint, the title at 60pt.
    // iOS 26 keeps the tint on a destructive item's glyph: only its title turns red.
    val iconColor = if (item.enabled && !item.checked && (color == Sys.label || item.destructive)) (LocalMenuTint.current ?: Theme.accent) else color
    Row(
        Modifier.fillMaxWidth().heightIn(min = 42.dp)
            .pressableRow(item.enabled) { onClick() }
            .padding(start = if (leading) 0.dp else 20.dp, end = 18.dp, top = 9.dp, bottom = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (leading) Box(Modifier.width(60.dp)) {
            Box(Modifier.padding(start = 23.dp).width(24.dp), contentAlignment = Alignment.Center) {
                when {
                    item.checked -> Sym("checkmark", 15.dp, color)
                    item.symbol != null -> Sym(item.symbol, 16.dp, iconColor)
                    item.icon != null -> item.icon.invoke(iconColor)
                }
            }
        }
```

### 问题 6: SF Symbol 图标映射语义错误

**文件**: `design/Sym.kt`, `design/SymIcons.kt`

**问题**：多个 SF Symbol 名称被映射到语义不符的向量：
- `square.stack` 被映射到 Layers（`square.stack.3d.up` 的图标），应使用 SF 的 `square.stack`（圆角矩形 + 两个短边堆叠）。
- `sparkle`（单数）使用了 Lucide 风格的空心四角星路径，而非 SF 的实心四角星。
- 菜单中的 `display` 应使用单色轮廓版（`display.menu`），因为菜单行只渲染单色符号，不渲染分层填充。
- 缺少 `bell` / `bell.slash` 图标。

**问题代码**：
```kotlin
"square.stack", "square.stack.3d.up" -> SymIcons.Layers
```

**修复代码**：
```kotlin
"square.stack" -> SymIcons.SquareStack
"square.stack.3d.up" -> SymIcons.Layers
```

同时新增 SF 实心四角星与单色 Display：
```kotlin
/** SF `sparkle`: one solid four-point star, its sides drawn in. */
val Sparkle: ImageVector by lazy { icon("sparkle") { f("M12 1.8Q13.3 10.7 22.2 12Q13.3 13.3 12 22.2Q10.7 13.3 1.8 12Q10.7 10.7 12 1.8Z") } }

/** SF `display` as a menu row draws it: monochrome, the screen left empty. */
val DisplayOutline: ImageVector by lazy {
    icon("DisplayOutline") {
        s("M2.95 3.45L21.05 3.45A2 2 0 0 1 23.05 5.45L23.05 15.55A2 2 0 0 1 21.05 17.55L2.95 17.55A2 2 0 0 1 0.95 15.55L0.95 5.45A2 2 0 0 1 2.95 3.45Z")
        f("M10.2 18.3L13.8 18.3L13.8 20.6L14.6 21.1L14.6 21.9L9.4 21.9L9.4 21.1L10.2 20.6Z")
    }
}
```

### 问题 7: New Chat 无法以"无项目"身份创建会话

**文件**: `app/AppModel.kt`, `chat/ThreadModel.kt`, `chat/ChatView.kt`, `threads/ThreadsView.kt`, `networking/AlmaApi.kt`

**问题**：`newDraftThread` / `createThread` 缺少 `noProject` 参数。当用户从"无项目"入口新建会话时，电脑端会自动把会话归入默认项目，这是功能缺失而非单纯视觉问题。同时，旧版电脑端不支持 `noProject`，需要通过 `updateThread` 回退纠正。

**问题代码**：
```kotlin
fun newDraftThread(workspaceId: String? = null): String {
    val id = "draft-${UUID.randomUUID().toString().uppercase()}"
    threadModels[id] = ThreadModel.draft(id, workspaceId, this)
    return id
}
```

**修复代码**：
```kotlin
/** `noProject`: a chat in the "No project" group, which the computer's
 *  default project must not claim. */
fun newDraftThread(workspaceId: String? = null, noProject: Boolean = false): String {
    val id = "draft-${UUID.randomUUID().toString().uppercase()}"
    threadModels[id] = ThreadModel.draft(id, workspaceId, this, noProject)
    return id
}

suspend fun createThread(title: String, workspaceId: String? = null, noProject: Boolean = false): ChatThread {
    val api = api ?: throw RelayError.NotConnected()
    var t = api.createThread(title, selectedModel, reasoningEffort, workspaceId, noProject)
    // A computer from before `noProject` still files the chat under its
    // default project: take it back out. Not fatal: the row exists, and
    // a retry would make a second one.
    if (noProject && workspaceId == null && t.workspaceId != null &&
        runCatching { api.updateThread(t.id, JsonValue.Obj(mapOf("workspaceId" to JsonValue.Null, "skipUpdatedAt" to JsonValue.Bool(true)))) }.isSuccess
    ) t = t.copy(workspaceId = null)
    upsert(t)
    return t
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `168e33d9` | 菜单锚定重写（向上展开逆序/覆盖按钮）、MenuRow 尺寸对齐、New Chat 支持 noProject |
| `65be8fad` | agent 行与 space chip 改用 IosContextMenu 原地预览、SF bell/bell.slash 图标 |
| `99732778` | 消息上下文菜单原位预览，彻底废弃居中 Dialog 实现 |
| `58fde134` | Agents 工具栏菜单覆盖胶囊按钮、移除 Sort 子菜单副标题、sparkle/square.stack 图标纠正 |
| `4d589cb1` | More 菜单覆盖按钮并带 tint、Control Computer 使用 display.menu 单色图标 |
| `5b4371fe` | 节段式菜单向上展开保持顺序、agent model 菜单覆盖 brain 按钮 |
| `58fde134` | 表头行距对齐 iOS、submenu chevron 使用行文本色 |
| `e79de269` | 标题菜单覆盖标题、pure check 菜单 18.5pt/39pt 内缩、SF arrow.clockwise.circle |
| `c410303f` | 屏幕宽度菜单与 Display 菜单覆盖按钮 |
| `8712b5a0` | 确认弹窗得到 iOS 26 尾巴、描边、深色玻璃、按钮填充与消息灰色 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉错位** | 中 | 工具栏/标题/sheet 菜单悬浮于按钮外 44-52dp，与触发点明显脱节 |
| **交互困扰** | 中 | 长按消息后预览跳转至屏幕中央并重度压暗页面，与用户预期不符 |
| **功能缺陷** | 中 | 新会话无法以"无项目"身份创建，会被默认项目自动认领 |
| **视觉风格不一致** | 低 | 确认弹窗缺少尾巴/描边/玻璃质感，深色玻璃偏灰偏亮 |
| **图标语义错误** | 低 | square.stack、sparkle、display 等 SF Symbol 映射不符 |
| **菜单顺序混乱** | 低 | 节段式菜单向上展开时节段顺序颠倒 |

## 经验教训

### 1. 禁止硬编码魔法偏移，使用锚点语义

本次事故中大量问题源于开发者用 `DpOffset(0.dp, 48.dp)` 这类经验值"手动猜测"菜单应该出现的位置。这种硬编码在 iOS 26 行为变化后全部失效。正确的做法是：组件 API 应表达**锚定语义**（如"覆盖锚点"、"从锚点长出"、"顶部对齐/底部对齐"），由组件内部统一计算偏移，调用方只声明意图。

**行动项**: 审计所有 `IosMenu` / `IosContextMenu` 调用点，移除全部硬编码 `DpOffset`；设计以语义化 alignment 为核心的新 API。

### 2. 跨平台对齐必须以实测为准，不能凭记忆开发

多个修复 commit 的注释反复出现 "measured on iOS 26" 与 "measured against the simulator"。旧实现显然依赖开发者对 iOS 的模糊记忆而非实际测量：菜单行高 44dp 被写成 42pt 实测值、深色玻璃写成了旧版 `0xFF2C2C2E` 而非实测的 `0xFF25282C`、确认弹窗的 tail/rim 被完全遗漏。对齐工作需要建立"对照模拟器测量 → 记录数值 → 实现"的工作流。

**行动项**: 建立 iOS 26 模拟器截图测量清单，所有对齐修复必须附上实测数值来源。

### 3. 上下文菜单应复用统一组件，而非各自实现

`MessageContextMenu` 独立实现了一套基于 Dialog 的居中方案，与 `IosContextMenu` 存在两套平行实现。当 `IosContextMenu` 支持原地预览（ownSize/previewEnd）后，`MessageContextMenu` 被完全重写为转发调用。若最初就复用统一组件，问题不会等到本次才暴露。

**行动项**: 排查是否还存在其他类似"平行实现"，统一使用 `IosContextMenu` / `IosMenu` 作为唯一入口。

### 4. SF Symbol 注册表需要语义化命名与审查

`square.stack` 与 `square.stack.3d.up` 共用一个向量、`sparkle` 指向空心路径、菜单中的 `display` 未区分单色/分层版本，说明 Symbol 注册表只是简单映射到近似图标。SF Symbol 是 iOS 的设计语言核心，任何误映射都直接破坏视觉一致性。

**行动项**: 建立 SF Symbol 审查机制，每个映射必须有模拟器截图对照；新增 `*.menu` 后缀表示单色菜单版本。

## 预防措施

### 短期

- [ ] 审计全部 `IosMenu` / `IosContextMenu` 调用点，移除硬编码偏移
- [ ] 为菜单行高、玻璃色值、内衬等建立 iOS 26 测量值常量表（如 `MenuMetrics`）
- [ ] 建立 SF Symbol 注册表对照清单，标注 `*.menu` 单色变体
- [ ] 为消息上下文菜单添加长按交互的视觉回归测试

### 长期

- [ ] 建立 iOS 26 模拟器截图对比工具链，自动比对 Android 与 iOS 的菜单/弹窗
- [ ] 将 `IosMenu` / `IosContextMenu` 的锚定语义（upward/over/anchor）固化到设计规范文档
- [ ] 增加 E2E 测试覆盖：工具栏菜单、标题菜单、消息上下文菜单、确认弹窗、New Chat noProject
- [ ] 重构 Symbol 映射为数据驱动，支持单色/分层/填充变体共享基础路径

## 相关文档

- `android-native/app/src/main/java/me/yetone/alma/design/Ios.kt` - 核心设计系统：IosMenu、IosContextMenu、IosConfirmationDialog、MenuPanel、MenuRow、PopoverTailShape
- `android-native/app/src/main/java/me/yetone/alma/design/Sym.kt` - SF Symbol 名称到 ImageVector 的注册表
- `android-native/app/src/main/java/me/yetone/alma/design/SymIcons.kt` - SF Symbol 具体向量实现（Bell、BellSlash、Sparkle、SquareStack、DisplayOutline、RotateCwCircle 等）
- `android-native/app/src/main/java/me/yetone/alma/agents/AgentPaneView.kt` - 标题菜单、More 菜单、agent model 菜单
- `android-native/app/src/main/java/me/yetone/alma/agents/AgentsHomeView.kt` - 空间选择器、排序菜单、工具栏菜单、Tab 行与 space chip 上下文菜单
- `android-native/app/src/main/java/me/yetone/alma/agents/AgentChatItems.kt` - Agent 消息气泡的上下文菜单
- `android-native/app/src/main/java/me/yetone/alma/agents/AgentFilesSheet.kt` - Agent 文件 sheet 工具栏菜单
- `android-native/app/src/main/java/me/yetone/alma/agents/AgentScreen.kt` - 屏幕宽度菜单
- `android-native/app/src/main/java/me/yetone/alma/artifacts/WorkspaceSheet.kt` - 工作区文件 sheet 工具栏菜单
- `android-native/app/src/main/java/me/yetone/alma/artifacts/ScreenLiveView.kt` - Display 菜单
- `android-native/app/src/main/java/me/yetone/alma/threads/NewProjectSheet.kt` - 新项目 sheet 文件夹菜单
- `android-native/app/src/main/java/me/yetone/alma/threads/ThreadsView.kt` - 线程视图
- `android-native/app/src/main/java/me/yetone/alma/chat/MessageRow.kt` - 消息行与 MessageContextMenu 重写
- `android-native/app/src/main/java/me/yetone/alma/chat/ChatView.kt` - 聊天标题菜单定位
- `android-native/app/src/main/java/me/yetone/alma/chat/ComposerView.kt` - 合成器附件菜单
- `android-native/app/src/main/java/me/yetone/alma/chat/ThreadModel.kt` - 草稿线程 noProject 支持
- `android-native/app/src/main/java/me/yetone/alma/app/AppModel.kt` - 线程创建与 noProject 回退逻辑
- `android-native/app/src/main/java/me/yetone/alma/networking/AlmaApi.kt` - API 层 noProject 参数
- `android-native/app/src/main/java/me/yetone/alma/settings/SettingsView.kt` - 设置界面设备行与 dev flag 支持
- `android-native/app/src/main/java/me/yetone/alma/settings/VoiceInputSettings.kt` - 语音输入设置确认弹窗 dev flag