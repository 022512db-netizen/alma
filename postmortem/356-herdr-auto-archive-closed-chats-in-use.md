# Postmortem: herdr 自动归档把还在用的聊天关掉了

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-356 |
| **严重级别** | P1 - 严重（正在用的会话从列表消失） |
| **影响范围** | 桌面（alma-server 的 herdr 服务），iOS / Android 的 herdr 列表随之消失；默认开启 |
| **发现** | 2026-11-29 用户反馈："自动归档好像有 bug，一直在删我还在用的 chat" |

## 现象

大工作区（alma、magpie、Eragon_s）里的 herdr 聊天会成批消失，进到"已归档"里。用户这台机器上 `archived-tabs.json` 里有 38 条，全部 `reason: 'auto'`（claude 36、pi 1、codex 1；alma 22、Eragon_s 9、magpie 7），时间在 11-25 21:27 到 11-27 18:32 之间。其中 27 条是在最后一次写入后 3–4 小时内被归档的，也就是"刚用过一阵、正在看结果"的聊天。

## 根因

`HerdrService.sweepArchive`（`electron/herdr/index.ts`）每 2 分钟跑一次，默认开启：一个工作区的 tab 超过 6 个时，把闲置满 3 小时的关掉（每轮最多 5 个），会话记进 `archived-tabs.json`。问题出在"闲置"的判断上：

1. **闲置 = 会话文件多久没写。** 取 `max(内存里的 lastUsed, 会话文件 mtime, 侧目录 mtime)`。只读、看结果、等 CI、在手机上翻——都不写会话文件，于是一个每天都在看的聊天，3 小时不打字就算"闲置"。
2. **`lastUsed` 只在内存里。** Alma 一重启就清零，重启后所有聊天只剩文件 mtime 可依据；而且只有某个客户端正开着这个聊天时才会刷新它。
3. **"超过 6 个"是按工作区算的。** 用户日常就在 alma 一个工作区里开十几个聊天，于是每一轮都有"多出来"的可关。
4. **关掉是 `tab.close`。** tab 真的没了，只能去"已归档"里手动重新打开，而三端都没有任何提示。

这三个条件叠在一起，在用户的工作方式下几乎每两分钟就满足一次。

herdr-core 自己的 retention（`terminals.rs` 的 `expired()`）不是原因：它只清理已退出、未标记 `keep` 的 terminal，herdr 聊天的 shell 都是 `keep: true`，而且快照里只有活着的 terminal，与 `archived-tabs.json` 无关。不需要改上游。

## 修复

**整个去掉自动归档，只保留休眠。**

1. `electron/herdr/archive.ts`：删掉 `pickArchivable`、`ARCHIVE_KEEP`、`ArchivePolicy` 等；`ArchiveSettings` 只剩休眠与收尾（`sleep_enabled/sleep_minutes`、`reap_enabled/reap_minutes`），旧文件里的 `enabled/max_tabs/idle_hours` 读到即丢弃。
2. `electron/herdr/index.ts`：删掉 `sweepArchive` 与它的计时器；`archivePane` 只剩手动归档（聊天菜单里的 Archive）。`GET /api/herdr/archive` 恒报 `enabled: false`（老客户端看到的是关），`PUT /api/herdr/archive/settings` 忽略这三个键。
3. **把被误归档的聊天还回来**：`restoreAutoArchived()` 在 hub 上线、有 pane 之后，把每条 `reason: 'auto'` 在原工作区新开一个 tab（`tab.create`，`noAgent: true`，不启动 agent），并登记一条休眠记录（`asleep: true`，会话、参数、标题都照旧）。列表里它就是一个"休眠中"的聊天，第一次输入时 `wakePane` 用原会话 resume。已经重新打开过的只删归档条目；手动归档的不动；打不开的（目录没了）留在已归档里，可手动 Reopen。
4. 三端删掉入口：桌面 `hds_archive.go` 的开关与 Advanced（保留天数、闲置小时），iOS `AgentArchiveView.swift`、Android `AgentArchiveView.kt` 同样；`herdr.archive.{auto,advanced,maxTabs,idleHours}` 与 iOS/Android 的 4 条中文串一并删除。"已归档"页只剩列表、Reopen 与删除。

休眠（`sleep.ts`）不受影响：它只让闲置 30 分钟的 agent 退出、tab 保留，界面用会话文件画出原来的内容，输入即唤醒；从不关 tab、不删记录。

另：Alma 自己的线程自动归档（`chat.autoArchiveInactiveDays`，设置 → 聊天）是另一个功能，只作用于 Alma 线程、默认关闭，不在本次范围内，保留。

## 验证

- `electron/herdr/no-auto-archive.service.test.ts`：同一工作区 14 个聊天（刚用过到 40 天没动、只读未写），旧设置文件里自动归档是开的；三次"重启"（同一数据目录新建 `HerdrService`），每次模拟 25 小时、每 30 分钟跑一遍原来的触发点。断言：没有 `sweepArchive`，没有任何 `tab.close/pane.close/workspace.close`，tab 一个不少，归档数为 0，闲置的照常休眠。另两条测恢复：自动归档的以休眠 tab 回来、不启动 agent、手动归档的不动；herdr 没 pane 时不恢复。
- `archive.test.ts`：400 条旧条目不会被自己裁掉；设置只剩休眠的四个键。
- 桌面 e2e `TestE2EHdsArchive*`、iOS `HerdrArchiveUITests`、Android `AgentArchiveTest`：断言开关与 Advanced 不存在。

## 教训

- **会"替用户关掉东西"的自动策略不能默认开。** 尤其是判断依据（文件 mtime、内存里的使用时间）和用户的真实使用（看、等、在别的设备上读）对不上时，它关掉的恰恰是正在用的。
- **"闲置"的定义要从用户视角验证。** 只读也是使用；重启会丢的内存状态不能作为删东西的依据。
- 需要省资源时，优先选可逆、对用户不可见的手段（休眠：进程退出、tab 和记录都在），而不是从列表里拿走。
