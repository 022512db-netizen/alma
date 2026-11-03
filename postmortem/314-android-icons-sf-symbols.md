# Postmortem: Android SF Symbols 图标对齐 iOS

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-314 |
| **严重级别** | P3 - 轻微（视觉一致性问题，无数据/功能安全问题） |
| **影响范围** | 所有使用 Android 原生端的用户；涉及聊天发送按钮、Agent 面板标题栏 chevron、建议条 sparkles、连接日志列表 |
| **发生时间** | 2026-11-03 04:27:48 ~ 2026-11-03 08:09:10 (+0800) |
| **持续时间** | 约 3 小时 41 分 22 秒 |
| **修复 Commits** | 5 个 |

## 事故描述

在 Android 原生端，多个 SF Symbols 图标及关联 UI 尺寸没有对齐 iOS 26 的真实视觉规范。Android 端早期为快速落地，在 `SymIcons.kt` 中采用了 Lucide 风格的 path/canvas 约定，并对部分容器使用了通用行高与玻璃 rim。结果用户看到的 Android 界面与 iOS 存在明显视觉差异：

1. **Checkmark 偏宽偏平**：使用了 Lucide 宽扁路径，与 iOS 26 的 SF checkmark 比例不一致。
2. **发送按钮箭头偏细**：发送按钮未使用 SF 的 `arrow.up` 粗体字形，而是 Lucide 普通线体箭头。
3. **发送按钮 rim 质感不正确**：彩色 tint 表面没有 iOS 26 的亮色 rim，而是复用了普通玻璃边框。
4. **建议条 sparkles 风格错误**：Android 绘制了 Lucide 描边星加十字/圆圈，而不是 SF 的三颗实心四角星。
5. **Agent 面板 chevron 尺寸错误**：垂直 chevron 使用了通用画布倍率，因 Lucide 路径只占画布一半宽度，导致视觉尺寸过小。
6. **连接日志行高不符合 iOS plain-list**：行高更紧凑，且多行文本未在行内垂直居中。

该问题仅影响视觉与跨平台一致性，不涉及数据泄漏、崩溃、消息投递或功能受损。

## 时间线

（按提交时间升序）

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-03 04:27 | fix(android): agent pane title chevron matches iOS size | `9982cbb6` |
| 2026-11-03 04:36 | fix(android): vertical chevrons render at SF Symbols' width | `86613666` |
| 2026-11-03 07:20 | fix(android): the suggestion bar's sparkles are SF's three solid stars | `5b614511` |
| 2026-11-03 08:03 | fix(android): the send button's bold arrow and bright rim match iOS 26 | `0d6dfc34` |
| 2026-11-03 08:09 | fix(android): SF-proportioned checkmark; connection log rows keep iOS's plain-list height | `c9c69b38` |

## 根因分析

### 核心问题：Android 图标绘制使用 Lucide 视觉基线，而非 SF Symbols 实测基线

Android 端的矢量图标最初通过 Lucide 风格的 path 快速实现，但 Lucide 与 Apple SF Symbols 在字形比例、笔画宽度、画布利用率和视觉重量上并不一致。当设计要求“与 iOS 26 对齐”时，这些差异在多个控件上集中暴露。

以下是本次事故中的具体问题分解。

---

### 问题 1：Checkmark 使用了 Lucide 宽扁路径，不符合 SF checkmark 比例

**文件**: `android-native/app/src/main/java/me/yetone/alma/design/SymIcons.kt`

**问题**：`Check` 图标使用 Lucide 的 `M20 6L9 17L4 12`，该路径宽且平，顶点位置居中；而 iOS 26 `.body.semibold` 下实测 SF checkmark 约为 15 × 14.3pt、笔画约 2.2pt，且顶点偏左。两者视觉差异明显。

```kotlin
// 问题代码
val Check: ImageVector by lazy { icon("check") { s("M20 6L9 17L4 12") } }
```

**修复**：改用依据 iOS 26 实测数据重新绘制的路径，并将 stroke 设为 2.4f，使用圆头/圆角连接，接近 SF 的视觉重量。

```kotlin
// 修复代码
/** SF `checkmark`: measured at `.body.semibold` on iOS 26 as 15 x 14.3pt of
 *  ~2.2pt strokes, its vertex left of centre (Lucide's is wide and flat). */
val Check: ImageVector by lazy {
    icon("check") { addPath(addPathNodes("M5.1 12.6L9.9 18.4L18.9 5.6"), stroke = Ink, strokeLineWidth = 2.4f, strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round) }
}
```

---

### 问题 2：发送按钮箭头未使用 SF 的 bold 语义，且未注册对应图标

**文件**: `android-native/app/src/main/java/me/yetone/alma/chat/ComposerView.kt`、`Sym.kt`、`SymIcons.kt`

**问题**：iOS 26 发送按钮显示的是 `arrow.up` 在 `.body.bold` 下的粗体字形，实测为 13.3pt 宽、16pt 高、笔画 2.67pt。Android 端虽然传入 `IosFont.body.bold`，但实际 symbol 名仍是普通 `"arrow.up"`，而 `ArrowUp` 使用 Lucide 的普通线体路径，未能体现 SF 的粗体视觉。

```kotlin
// 问题代码
) { stop -> Sym(if (stop) "stop.fill" else "arrow.up", IosFont.body.bold, fg) }
```

```kotlin
// SymIcons.kt 中的旧 ArrowUp
val ArrowUp: ImageVector by lazy { icon("arrow-up") { s("M5 12L12 5L19 12M12 19L12 5") } }
```

**修复**：新增 `ArrowUpBold`，在 `Sym.kt` 注册 `arrow.up.bold`，发送按钮改用它。

```kotlin
// 修复代码
) { stop -> Sym(if (stop) "stop.fill" else "arrow.up.bold", IosFont.body.bold, fg) }
```

```kotlin
// Sym.kt 注册
"arrow.up.bold" -> SymIcons.ArrowUpBold
```

```kotlin
// SymIcons.kt 新增
/** The send button's arrow (`arrow.up` at `.body.bold`): measured on iOS 26 as
 *  13.3pt wide, 16pt tall, strokes 2.67pt. */
val ArrowUpBold: ImageVector by lazy {
    icon("arrow-up-bold") { addPath(addPathNodes("M6.4 10.6L12 5L17.6 10.6M12 19L12 5"), stroke = Ink, strokeLineWidth = 2.8f, strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round) }
}
```

---

### 问题 3：Suggestion Bar 的 Sparkles 使用了 Lucide 描边星加十字/圆圈

**文件**: `android-native/app/src/main/java/me/yetone/alma/design/SymIcons.kt`、`agents/AgentPaneView.kt`

**问题**：Android 建议条中 `sparkles` 使用了 Lucide 风格：一个四角星加一个十字和小圆圈，而不是 SF Symbols 的三颗实心四角星。这导致建议条图标与 iOS 明显不同。并且图标和文字间距为 `6.dp`，未对齐 iOS 的起始 x。

```kotlin
// 问题代码
val Sparkles: ImageVector by lazy { icon("sparkles") { s("M11.017 2.814A1 1 0 0 1 12.983 2.814L14.034 8.372A2 2 0 0 0 15.628 9.966L21.186 11.017A1 1 0 0 1 21.186 12.983L15.628 14.034A2 2 0 0 0 14.034 15.628L12.983 21.186A1 1 0 0 1 11.017 21.186L9.966 15.628A2 2 0 0 0 8.372 14.034L2.814 12.983A1 1 0 0 1 2.814 11.017L8.372 9.966A2 2 0 0 0 9.966 8.372ZM20 2L20 6M22 4L18 4M2 20A2 2 0 1 0 6 20A2 2 0 1 0 2 20Z") } }
```

```kotlin
// 问题代码
horizontalArrangement = Arrangement.spacedBy(6.dp),
```

**修复**：改为 fill 路径，绘制 SF 的三颗实心四角星；并将间距从 6dp 调整到 4dp，使建议文字起始 x 与 iOS 一致。

```kotlin
// 修复代码
/** SF `sparkles`: three solid four-point stars, traced from the iOS 26 suggestion bar. */
val Sparkles: ImageVector by lazy { icon("sparkles") { f("M11.67 7.7Q12.84 13.03 18.17 14.2Q12.84 15.37 11.67 20.7Q10.5 15.37 5.17 14.2Q10.5 13.03 11.67 7.7ZM6.08 5.38Q6.64 7.92 9.18 8.48Q6.64 9.04 6.08 11.58Q5.52 9.04 2.98 8.48Q5.52 7.92 6.08 5.38ZM9.96 1.29Q10.36 3.09 12.16 3.49Q10.36 3.89 9.96 5.69Q9.56 3.89 7.76 3.49Q9.56 3.09 9.96 1.29Z") } }
```

```kotlin
horizontalArrangement = Arrangement.spacedBy(4.dp),
```

---

### 问题 4：垂直 chevron 使用通用画布倍率，导致视觉宽度不足

**文件**: `android-native/app/src/main/java/me/yetone/alma/agents/AgentPaneView.kt`、`design/Sym.kt`

**问题**：SF 的 `chevron.down`/`chevron.up` 在其 point size 下，实际 ink 宽度比 point size 宽（8pt bold 下为 8.7×5pt，caption2 bold 下为 12×7pt）。而 Lucide 的 chevron 只占其画布宽度的一半。Android 端的 `Sym()` 此前对所有非圆形图标统一使用 `SYM_CANVAS = 1.35f`，这导致垂直 chevron 渲染出来太小。第一次修复 `9982cbb6` 使用了硬编码 `17.dp` + `Modifier.width(16.dp)` 的临时方案，但没有解决根因。

```kotlin
// 问题代码（9982cbb6 临时修复前）
if (pane.canRestart) Sym("chevron.down", IosFont.caption2.bold, Theme.Text.tertiary)
```

```kotlin
// 临时硬编码修复
if (pane.canRestart) Sym("chevron.down", 17.dp, Theme.Text.tertiary, Modifier.width(16.dp))
```

```kotlin
// 旧画布倍率逻辑
Modifier.requiredSize(size * if (isCircleGlyph(name)) SYM_CANVAS_CIRCLE else SYM_CANVAS)
```

**修复**：`86613666` 将临时硬编码撤回，并在 `Sym.kt` 中为垂直 chevron 引入独立画布倍率 `SYM_CANVAS_VCHEVRON = 2.15f`，系统性解决该字形绘制宽度问题。

```kotlin
// 修复代码
private const val SYM_CANVAS_VCHEVRON = 2.15f

Modifier.requiredSize(size * when { isCircleGlyph(name) -> SYM_CANVAS_CIRCLE; name == "chevron.down" || name == "chevron