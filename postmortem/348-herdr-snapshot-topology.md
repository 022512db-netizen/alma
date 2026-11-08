# Postmortem: Herdr 快照与拓扑处理修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-348 |
| **严重级别** | P2 - 中等（功能缺陷 / 资源浪费） |
| **影响范围** | 1) Windows 用户在 Herdr 窗格中运行 pi 时无法识别该 agent；2) iOS / Android 移动端接收 Herdr 拓扑快照时始终拉取全量数据，导致网络流量浪费与延迟 |
| **发生时间** | 2026-11-09（问题存在，修复提交于该日） |
| **持续时间** | 约 7 分钟（两次修复提交间隔） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个彼此独立但同属 Herdr 拓扑与快照处理链路的功能缺陷。

第一个缺陷发生在桌面端 Herdr 的 agent 识别逻辑中。在 macOS 和 Linux 上，pi 通过 `process.title` 将自身命名为 "pi"，`ps` 输出可直接识别。但在 Windows 上，进程列表只显示 `node.exe` 以及启动脚本的完整路径（如 `...\node_modules\@earendil-works\pi-coding-agent\dist\bundle\cli.js`），并不会携带 process title。旧的识别逻辑只从命令行参数中直接提取包名（例如 `npx @earendil-works/pi-coding-agent`）或取脚本文件名去扩展名（得到 `cli`），没有从 `node_modules` 路径中提取安装包名，因此无法将 Windows 上运行的 pi 识别为已知 agent。结果是 Herdr 窗格中不显示任何 agent，Alma 对话也找不到运行中的 pi，聊天保持空白。

第二个缺陷发生在移动端。桌面端自 0.4.514 起已经支持 `/ws/herdr?delta=1` 增量拓扑更新：先推送一次完整快照，之后只发送变化的条目和字段，并通过 `seq` 编号。但 iOS 和 Android 客户端仍然请求 `/ws/herdr` 全量快照接口，导致每次拓扑变化都接收约 170 KB 的完整快照。Herdr 拓扑每分钟变化多次，且通常只涉及单个窗格，移动端通过中继反复接收全量数据，造成显著的不必要带宽消耗、延迟以及潜在的电量损耗。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-09 05:31:01 | 修复 iOS / Android 移动端拓扑增量处理，新增 HerdrSnapshotDelta | `6b33bc35` |
| 2026-11-09 05:38:04 | 修复 Windows 下 pi agent 识别，新增包名匹配与 node_modules 路径提取 | `e0e8863d` |

## 根因分析

### 问题 1: Windows 平台 pi agent 进程识别缺失

**文件**: `electron/herdr/core-snapshot.ts`

**问题**：Herder 通过解析进程命令行参数与进程标题来识别窗格中运行的 agent。macOS 和 Linux 下 pi 通过 `process.title` 命名为 "pi"，能被直接识别。但 Windows 的进程列表只显示 `node.exe`，不显示 process title；命令行中的脚本路径位于 `node_modules/@earendil-works/pi-coding-agent/dist/bundle/cli.js` 内。旧逻辑只从直接命令行参数中提取包名（例如 `npx @earendil-works/pi-coding-agent`）或取脚本文件名去掉扩展名（得到 `cli`），未从 `node_modules` 路径中提取包名，因此 `coreAgentOf` 返回 `null`。同时，`PACKAGES` 映射表中也没有新增 `@earendil-works/pi-coding-agent` 这个新包名。

```typescript
// 问题代码
// A package by name, or ccr's script run by node.
const pkg = arg.replace(/(?<=.)@[^/@]*$/, '');
const base =
    PACKAGES[pkg] ??
    (/[\\/]claude-code-router[\\/]/.test(arg) ? 'ccr' : (arg.split(/[\\/]/).pop() ?? '').replace(/\.(js|mjs|cjs|exe)$/i, '').toLowerCase());
const named = agentNamed(base);
if (named) return named;
```

**修复**：在 `PACKAGES` 中新增 `@earendil-works/pi-coding-agent` 映射；在识别逻辑中引入 `node_modules` 路径正则提取安装包名（支持 scope），并将该包名与 `PACKAGES` 映射匹配。同时保留旧的直接包名匹配与脚本名匹配逻辑。

```typescript
// 修复代码
// A package by name, or a script inside an installed one (pi's
// `dist/bundle/cli.js`, which only its process title calls pi, and
// Windows command lines don't show that), or ccr's script run by node.
const pkg = arg.replace(/(?<=.)@[^/@]*$/, '');
const installed = /[\\/]node_modules[\\/]((?:@[^\\/]+[\\/])?[^\\/]+)[\\/]/.exec(arg)?.[1].replace(/\\/g, '/');
const base =
    PACKAGES[pkg] ??
    (installed ? PACKAGES[installed] : undefined) ??
    (/[\\/]claude-code-router[\\/]/.test(arg) ? 'ccr' : (arg.split(/[\\/]/).pop() ?? '').replace(/\.(js|mjs|cjs|exe)$/i, '').toLowerCase());
const named = agentNamed(base);
if (named) return named;
```

同时 `PACKAGES` 映射新增条目：

```typescript
// 新增
'@earendil-works/pi-coding-agent': 'pi',
```

### 问题 2: 移动端未使用拓扑增量更新，全量快照重复传输

**文件**: `android-native/app/src/main/java/me/yetone/alma/agents/AgentsModel.kt`、`ios-native/Alma/Agents/AgentsModel.swift`（以及新增 `HerdrSnapshotDelta` 文件）

**问题**：桌面端已经实现并支持 `/ws/herdr?delta=1` 的增量拓扑推送协议：首次推送一个完整快照，之后仅发送变化条目和字段，并使用 `seq` 编号保证顺序。但移动端仍连接 `/ws/herdr`，只处理 `snapshot` 消息类型，完全忽略 `snapshot_delta`。因此，每次拓扑变化移动端都会收到完整的约 170 KB 快照，造成严重的流量浪费与性能损耗。

```kotlin
// 问题代码（Android）
val s = try { backend.socket("/ws/herdr") } catch (e: CancellationException) { throw e } catch (_: Throwable) { null }
// ...
heard = true
connected = true
apply(json)
```

```kotlin
// 问题代码（Android apply 函数）
private fun apply(j: JsonValue) {
    when (j["type"]?.string) {
        "snapshot" -> {
            val raw = j["snapshot"] ?: JsonValue.Null
            val snap = HerdrSnapshot.from(raw)
            if (snap != snapshot || !live) {
                if (snap.panes.map { it.id }.toSet() != snapshot.panes.map { it.id }.toSet() || !live) {
                    cache?.prune(snap.panes.map { it.id }.toSet())
                }
                snapshot = snap
                cache?.save(raw)
            }
            live = true
            forgetUnfinishedReads()
            clearSettledNotifications()
            AgentNotifications.sync(this)
            followRestarts()
        }
        // 未处理 snapshot_delta
        else -> {}
    }
}
```

**修复**：将 WebSocket 路径改为 `/ws/herdr?delta=1`，在 `AgentsModel` 中增加 `rawSnapshot` 与 `snapshotSeq` 状态；处理 `snapshot` 时保存基准快照与 seq；处理 `snapshot_delta` 时，若 seq 连续且能应用成功则更新基准，否则返回 `false` 关闭 socket 触发重连以重新获取完整快照。同时新增 `HerdrSnapshotDelta` 类（`HerdrSnapshotDelta.swift`）实现增量应用逻辑，包含列表条目级别的 upsert/remove/order 操作及严格验证。

```kotlin
// 修复代码（Android WebSocket 路径与连接逻辑）
val s = try { backend.socket("/ws/herdr?delta=1") } catch (e: CancellationException) { throw e } catch (_: Throwable) { null }
if (s != null) {
    socket = s
    rawSnapshot = null
    // ...
    heard = true
    connected = true
    if (!apply(json)) {
        // Out of step: a new socket starts with a whole snapshot.
        s.close()
        break
    }
    // ...
    rawSnapshot = null
}
```

```kotlin
// 修复代码（Android apply 函数识别 snapshot 与 snapshot_delta）
private var rawSnapshot: JsonValue? = null
private var snapshotSeq = 0.0

private fun apply(j: JsonValue): Boolean {
    when (j["type"]?.string) {
        "snapshot" -> {
            val raw = j["snapshot"] ?: JsonValue.Null
            rawSnapshot = raw
            snapshotSeq = j["seq"]?.double ?: 0.0
            take(raw)
        }
        "snapshot_delta" -> {
            val seq = j["seq"]?.double
            val prev = rawSnapshot
            val raw = if (seq != null && seq == snapshotSeq + 1 && prev != null) HerdrSnapshotDelta.apply(j, prev) else null
            if (raw == null) {
                rawSnapshot = null
                return false
            }
            rawSnapshot = raw
            snapshotSeq = seq!!
            take(raw)
        }
        // ...
    }
    return true
}

private fun take(raw: JsonValue) {
    val snap = HerdrSnapshot.from(raw)
    if (snap != snapshot || !live) {
        if (snap.panes.map { it.id }.toSet() != snapshot.panes.map { it.id }.toSet() || !live) {
            cache?.prune(snap.panes.map { it.id }.toSet())
        }
        snapshot = snap
        cache?.save(raw)
    }
    live = true
    forgetUnfinishedReads()
    clearSettledNotifications()
    AgentNotifications.sync(this)
    followRestarts()
}
```

新增 `HerdrSnapshotDelta` 核心应用逻辑（Android 文件 `HerdrSnapshotDelta.kt`）：

```kotlin
object HerdrSnapshotDelta {
    val lists: Map<String, String> = mapOf(
        "workspaces" to "workspace_id",
        "tabs" to "tab_id",
        "panes" to "pane_id",
        "layouts" to "tab_id",
        "agents" to "pane_id",
    )

    fun apply(d: JsonValue, prev: JsonValue): JsonValue? {
        val before = prev.obj ?: return null
        val next = LinkedHashMap(before)
        d["unset"]?.let { u -> for (k in strings(u) ?: return null) next.remove(k) }
        d["set"]?.let { s -> next.putAll(s.obj ?: return null) }
        val deltas = d["lists"]
        if (deltas != null) {
            for ((key, ld) in deltas.obj ?: return null) {
                val idKey = lists[key] ?: return null
                val items = before[key]?.array ?: return null
                val ids = ids(items, idKey) ?: return null
                val byId = HashMap<String, JsonValue>(items.size * 2)
                ids.forEachIndexed { i, id -> byId[id] = items[i] }
                ld["remove"]?.let { r -> for (id in strings(r) ?: return null) byId.remove(id) }
                ld["upsert"]?.let { u ->
                    for (item in u.array ?: return null) {
                        val id = item[idKey]?.string ?: return null
                        byId[id] = item
                    }
                }
                val order = ld["order"]?.let { strings(it) ?: return null } ?: ids.filter { it in byId }
                if (order.size != byId.size || order.toSet().size != order.size) return null
                next[key] = JsonValue.Arr(order.map { byId[it] ?: return null })
            }
        }
        return JsonValue.Obj(next)
    }
    // ...
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e0e8863d` | fix(herdr): a pi running in a Windows herdr pane is a pi chat with its talk, not a bare shell — pi was known only by its process title, which a Windows command line doesn't carry (Discord: dahu_tutu) |
| `6b33bc35` | fix(ios,android): the phone takes herdr topology as what changed, not the whole snapshot each time (#488) |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 高 | Windows 用户在 Herdr 窗格中运行 pi 时，窗格不显示任何 agent，Alma 对话无法找到运行中的 pi，聊天内容为空 |
| **网络资源浪费** | 中 | iOS / Android 移动端每次拓扑变化都接收约 170 KB 全量快照，而实际变化通常只有单个窗格；造成大量不必要流量、延迟和电量消耗 |
| **跨平台不一致** | 低 | 桌面端已支持增量拓扑，移动端未跟进，导致协议使用不一致 |
| **用户体验下降** | 低 | 移动端可能在拓扑频繁变化时出现卡顿或响应迟缓 |

## 经验教训

### 1. 进程识别不能只依赖单一平台特性

依赖 `process.title` 在 macOS 和 Linux 上有效，但在 Windows 上不可靠。跨平台工具必须采用多信号识别策略，包括命令行参数中的包名、脚本路径中的 `node_modules` 等特征。

**行动项**：审查所有进程识别逻辑，补充 Windows 平台测试用例；建立跨平台 agent 检测规范，确保每个识别路径在所有主要操作系统上均有覆盖。

### 2. 增量同步协议需要在所有客户端同步实现

桌面端已经支持 `/ws/herdr?delta=1`，但移动端长期未及时跟进，导致协议能力不一致，移动端被迫继续使用低效的全量拉取。

**行动项**：当引入新的网络协议或优化时，应同步评估所有客户端；建立协议能力版本协商机制，避免客户端能力差异导致的资源浪费。

### 3. 增量更新必须包含严格的边界校验与降级策略

`HerdrSnapshotDelta` 的实现验证了 `seq` 连续性、列表条目 ID 唯一性、order 完整性等，并在不一致时关闭 socket 重新拉取全量快照。这种“失败即重连”策略保证状态最终一致。

**行动项**：为增量应用逻辑添加更多边界测试（每个平台），包括乱序、重复 ID、未知列表、order 缺失等。同时确保降级策略在真实网络中断场景下得到验证。

## 预防措施

### 短期

- [ ] 在 CI 中加入 Windows 平台下 pi agent 识别的单元测试与集成测试（已在 `core.test.ts` 中补充）
- [ ] 在 iOS / Android CI 中加入 HerdrSnapshotDelta 的单元测试（已在各自测试文件中补充）
- [ ] 验证旧版 Mac（不支持 delta=1）与新版移动端的兼容性，确保旧版 Mac 忽略参数后仍能正常推送全量快照
- [ ] 监控移动端 Herdr WebSocket 流量，确认 delta 生效后带宽明显下降

### 长期

- [ ] 抽象 agent 检测为跨平台独立库，统一处理 process title、命令行、node_modules 路径等多信号，减少平台差异
- [ ] 为所有 WebSocket 推送协议建立版本协商与能力检测机制，客户端与桌面端能力不一致时自动选择最优协议
- [ ] 将 `HerdrSnapshotDelta` 逻辑提取为跨语言规范或共享代码（如 Kotlin/Swift 生成），避免双端实现逻辑漂移
- [ ] 定期审查桌面端与移动端的协议使用一致性，纳入发布前检查项

## 相关文档

- `electron/herdr/core-snapshot.ts` - Herdr 核心快照与 agent 识别逻辑
- `electron/herdr/core.test.ts` - Herdr 核心快照单元测试
- `android-native/app/src/main/java/me/yetone/alma/agents/AgentsModel.kt` - Android 端 Herdr 拓扑接收与状态管理
- `android-native/app/src/main/java/me/yetone/alma/agents/HerdrSnapshotDelta.kt` - Android 端增量拓扑应用实现
- `android-native/app/src/test/java/me/yetone/alma/agents/HerdrSnapshotDeltaTest.kt` - Android 端增量拓扑测试
- `ios-native/Alma/Agents/AgentsModel.swift` - iOS 端 Herdr 拓扑接收与状态管理
- `ios-native/Alma/Agents/HerdrSnapshotDelta.swift` - iOS 端增量拓扑应用实现
- `ios-native/AlmaTests/HerdrSnapshotDeltaTests.swift` - iOS 端增量拓扑测试