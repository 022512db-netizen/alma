# Postmortem: Windows 并行任务时"无响应后自动退出"

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-186 |
| **严重级别** | P0 - 严重 (应用崩溃退出) |
| **影响范围** | Windows 打包版用户，尤其是并行运行多个任务/生成的重度用户 |
| **报告版本** | v0.0.938（问题自 v0.0.804 起潜伏） |
| **报告来源** | 用户反馈：任务执行中点击其他任务并行运行时，应用无响应后自动退出 |
| **修复 Commits** | 1 个 |

## 事故描述

Windows 版本在任务执行过程中经常无响应并自动退出。测试复现路径：有任务执行时，
点击其他任务并行运行，可能触发异常。macOS 用户没有同类报告。

## 根因分析

三个独立缺陷叠加，共同构成"先冻结、后退出、且 Windows 独有"的现象：

### 根因 1: 生产环境残留的激进堆诊断（冻结的来源）

**文件**: `electron/main.ts` + `electron/services/heapWatcher.ts`

v0.0.804 排查 OOM 时（PM 时期的 `d1b8e4ec`）加入了 heap watcher 诊断：每 250ms
轮询、**主进程堆超过 500MB 时同步执行 `v8.writeHeapSnapshot()`**、渲染进程
working set 超过 500MB 时执行 `webContents.takeHeapSnapshot()`。当时的 OOM 根因
（legacy 图片迁移一次性载入 4GB，`45812ccb`）修掉之后，**这套诊断以最激进的参数
留在了生产构建里**。

- 写 heap snapshot 对目标进程是 stop-the-world：几百 MB 的堆要冻结数秒到数十秒，
  且序列化期间内存翻倍、往用户盘写下 GB 级文件。
- 500MB 是并行生成（多线程流式输出、图片附件）下健康会话就会越过的水位。
- 又因为 `--max-old-space-size=8192` 只加在 dev/start 脚本（`NODE_OPTIONS` 不进
  打包版），生产主进程堆上限仍是默认 ~4GB，snapshot 引发的内存翻倍可直接触顶
  OOM abort。

时序：并行任务 → 内存越过 500MB → snapshot 冻结进程（Windows 弹"未响应"）→
用户/系统结束进程，或序列化触发 OOM → 应用消失。

### 根因 2: 崩溃恢复与 Windows quit-on-last-window 的竞态（退出且 Windows 独有的来源）

**文件**: `electron/main.ts`

`render-process-gone` 的恢复逻辑是 **2 秒后** 重建窗口；而 `window-all-closed`
在非 macOS 平台会 `apiServer.stop()` + `app.quit()`。渲染进程崩溃若连带窗口销毁，
`window-all-closed` 会在 2 秒定时器之前触发 → 应用直接退出，恢复逻辑永远等不到。
macOS 上 `window-all-closed` 不退出应用，所以只有 Windows/Linux 用户看到"自动退出"。

### 根因 3: 子进程崩溃一刀切整应用重启

**文件**: `electron/main.ts`

`child-process-gone` 对任何子进程（含 GPU）的 crashed/abnormal-exit 一律
`app.relaunch() + app.exit(0)`。GPU 进程崩溃在 Windows（驱动差异大）远比 macOS
常见，且 Chromium 本身会自动重启 GPU 进程、反复崩溃后自动退回软件渲染——整应用
重启把一次可自愈的小故障放大成用户可见的"应用退出"。

## 修复方案

1. **heapWatcher 增加 `autoSnapshot` 开关**：打包版默认 `{ pollMs: 30s,
   autoSnapshot: false }`，只留低频内存日志；250ms/500MB 全量诊断仅 dev 保留，
   打包版可用 `ALMA_HEAP_DIAG=1` 显式重开。
2. **恢复竞态**：新增 `pendingRendererRecovery` 标志，`render-process-gone` 置位、
   重建完成后清除；`window-all-closed` 见标志直接返回。重建成功后才销毁残留的
   崩溃窗口，保证窗口计数中途不归零。
3. **`child-process-gone` 收窄**：仅 `Utility` 类型（如 network service，应用离开
   它无法工作）崩溃才整应用重启；GPU 等交给 Chromium 自愈，只记日志。
4. **可观测性**：`render-process-gone` / `child-process-gone` 统一走 `logMainGuard`
   （console + userData/main-crash.log + Sentry），下次 Windows 报告有据可查。

## 经验教训

1. **诊断代码要带退场机制**。为一次 OOM 排查加的 stop-the-world 级诊断，在根因
   修复后应立即降级或移除；"诊断本身成为新故障"是经典事故形态。
2. **参数要按环境分级**。dev 里可接受的 250ms/500MB，在生产是冻结与 OOM 的引信；
   `NODE_OPTIONS` 只影响 dev 脚本、不进打包版这类差异要显式核对。
3. **崩溃恢复路径必须与平台退出语义对齐**。非 macOS 的 quit-on-last-window 会
   吃掉任何"稍后重建窗口"的恢复计划，恢复期间要挂免退标志。
4. **自愈要分层**。Chromium 已有 GPU 自愈机制时，上层加"整应用重启"反而把小故障
   放大；重启只留给真正不可恢复的进程（Utility/network service）。

## 相关文件

- `electron/main.ts` — heapWatcher 启动参数分级、崩溃恢复竞态、child-process-gone 收窄
- `electron/services/heapWatcher.ts` — `autoSnapshot` 开关
