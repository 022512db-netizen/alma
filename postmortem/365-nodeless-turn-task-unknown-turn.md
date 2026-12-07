# Postmortem: 无 Node 的 turn 里 Task / run_script 报 "unknown turn"

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-365 |
| **严重级别** | P1（子代理和 PTC 脚本在这类 turn 里全部失败） |
| **影响范围** | 原生桌面端：Node 没在跑时发出的消息（Go 的 Node-less turn）里，模型调用 Task 或 run_script |
| **引入版本** | 0.4.1781（G24：Go 默认接管 turn，没开插件时不起 Node） |
| **发现时间** | 2026-12-07，写 G31 的契约测试时发现 |

## 现象

模型调 Task（子代理）或 run_script，工具结果直接是错误 `unknown turn`；修掉这一层后，Task 又报
`No model available. Agent execution requires an active model context.`

## 根因

两层，都是“桥接 turn 才有、Node-less turn 没有”的状态：

1. `server-go/internal/turns/native.go` 在 Go 里跑 Task 和 run_script 时，把一部分操作发给 Node 的
   `/turn/task`、`/turn/task-run`、`/turn/ptc`。这三个端点只认 Node 侧登记过的桥接 turn
   （`this.turns.get(turnId)`）。Node-less turn 从没在 Node 登记，所以一律 404 `unknown turn`。
2. 改成交给 Node 的工具壳（`/turn/tool` 带 shell 键）执行后，工具壳只搭了工具集，没有打开桥接 turn
   在 prepare / 第一个工具时打开的上下文：`setCurrentModelContext`（子代理用的模型）、
   子代理事件、Bash 流。`resolveCurrentModel` 拿不到模型，子代理失败。

G24 把 Node-less turn 设成默认时，测试只覆盖了 Bash、Read 等 Go 原生工具，没有覆盖需要 Node 侧
turn 状态的工具。

## 修复（G31）

- Go：Node-less turn 里 Task 和 run_script 不走 Go 的原生路径，整个调用交给 Node 的工具壳（会唤醒 Node）。
- Node：工具壳第一次执行工具时打开和桥接 turn 一样的上下文（`openShellContext`）：子代理事件、Bash 流，
  以及按需构建模型的模型上下文（`toolShellModelContext`，只有子代理要模型时才构建）。壳关闭时
  只清仍是自己登记的那份（`releaseModelContext` 和引用比对），不碰同一线程后来的 turn。
- 测试：`server-go/contract/ct_g31_idle_task_test.go`（`TestCtG31IdleTask`）在全新的 lazy 服务器上
  跑一个带 Task 的 turn，断言子代理的回答到达、日志里没有 `unknown turn`。

## 教训

- 把一种 turn 设为默认前，逐个工具过一遍：哪些工具要 Node 侧的 turn 状态（`/turn/task*`、`/turn/ptc`、
  模型上下文、子代理上下文），每个都要有 Node-less 路径或明确的回退，并有契约测试。
- 同一份“turn 的上下文”有多条打开路径（prepare、`openToolContext`、工具壳）时，新路径必须和旧路径
  打开同一套东西；只搭工具集不够。
