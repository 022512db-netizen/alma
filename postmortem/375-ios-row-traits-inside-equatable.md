# Postmortem: iOS 对话列表的行变成纯黑、左右滑动操作消失

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-375（PM-374 的修复引入） |
| **严重级别** | P1：深色模式下，每个用户的对话列表都是一块块纯黑，滑动删除 / 稍后 / 收藏 / 标为已读全部失效 |
| **影响范围** | iOS 对话列表（最近、项目、GTD），iPhone、iPad、iPhone Duo 都受影响 |
| **来源** | 用户截图："为什么下面部分的背景色是黑的？"，2026-12-21（展开的 iPhone Duo，最近列表在机器人 / 房间卡片下面一片黑） |
| **引入** | 9bb8dd46b（PM-374：行包进 `ThreadListCell(...).equatable()`） |

## 根因

PM-374 为了让 push / pop 不重建 2000 行，把 `row()` 的整条修饰链放进了 `ThreadListCell { rowContent(...) }.equatable()`。但 `rowContent` 里除了行本身，还有 List 的**行属性**修饰：

- `.listRowBackground(...)`
- `.listRowInsets(...)`
- `.listRowSeparator(...)`
- `.swipeActions(...)`（两个方向）

List 读这些属性时，只看 `ForEach` 子项最外层的视图。被 `EquatableView` 包起来以后，List 看不到它们，全部被丢掉：

- 没有 `listRowBackground`，单元格退回 UIKit 自带的 `_UISystemBackgroundView`，颜色是 `tableCellPlainBackgroundColor`，深色模式下是纯黑 `(0,0,0)`。页面底色是 `#1a1a1e`，所以机器人 / 房间卡片（它们自己设了行属性）是灰的，下面的对话行变成黑的。
- 也没有滑动操作，项目卡片里的行失去了卡片底色和缩进。

在模拟器里验证过：在 `rowContent` 里把背景改成红色，没有任何效果；改到 `.equatable()` 之后，立刻生效。`ThreadListRowBackground.body` 根本没有被调用。

## 修复

`row()` 只把行的内容（链接、`ThreadRow`、`contextMenu`）放在 equatable 单元格里。行属性（insets、separator、两组 swipeActions、listRowBackground）放到 `.equatable()` **之后**，用 key 里已有的值计算（`key.picked`、`key.later`）。

`contextMenu` 是 PM-374 里最贵的部分，它仍然留在单元格里面，所以性能收益不受影响：`ThreadNavigationCostTests` 里三种布局在 9 次 push 中，列表重新计算 0 次。

## 回归测试

`AlmaTests/ThreadRowTraitsTests.testRecentsRowsSitOnThePageColour`：在深色模式下渲染最近列表，逐行取像素，断言是页面色而不是黑色。不带修复时，每一行都是 `(0,0,0)`，测试失败；带修复时，测试通过。

## 教训

- **List 的行属性（`listRow*`、`swipeActions`、`listItemTint`、`selectionDisabled` 等）必须挂在 ForEach 子项的最外层。** 把它们包进 `.equatable()`、自定义容器或 `AnyView` 里，都可能让 List 读不到。
- 做性能 memo 时，只把"内容"包进去，不要把"List 怎么摆它"包进去。
- 只看测量数据（重算次数）的性能修复，同样要截图核对外观和交互，尤其是深色模式。
