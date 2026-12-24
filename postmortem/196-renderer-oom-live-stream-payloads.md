# Postmortem: 长会话中渲染进程 OOM 崩溃（"闪退后自己重启"）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-196 |
| **严重级别** | P0 - 严重（渲染进程崩溃，进行中的生成中断） |
| **影响范围** | 长时间、工具密集会话的用户（sprint / 并行子代理 / 大量 Bash·Read 输出），Windows 上最先暴露 |
| **报告版本** | v0.0.967 |
| **报告来源** | 用户反馈"干着干着卡住了 + 客户端闪退自己重启"；Sentry ALMA-3A8（`reason=oom exitCode=-536870904`，Windows 10.0.26200） |
| **修复 Commits** | 2 个（`19eac30c` 本体；`77006003` 是同一反馈里顺带修掉的 "Thought for 6286s" 显示 bug） |

## 事故描述

多小时的 sprint 会话（子代理单次跑 18 分钟以上、大量 Bash/Read 结果）中，
渲染进程堆持续增长直至 OOM 被杀。PM-186 之后的崩溃恢复逻辑原地重建窗口，
用户看到的是"应用闪退后自己重启"；重建后进行中的生成已死，界面上的 sprint
任务停在 Running——"卡住了"。

三个现象（卡住、闪退、自动重启）是同一条因果链：渲染进程 OOM →
`render-process-gone` 恢复重建窗口 → 生成中断遗留假 Running 状态。

## 根因分析

**存储路径和活体广播路径的不对称**。落库早已把工具输出截断到 50KB
（`truncateMessageForStorage`，PM-188 时代加的），但流式广播路径把**全量**
输出（上限 `MAX_TOOL_OUTPUT_SIZE` = 10MB/次）推给渲染进程，而渲染进程把
每个 part 常驻在 thread state 里直到 reload。三条无界通道：

1. **`message_delta`**：`tool_output_set.output` 与 `part_add.part.output`
   原样携带全量输出。
2. **子代理事件**：`subagent_message_delta` 的 deltas、
   `subagent_message_completed` 的全量 `finalMessage`、
   `subagent_message_added` 的 message 均未截断（PM-188 只修了主进程侧
   SubagentDeltaTracker 的深拷贝 OOM，渲染进程侧漏掉了）。
3. **`tool_output_streaming`**：Bash live stdout/stderr 在渲染进程
   `deltaAccumulator` 里无界 `+=` 累加（一条喋喋不休的 e2e 命令就能涨几十 MB）。

于是"活体看到的消息"比"reload 看到的消息"大几个数量级，且只增不减。
reload 后一切正常（读的是截断后的 DB）——这正是 OOM 只出现在长时间不
刷新的重度会话里的原因。

## 修复方案

原则：**渲染进程收到的活体拷贝 = reload 后从 DB 读到的东西**，比较状态
仍用原对象，模型视角完全不受影响（模型读内存 parts，不读广播拷贝）。

1. `truncateDeltasForBroadcast()`：在广播点把 `tool_output_set` /
   `part_add` 的输出截到与存储相同的 50KB。delta tracker 的身份比较
   （WeakMap outputId）继续对着原对象，截断不会触发 delta 风暴；
   `truncateFieldForStorage` 已有的 image union 守卫保证截图/图片完整。
2. 子代理三种事件的**广播拷贝**统一截断（deltas / finalMessage / message），
   落库继续用原始 payload（写入时自行截断，行为不变）。
3. 渲染进程 `streamingOutput` 改为 100KB 滚动尾部（`appendStreamTail`）：
   live 视图本来就只看尾部，工具完成后被截断的最终输出取代它。

## 经验教训

1. **同一份数据的每条通路都要有同样的上限**。PM-188 在存储和主进程侧加了
   截断，但"广播给渲染进程"这条通路漏了——不对称的限流等于没有限流，
   最弱的一条决定崩溃点。
2. **"reload 后正常"是重要的诊断信号**：它直接指向活体状态与持久化状态
   的不一致，本案里就是 OOM 的藏身处。
3. **无界 `+=` 累加是定时炸弹**。任何 append-only 的流式缓冲（stdout 尾巴、
   delta 缓冲）都必须自带滚动上限。
4. 崩溃恢复（PM-186）把 OOM 从"应用消失"降级成了"闪退重启"，但用户感知
   仍是 P0；恢复机制不能替代对内存增长本身的治理。

## 关联

- PM-186：Windows 冻结/退出三层根因（heapWatcher、恢复竞态、GPU relaunch）
- PM-188：子代理流式主进程 OOM（每 chunk 深拷贝）
- 同批顺带修复：`reasoningDuration` 把消息年龄当思考时长 + 消息级总数
  重复渲染在每个 thinking phase（"Thought for 6286s" ×2，`77006003`）
