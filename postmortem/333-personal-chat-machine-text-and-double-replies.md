# Postmortem: 个人主聊天里露出压缩标记、同一回复说两遍

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-333 |
| **严重级别** | P2 - 中等（体验缺陷：聊天读起来像机器在调试，而不是一个人在回话） |
| **影响范围** | 个人主聊天（iPhone 上最明显），桌面端工具卡片 |
| **发生时间** | 2026-11-05 发现 |

## 事故描述

1. 工具输出卡片里出现给模型看的标记：
   `...[alma compacted N chars — INCOMPLETE MODEL-VISIBLE OUTPUT; … Full output saved to /…/tool-overflow/Bash-stdout-xxx.log …]...`
   和 `[TRUNCATED for storage: N → M chars; full output saved to …]`。
2. 同一条回复在几秒内发了两遍（两个几乎一样的气泡，还各推送一次）。

## 根因分析

### 问题 1：模型专用标记直接渲染给人看

`electron/tools/toolResultCleaner.ts`（上下文压缩）和 `electron/server.ts` 的
`storageTruncationSuffix`（存储截断）把标记写进工具输出本身，这是模型读取剩余内容所必需的。
但桌面 `ToolOutput` / `BashToolContent` / task 结果和 iOS `Part.output` 都原样展示了它们。
`src/lib/webSearchUtils.ts` 只为 WebSearch 引用清理过 compacted 标记，其它卡片没有。

### 问题 2：「说到做到」nudge 让模型复述上一条回复

真实数据（主线程 2026-11-04 17:09:24 → 17:09:48、20:13 → 20:14）显示：

- `PersonalAgent.maybeFollowUp` 用分类器判断回复是否「承诺了要做事」。
  「等它提交，我直接合进 main 并发版」「CI 过了我就发版」这类**已在进行、在等别的东西**的话也被判 YES。
- nudge 回合（`[System: Your last message told the user you would do something…]`）于是把上一条回复几乎原样再说一遍；
  20:13 那次还把同一个任务再派给了第二个 herdr pane。
- 另一个来源：同一条消息里模型先写一段、调用工具、再写一段几乎一样的话；iOS 个人风格按 text part 拆成气泡，于是显示成两个。

## 修复

- 新增 `src/lib/toolOutputMarkers.ts`（iOS 镜像 `ios-native/Alma/Chat/ToolOutputMarkers.swift`）：
  仅在渲染层把标记替换成「…」。存储与模型可见文本不变。iOS 在解析 `Part` 和 `tool_output_set` 时剥离，
  所以折叠/展开状态都看不到。
- 预防：`commitmentPrompt` 增加「已派出/在等 CI」的 NO 例子；`FOLLOWUP_TEXT` 要求已在进行时只回 `(no output)`，不要复述。
- 兜底：`generation_completed` 时 `repeatedReply()`（`electron/personal/replyTarget.ts`）检查这条回复是否与上一条可见回复
  （中间没有新的用户请求、10 分钟内）高度相似（`src/lib/duplicateReply.ts`，字符 bigram 重合 ≥70%）。
  命中则写 `metadata.personalDuplicateOf` 并走 `message_updated` 广播；两端不渲染，也不再 tag/follow-up，不推送手机/桌面通知。
- iOS 个人气泡：同一条消息里后面的 text 气泡若只是重复前面的段落，则去掉重复段落/整个气泡。

## 教训

- 写给模型的提示性文本一旦进入存储，就必须在每个渲染面统一过滤；新增卡片要复用 `stripToolOutputMarkers`。
- 会触发新回合的 nudge 必须给模型一个「什么都不说」的出口，并在服务端有重复检测兜底，不能只靠 prompt。
