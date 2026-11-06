# Postmortem: iOS Personal 主对话发送后整页空白（f3c7c87c 之后的残余路径）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-340 |
| **严重级别** | P1（发送后整页空白，往上划一下才出现；数据没丢） |
| **影响范围** | iOS 原生端 1.69（202611061658，已含 f3c7c87c），Personal 主对话 |
| **发生时间** | 2026-11-06 |
| **相关** | PM-272（lazy 末尾锚点）、f3c7c87c（lazy stack 起点固定） |

## 事故描述

用户：「现在有时候在Personal主对话里，我提交消息还是会所有的消息都消失，然后我往上滑动一下它才出现。」

f3c7c87c 把 lazy stack 的**起点**固定住了，修掉了「起点随 tail 滑动」那一半。但 tail 本身（最后一条 user 消息及其后的行，一个普通 VStack，是 lazy stack 的一个子视图）仍然在每次发送时移到新气泡。

## 根因

发送瞬间，旧 tail 里「最后一条 user 之后的几条回复」从 eager VStack 搬进 lazy ForEach。lazy stack 对这些新的未实现子视图按**已布局行的平均高度**估算。在真实 thread 上，上方有若干很高的巡检报告行，而这几条回复都很短，于是内容高度从 29005 估到 36292（+7300pt）。偏移不变，可视区落在估算出来的空洞里，一行都没画（ink=0.000，持续 3 秒以上，直到回复的 message_added 才恢复）。用户一划，lazy stack 重新实现，内容就回来了。

- 复现：mac1 iPhone Duo 模拟器（iOS 27.2），用真实 thread 快照 `mw10y977w8iyg5jy4ig`（525 行），无键盘、隐藏导航栏。
- 合成用例：「最后一条 user 之后 3 条短回复，上方每 6 行一条很长的回复」，在 origin/main 上稳定空白。见 `testPersonalChatShowsRowsAfterSendPastTallRows`。

## 试过但放弃的方案

1. **按行可见性检测空白**（`onScrollTargetVisibilityChange` / `onScrollVisibilityChange`，threshold 0）。空白时仍报告「有行可见」，即内容尾部在视口顶上方 58pt 的情况。加了假键盘 inset 的正常页面上又报告「无行可见」，触发了两次假重建。信号不可靠，没有采用。
2. **Personal 不要 eager tail，全部行进 lazy stack。** 发送正常了，但首次加载在同一合成用例上空白（before ink=0）。这是新的回归，没有采用。

## 修复

Personal 主对话的 tail 起点在页面拿到行之后**固定**（`tailMark` / `ChatView.heldTailStart`）。新消息只追加进 tail，不会有行从 eager VStack 搬进 lazy stack。两种情况下标记让位，回到 tail 自己的起点：tail 超过 `maxHeldTailRows`（36 行），或列表被编辑截短。让位只发生一次，之后从新起点重新固定。其它对话有 hold 把新一轮钉在顶部，行为不变。

## 验证

- mac1 iPhone Duo（iOS 27.2），共 4 组配置：无键盘 / 300pt 键盘 × 隐藏 / 显示导航栏。
  - 真实 thread：发送后内容 29005→29161，ink 一直 >0.4；截图显示新气泡在底部，历史行在上方。
  - 合成用例：origin/main 上失败，修复后通过。
- `AlmaTests` 全套通过。

## 教训

- 「起点固定」只修了一半。**任何让已存在的行跨越 eager/lazy 边界的状态变化**，都会触发 lazy stack 的整体重估。在高度分布不均的长对话里，这足以把视口留在空洞里。
- 空白检测（frame 或可见性）都只是兜底，不可靠。根治的办法是避免让行改变容器。
- 合成测试要模仿真实高度分布：均匀高度的测试（原来 8 条同样长的回复）复现不了这个问题。
