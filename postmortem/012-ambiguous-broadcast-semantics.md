# Postmortem: 广播事件语义歧义打断 UI 状态机（Regenerate 三连环）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-012 |
| **严重级别** | P1（核心交互 Regenerate 完全不可用） |
| **影响范围** | 所有 regenerate 操作（assistant / user message 两条入口） |
| **发生时间** | 2026-07-18 |
| **修复 Commits** | `06cc12be`、`46031b1f`、`14112c74`、reason 字段协议加固 |

## 事故描述

点击 Regenerate 后出现三段式闪烁：下方消息消失 → 立即闪回 → 数秒后才真正消失并开始重新生成。实际是**三个独立 bug 叠加**：

1. **VanishGuard 误复活**（修于 `06cc12be`）：retry 从"旧版本移除"到"新版本首次广播"之间有数秒窗口，slot 连续性豁免在窗口内不可能成立，守卫把用户正要重新生成的消息复活。
2. **ref 回调渲染环**（修于 `46031b1f`）：scrollerRef 回调里无条件 setState，而 Virtuoso 会用同一元素反复调用该回调 → setState→render→回调→setState 死环，列表被饿死（0 行/空行闪烁）。
3. **歧义广播清掉 retry 状态**（修于 `14112c74` + 协议加固）：`stopGeneration` 对空闲线程也无条件广播 `thread_generating:false`（解卡陈旧 STOP 按钮的既有设计），与"turn 真正结束"共用同一事件。retry 入口防御性调用 stop → 假"完成"帧在点击后 ~50ms 到达 → Chat 的完成处理器清掉 retryingMessageId → 刚隐藏的消息闪回。

## 根因分析（第 3 条的结构性教训）

**一个事件名承载两种语义**：`thread_generating:false` 既表示"一轮生成刚刚结束"（消费者应执行完成型副作用），又表示"仅状态复位/解卡"（消费者只应同步标志位）。凡是挂在该事件上的完成型副作用——retry 状态清理、技能 pin 释放、图片占位清理、阶段指示器清理——都会被解卡型广播误触发。本次只是 retry 中招，其余只是尚未被观察到。

诊断手法：/ws/threads 旁路 tap 记录帧时序 + retry 状态机置位/清除探针日志，56ms 的假完成帧当场现形。

## 修复方案

1. **调用侧**（`14112c74`）：retry 只在 `isLoading` 时才调用 stopGeneration——空闲时 stop 本无意义。
2. **协议层根治**：解卡分支广播携带 `reason: 'reset'`；客户端 `thread_generating` 处理器以 `isTurnTransition = reason !== 'reset'` 门控所有完成型副作用（retry 清理、技能 pin 释放、图片占位、阶段指示器），标志位同步保持无条件（解卡语义不受影响）。

## 预防措施（不变量）

1. **广播事件禁止语义复用**：同一事件承载多种含义时，必须携带判别字段（如 `reason`）；"复位/同步型"广播必须显式标记，消费者的完成型副作用默认跳过之。
2. **ref 回调中的 setState 必须先判节点/值同一性**（第三方库可能以相同参数反复调用 ref）。
3. **守卫/自愈类机制的每一种合法移除路径（删除/回滚/版本切换/重试/编辑重发）都必须有显式凭证登记**（tombstone / pathDropped / pendingReplacement），否则守卫本身会打断该路径。
4. 调试手法沉淀：广播 tap + 状态机探针的组合能把毫秒级事件竞态直接钉死，优先于猜测。
