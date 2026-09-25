# Postmortem: iOS 生成中工具卡折叠时不显示命令/描述，生成结束才出现

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-273 |
| **严重级别** | P1（手机上 agent 跑命令时，折叠的工具行只剩一个「Ran」，看不出在跑什么，直到整轮结束） |
| **影响范围** | iOS 原生端所有版本（DeltaAccumulator 诞生起），所有带非字符串参数的工具（Bash 的 `run_in_background`、ToolSearch 的 `max_results` 等） |
| **发生时间** | 2026-09-25 用户报告；修复随 iOS 1.30 上传 TestFlight (+0800) |
| **修复 Commit** | `b9fdb3cc` |

## 事故描述

用户报告：「在 mobile 端，当 thread 正在生成过程中，Tool card 折叠时是不显示头卡详情的，只有生成完毕之后才会显示。比如 Run 某一个命令时，具体的命令或者命令的描述是不会显示出来的。」

ground truth 来自两路日志同时抓取（模拟器 `log stream --level info` + 直接挂在 `/ws/threads` 上的 node 探针，逐条打印 delta 的 seq/partIndex/input）：

1. `part_add`（tool-Bash，无 input，state=input-streaming）；
2. `tool_input_append` 逐段送来 `command`、`description` —— 此时手机上的行短暂显示过「Ran List the workspace」；
3. `part_update {updates:{input:{…完整 input}}}`（非字符串键触发，带全量）；
4. `tool_output_set state=input-available input={run_in_background:false}` —— **此后**行退化成只剩「Ran」；
5. 工具执行、`tool_output_streaming`、`tool_output_set state=output-available input={run_in_background:false}`；
6. 轮次结束时唯一一条 `message_updated` 快照到达，reconcile 把完整 input 补回来，行才恢复。

所以不是「没渲染」，而是渲染过又被抹掉。

## 根因分析

服务端（`electron/server.ts` 工具 delta 发射处）在终态 `tool_output_set` 里**故意只带最终的非字符串参数**：字符串已经通过 append 路径完整送达，不再重复。桌面端 `src/lib/deltaAccumulator.ts` 对这条 delta 是合并：

```ts
// 桌面：合并
part.input = { ...part.input, ...delta.input };
```

iOS `DeltaAccumulator.swift` 却是替换：

```swift
// iOS（修复前）：替换 —— command/description 被 {run_in_background:false} 整个顶掉
if let input = d.json["input"] { message.parts[idx].input = input }
```

于是从第 4 步起 `input` 只剩 `run_in_background`，`ToolRowLabel.from(part)` 取不到 `description`/`command`，对象为空，只剩动词「Ran」。

次级问题：`part_update` 的实现是「用 `raw`（part 被添加时的原始 JSON）merge updates 后**重建** Part」。`raw` 从不随 append/output set 更新，所以任何不带 `input`/`output`/`state` 键的 `part_update`（比如审批状态更新）也会把累积的字段丢回添加时的空值。这次没有触发（partIndex=-1 的审批 delta 被 seq 规则跳过），但同一个坑。

## 修复

`ios-native/Alma/Chat/DeltaAccumulator.swift`：

- `tool_output_set`：`input` 为对象时 `merging` 进现有 input，与桌面一致；
- `part_update`：重建后把旧 part 已累积的 `input`/`output`/`state`/`errorText`/`streamingOutput` 带过来，除非本条 updates 显式替换它们。

`reconcile` 本来就是浅合并快照 input，不用动。

## 验证

模拟器 Debug 构建，mock LLM「tool demo」轮次（Bash 工具跑 8 秒），每 1.5 秒截图，深色 + 浅色各一轮：`tool_output_set state=input-available` 到达后，行持续显示「Ran List the workspace」+ 转圈，直到完成变成 ✓，全程没有退化成「Ran」。

## 经验教训

1. **两端 accumulator 的每个 case 都要按桌面的语义逐条对照**：桌面是「合并」的地方 iOS 就不能「替换」。`tool_output_set` 的 input 是「补充的非字符串参数」，不是「完整 input」——这是 wire 协议里一条不写在类型上的约定，`server.ts` 只有一句注释。
2. **「只有生成完毕才显示」几乎必然是快照 reconcile 在兜底**。这种症状要去查流式路径上哪一条 delta 把状态清掉了，而不是去查渲染。
3. 从 `raw` 重建 part 是个陷阱：`raw` 是添加时刻的快照，任何后续累积都不在里面。凡是「rebuild from raw」都要把活状态带过去。
4. ground truth 的抓法：`log show` 不保留 `.info`，必须运行中 `log stream --level info`；wire 侧直接挂 WebSocket 探针打印每条 delta，比看渲染结果猜靠谱得多。
