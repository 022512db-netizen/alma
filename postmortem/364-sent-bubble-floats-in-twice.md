# Postmortem: 发出的消息浮入两次（一修再修、反复回归）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-364 |
| **严重级别** | P2（每发一条消息都出现，核心交互的视觉错误） |
| **影响范围** | Mac / Windows / Linux 原生桌面端（Mygo）的聊天：发出的用户消息播完浮入动画后，又从下面浮上来一次 |
| **发现时间** | 2026-12-04（用户截图）；同一类问题此前在 Electron 和原生端修过多次 |

## 现象

发送一条消息，气泡上屏、播完浮入（float-in），大约半秒到一秒后又“跳上来”一次。用户的原话是：“这个问题我修过无数次了，永远修完之后过了几天就会回滚回来”。

## 根因

问题不在某一行代码，而在一种做法：**把“这条消息要不要播入场动画”放在渲染时推断，并且按消息 id 记住结果。**

1. 发送时，客户端先放一个乐观气泡，id 是 `optimistic-<ms>`。服务器写库后通过 `message_added` 回传真实的一行，id 是另一个；ledger 用这行替换掉乐观气泡（按回传的 `optimisticId` 匹配，或按位置匹配）。
2. 入场动画沿用 Electron `ChatMessageCard` 的规则：“某个 id 第一次被画出来，且创建时间在 4 秒内 → 播 float-in”，结果按 `m.ID` 记在 `mpState.entry` 里。
3. 服务器那行换上来时 id 变了，对这条规则来说就是“第一次画、刚创建”，于是又播一次。
4. 列表 `ts.list.Key` 也按 `m.ID` 取行 key，换行时 `ui.List` 也把它当作一行从没见过的新行（重建元素、重测高度、重算贴底滑动）。

所以，任何让同一条消息换了 id、或让它“又一次第一次被画出来”的改动，都会让动画重播：乐观行换成服务器行、新聊天的握手、切线程回来时的缓存、某次重构给行换了 key……每一处单独修好之后，下一处又冒出来。

### 为什么会反复回归

| 时间 | 平台 | 修复 | 后来 |
|------|------|------|------|
| 2025-12-07 | Electron | `390be2ced`：`ChatMessageCard` 改按 `slotId` 作 key | 只修了 React key，“首次渲染 + 4 秒”的推断没动 |
| 2026-05-05 | Electron | PM-119：新建聊天握手时 optimistic → real 换行导致 remount，floatIn + sheen 重播 | 同一类问题换了一条路径 |
| 2026-05-06 | Electron | `0bb3e96f5`：恢复会话、切线程时流式渲染重播 | 同上 |
| 2026-11 | 原生桌面端 | Go 重写时照搬了推断规则，按 `m.ID` 记，Electron 的 slotId 修复没带过来 | 问题回到原生端 |
| 2026-12-03 | iOS / Android herdr | `ebec0e8a7`：发出的行换成真实行时不再动画 | 同一类问题，换了平台 |
| 2026-12-05 | 原生桌面端 | `7436c23b0`（0.4.1609）：服务器行按 `optimisticId` 或“同线程、同 depth”找回乐观气泡的动画 | 能用，但仍然是在渲染时推断，下一条新路径还会漏 |

此外，CI 从来没有跑过 `desktop-native` 的 Go 测试，所以就算写了测试，回归也拦不住。

## 修复（从根上）

两条规则，加上守住它们的测试和 CI：

1. **每条消息的 UI 状态只按“发送身份”记，不按 id 记。** 新增 `ledger.SendKey(m)`：有 `optimisticId` 就用它，否则用 id。服务器把 `optimisticId` 存进那一行的 metadata（Node `electron/send-dedupe.ts`、`database-sqlite.ts`；Go `server-go/internal/threads`），所以乐观气泡、`message_added` 回传、之后的每次 fetch 和缓存，拿到的都是同一个 key。
   - 入场动画 `mpState.entry` 按 `SendKey` 记。
   - 列表行 key `threadState.rowKey` 按 `SendKey` 取；同一次发送若出现两行（ledger 不会保留两行），退回用 id 作 key，保证 key 不重复。每份 `ts.data` 只算一次。
   - sheen 的元素 key 同样按 `SendKey`。
2. **入场动画只由事件触发，从不在渲染时推断。**
   - `mpNoteWrite(prev, next)`：在 `setMessages` 里调用（列表唯一的修改入口），乐观的用户行在这里拿到动画。服务器没回传 `optimisticId`、靠位置换上来的行（ledger 的位置匹配），会接过它所替换的乐观气泡的那份动画。
   - `mpNoteArrival(m)`：在 `onMessage(added)` 里调用，处理从别的设备、渠道或例行任务实时到来的用户消息，4 秒内的才浮入。
   - `mpEntryOf` 只做一件事：第一次画时记下开始时间。没有动画的消息就锁成静止，之后什么都不会再启动它。刷新、打开线程、重建行都不会触发动画。

## 防回归

- `desktop-native/internal/app/sent_float_once_test.go`
  - 走真实路径：`sendTo` → `onMessage` 回传（回传时机分别为浮入途中、浮入之后、首帧之前，另加不带 `optimisticId` 的位置匹配）→ `applySnapshot` 刷新 → `message_updated`。每帧用 `ui.List` + `ts.rowKey` 画出列表，记录气泡顶边，断言“只浮入一次、最后停稳、不再请求帧”，并断言列表行 key 在换行前后不变。
  - 实时到达的消息浮入一次；fetch 来的消息不动。
  - `TestEntryMotionIsEarnedNotDrawn`：`mpEntryOf` 里一旦出现 `mpEntryFull`、`mpEntrySheen`、`msgSentAt`、`m.ID` 就失败，防止有人把“渲染时推断”加回来。
  - 变异验证：把旧的“按 id、首次渲染 + 4 秒”放回 `mpEntryOf`，3 个测试失败；把 `rowKey` 改回按 id，“行 key 不变”的断言失败。
- `internal/ledger/ledger_test.go` `TestSendKey`。
- `e2e_test.go` `TestE2E`：对着真实的 alma-server 发消息，断言服务器那一行保留了 `optimisticId`、列表行 key 不变、动画是同一份。
- `.github/workflows/tests.yml` 新增 **Desktop-native fences** job：每个 PR 和每次 push 到 main 都跑 ledger 和入场动画测试。
- CLAUDE.md 加了规则（见“Per-message UI identity”）。

## 教训

- 同一个 bug 反复回归，说明修的是症状。应该问：是哪种做法让这一类 bug 能出现？这次是“渲染时推断 + 用会变的 id 作身份”。
- 只要状态的 key 会在对象的一生中变化，挂在上面的 UI 状态（动画、高度、展开、滚动锚点）都会被重置。key 必须选在对象一生中都不变的那个。
- 修复要带着测试一起移植。Electron 修过的问题，在 Go 重写时因为没有测试、CI 也不跑 Go，被原样带回来了。

## 移动端按同一规则检查（2026-12-05）

- **现状**：iOS 和 Android 聊天里的用户气泡都没有入场动画，乐观行换成服务器行时也不做过渡；iOS 发送的水波由 `ripple.id` 计数器触发，属于事件驱动。所以今天看不到“浮入两次”。
- **违反规则 1 的地方**：两端的聊天列表都按原始 id 作行身份。iOS 是 `ForEach(model.messages)` 加 `.id(m.id)`，Android 是 `items(head, key = { it.id })` 和尾部的 `key(m.id)`。换行时整行会被销毁重建，行内的 `@State`、`remember`、测得的高度、滚动锚点都会归零。以后只要给行加上任何出现动画或行内状态，这个 bug 就会以新形式回来。Android herdr 的 `animateItem` 在 `ebec0e8a7` 里已经因此出过一次事。
- **修复**：
  - iOS 新增 `ChatMessage.sendKey` 和 `RowKeys.keyed`/`RowKeys.key(of:in:)`（`Chat/ThreadLedger.swift`）。聊天的两个 `ForEach` 和 `.id` 改用行 key，所有按消息 id 的 `scrollTo`（pin、宽度变化保位、加载更早、跳转）都先映射成行 key。
  - Android 新增 `ChatMessage.sendKey` 和 `RowKeys.of`（`chat/ThreadLedger.kt`）。`LazyColumn` 的 key 和尾部的 `key()` 改用行 key；滚动按 index 进行，不受影响。
  - 两端的 key 都保证不重复：同一次发送若出现两行，先退回 id，再退回 `id#index`。Android 上 key 重复会直接崩溃。
- **防回归**：`ios-native/AlmaTests/RowKeysTests.swift` 和 `android-native/app/src/test/java/me/yetone/alma/chat/RowKeysTest.kt` 覆盖三件事：
  - 回传和之后的 fetch 拿到的行 key 与乐观行相同；
  - key 不重复；
  - 源码守卫：聊天视图里不准再出现按 id 作行身份的写法。
