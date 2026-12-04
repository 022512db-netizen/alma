# Postmortem: 主进程 V8 heap OOM——AI SDK 逐 chunk 全量克隆风暴

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-197 |
| **严重级别** | P0 - 严重（主进程 OOM abort，应用整体消失） |
| **影响范围** | 所有长的工具密集型 turn（Skill 生产任务、sprint、子代理链）；16GB 机器最先命中 |
| **报告版本** | 0.0.967–0.0.971（潜伏期更长） |
| **报告来源** | 多位用户"内存泄漏/卡死/闪退"反馈；最终定案证据=用户提供的 memory.log + Crashpad dump（`electron.v8-oom.is_heap_oom`，`MarkCompactCollector: young object promotion failed`）+ Sentry `high-memory-alloc-profile` 采样点名 |
| **修复 Commit** | `844975b9`（随 v0.0.972 发布） |

## 事故描述

长线程运行工具密集任务时，主进程 V8 堆从正常锯齿（300-460MB）转入
单调加速增长（+137→+405→+622MB/30s），数分钟内触顶 4GB 上限，
V8 以 heap OOM abort 终止——用户看到 Alma 整个应用自行消失。

## 根因

`ai@7.0.30` 的 `readUIMessageStream` 对**每一个流式 chunk**执行：

```js
controller.enqueue(structuredClone(state.message))
```

即整条 assistant 消息（含全部已累积的、未截断的模型侧工具结果）的深拷贝。
工具密集 turn 里消息长到数十 MB 后，克隆成本**二次方增长**（消息越大 ×
chunk 越多）。分配采样器实测：单次克隆 16MB、~20 chunk/s ≈ **320MB/s
分配洪流**。此前 shipped 的 `coalesceLatest` 已挡住"消费滞后→队列囤积
拷贝"的滞留路径，但克隆洪流本身仍在：老生代在爆发窗口内无法容纳晋升
对象，`young object promotion failed`，进程 abort。

## 定位方法（这次真正起作用的东西）

1. **0.0.970 铺基础观测**：heapWatcher 写 `userData/memory.log`（打包版
   stderr 无处可去，此前观测=零）+ 超阈值自动 Sentry 上报——把"感觉泄漏"
   变成"main 进程、纯 JS 对象、加速增长"三个硬事实。
2. **0.0.971 铺点名观测**：主/渲染进程过 1.5GB 自动跑 30s inspector
   **HeapProfiler 分配采样**（低开销，非 PM-186 禁掉的 stop-the-world
   snapshot），top 分配栈直接上报。24 小时内 48 条事件，其中一条在暴涨
   中段采样，栈顶三条全是 `structuredClone < write < runUpdateMessageJob`
   ——函数级点名。
3. 用户提供的 memory.log/dump 与 Sentry 曲线互相印证。

## 修复

- `scripts/patch-ai-clone.mjs`：把该 enqueue 改为直接交出活的 state
  对象。挂在 postinstall（patch-package 之后、electron-rebuild 之前）；
  幂等；**模式找不到即硬失败**——升级 ai 不重新验证此点就装不上。
  为什么不是 bundler transform：main 构建 `externalizeDepsPlugin` 把 ai
  外置，运行时从 node_modules 加载，Vite 摸不到。为什么不是 pnpm patch：
  hoisted 布局下 patch-package/pnpm patch 的基线与安装副本不一致
  （生成了 8.4MB 假 diff），且 patch-commit 触发全量 install 有
  electron-rebuild 挂死前科。
- 语义安全性：所有消费方都过 `coalesceLatest` 且把 yield 当**状态**
  （delta tracker 按长度/身份差分），活对象引用完全等价；工具/思考
  注解还从"每轮克隆丢失重打"变成常驻。
- 回归=`aiSdkDeClone.test.ts`：直接打在已打补丁的真 SDK 上——文本与
  工具 part 组装不变 + **每次 yield 是同一对象**（该断言兼作
  "补丁被升级冲掉"的探测器）。

## 经验教训

1. **"每 chunk × 整消息"是二次方炸弹**。任何 per-event 处理里出现
   whole-state 深拷贝/全量序列化，规模一到就是事故（同族：PM-188 的
   SubagentDeltaTracker 深拷贝、PM-196 的广播全量 payload）。
2. **观测分层投入是回报最高的修复**。两轮"没修好"的兜底修复各自有价值，
   但真正终结问题的是把观测从"多大"升级到"谁分配的"；
   分配采样器一天内点名了三周没猜出来的根因。
3. **依赖的热路径行为要实测，不要信 API 表面**。readUIMessageStream
   的签名毫无异常，克隆藏在实现里；externalized 依赖还让常规
   patch 工具全部失手，修复机制本身也要验证送达路径。
4. GC "应该能收回来"不等于安全：分配速率超过 GC 吞吐时，
   transient churn 一样 OOM。

## 关联

- PM-186（Windows 冻结/退出）、PM-188（子代理主进程 OOM）、
  PM-196（渲染进程 OOM 广播不对称）——同一"内存事故家族"的前三章。
- 剩余观察项：renderer 侧 1.5-1.7GB 增长（另一条腿，等它的
  alloc-profile 点名）；首条 profile 里的 zod schema 重复构建与
  skills 重扫 churn（次级，未定性）。
