# Postmortem: 桌面端主进程卡顿与“自己退出”

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-345 |
| **严重级别** | P1（主进程反复卡死数秒，rss 长期 1.9–2.7 GB） |
| **影响范围** | Electron 桌面端，所有平台；数据库越大越严重 |
| **发现时间** | 2026-11-07（用户 responsiveness.log：149 次 main-event-loop-stall，最长 27.2 s） |

## 归因（先定位再修）

证据来源：用户的 `responsiveness.log` / `memory.log`，以及在 mac1 上用脱敏库（900 MB profile，chat_messages 22925 行）对 0.4.483 做的 7 分钟 CPU profile（CDP，`--inspect-brk`）。

| 时间点 | 主线程阻塞 | 调用点 | 处理 |
|------|-----|------|-----|
| +0 s | 1715 ms | 模块初始化（index.js 顶层 require） | 未改（打包结构问题，单独跟进） |
| +1.8 s | 1723 ms | `createTables` 里两条全表 `UPDATE chat_messages ... IS NULL`，每次启动都跑；列在大 `message` 列之后、无索引，要走每行的 overflow 链 | 每库只跑一次；扫描放到 worker 线程的只读连接，主线程只按 rowid 更新命中的行 |
| +3.9 s | 594 ms | 监听后启动步骤串在一个 tick 里：`restoreLoops`→`getAllThreads` 118 ms、归档 70 ms、updater require 35 ms… | 每步一个 tick，按 `startup.*` 记入诊断；内部线程列表用列表行 |
| +6.0 s | 252 ms | `bulkSetModelCapabilitiesCache` 一个事务写全部条目 | 每 300 条一片，片间让出 |
| +34 s | **4071 ms** | 旧 base64 图片迁移探测 `findMessageIdsWithLegacyBase64Images`：对所有消息做 `LIKE '%;base64,%'`，每次启动都跑 | 扫描放到 worker 线程的只读连接（WAL 允许并发读）；无进展即永久标记完成 |
| +64 s | 520 ms | `ActivityRotator.listSnapshotsForTier` 冷缓存 | 加 `(storage_tier, timestamp)` 索引（建索引一次 463 ms，放在首屏之后） |
| +91 s | 345 ms | heapWatcher `appendFileSync` | 改异步写 |
| +304/309/332 s | 696 + 393 + 660 ms | ActivityEmbedder 首次加载 transformers/sharp/onnx、tokenizer、ORT session，全在主线程 | 挪到 worker 线程 |

内存：ActivityEmbedder 首次运行（启动后 5 分钟）后主进程 heap used 102→189 MB、external 8→457 MB、rss 577 MB→1899 MB，且永不回落——模型常驻。这就是用户看到的 “+87/+163 MB/30 s” 和 2.7 GB rss。修复：模型在 worker 里加载，空闲 3 分钟卸载并结束 worker（Linux 除外，sharp/libvips 不能卸载）。

`/api/threads`：完整行（含 metadata 里的 activePath / savedTails）中位 381 ms、1.82 MB；列表行 25 ms、1.05 MB。改为 `fields=list`。

“自己退出”：
- 11-04 的约 58 次连续重启来自一次手动升级时留下的 launchd KeepAlive 任务 `com.yetone.alma.relaunch`，不是应用 bug，已删除。
- 日志里没有崩溃，也没有静默的 `quitAndInstall`：更新只在正常退出时安装。唯一的静默路径是无鉴权的 `POST /api/update/install`（任何本地进程都能调），现在必须弹窗确认。
- 新增 `userData/lifecycle.log`：每次启动、每次退出请求的来源（菜单、托盘、更新、relaunch、渲染进程恢复失败…）和退出码，下次可以直接归因。

## 教训

1. **better-sqlite3 是同步的。** 任何“扫全表”的语句（LIKE、`IS NULL` 无索引、大列之后的列）都会直接卡住主线程；必须按 rowid 分片并让出，或只跑一次。
2. **“每次启动都跑一下也没关系”的修复数据语句会随数据库增长变成秒级卡顿。** 一次性修复要记 migration 标记。
3. **原生大模型（ONNX/transformers）不能在主进程常驻。** 放 worker，空闲卸载。
4. **按 rowid 分片不能约束单片耗时**：行大小从几字节到几十 MB，实测单片仍有 280–685 ms。只读的全表扫描要整个放到 worker 线程（`messageScan.worker.ts`）。
5. **用 setImmediate 分片后，CPU profile 的“连续非 idle 块”会把各片合在一起**；判断单次阻塞要看单个同步调用的连续样本长度，或看 `job.*` 诊断操作。
