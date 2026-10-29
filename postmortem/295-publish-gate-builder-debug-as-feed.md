# Postmortem: 发布闸门把 builder-debug.yml 当成 feed，v0.4.239 拒绝发布

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-295 |
| **严重级别** | P2 - 中等（发布被自家闸门拦下，线上仍是上一个版本，无用户可见故障） |
| **影响范围** | v0.4.239 的 win/linux 与 mac 两条 publish 腿；发布整体延迟约 75 分钟 |
| **发生时间** | 2026-10-29 17:42:24Z ~ 18:40:40Z |
| **持续时间** | 约 58 分钟（从第一次失败到两条腿补发完成） |
| **修复 Commits** | alma-releases `a8df5e1`（main 直推热修） |

## 事故描述

v0.4.239 触发的发版在这轮第一次用上了新加的发布闸门（`postmortem/291` 的产物），结果两条 publish 腿都在 46 秒内失败：

```
##[error]dist-electron/builder-debug.yml lists no artifacts
dist-electron/latest.yml: 1 advertised artifact(s) checked
##[error]refusing to publish a feed that points at files we do not have
```

闸门把 electron-builder 每次构建都会写出的 `builder-debug.yml`（构建元数据，只有 `version:` 等字段，**没有 `files:` 块**）当成了更新 feed，于是判定「feed 里没有任何产物」并拒绝发布。产物其实全部正常。

失败发生在产物上传之前，所以 R2 上仍是 0.4.238 的 feed 和文件，用户侧无感；但 0.4.239 迟迟发不出去。

## 时间线

| 时间（UTC） | 事件 |
|------|------|
| 17:16:27 | Release run 40919737658 启动（tag v0.4.239） |
| 17:39:43 | win 构建完成；17:40:54~17:42:21 linux 三个构建完成 |
| 17:42:24 | `publish-win-linux` 开始，46 秒后被闸门拒绝 |
| 18:22:40 | `build-mac-x64` 最后完成（本轮 runner 明显偏慢，66 分钟） |
| 18:24:46 | `publish-mac` 以同样原因失败；整个 run 标记失败 |
| 18:26 前后 | 读 job 日志定位到 `builder-debug.yml`，改 glob 为 `latest*.yml` |
| 18:28 | 热修直推 alma-releases `main`（`a8df5e1`） |
| 18:29:35 → 18:31:52 | 用 `workflow_dispatch` + `source_run_id=40919737658` 重跑 win/linux 腿，成功 |
| 18:37:13 → 18:40:40 | 同样的方式重跑 mac 腿（`announce=true`，带上收敛检查），成功 |
| 18:41 | 线上核对：四份 feed 均为 0.4.239，8 个产物 200 且大小一致 |

## 根因分析

### 问题 1：用宽 glob 枚举"目录里的 yml"，而不是枚举契约里的 feed

```bash
# 问题代码
for yml in dist-electron/*.yml; do
```

`dist-electron/` 里的 `.yml` 不只有 `latest.yml` / `latest-mac.yml` / `latest-linux.yml`：electron-builder 还会写 `builder-debug.yml`。闸门对每个 `*.yml` 都要求"至少列出一个产物"，于是把元数据文件判成空 feed。

同一个错误也出现在上传排序里：`case "$(basename "$entry")" in *.yml) feeds+=…`，会把 `builder-debug.yml` 排到"最后上传"的 feed 批次里（无害，但语义错）。

### 问题 2：闸门自己的测试没有覆盖真实目录

写闸门时我用 fixture 验证了「产物缺失 → 拒绝」「releaseNotes 里的伪 url → 忽略」，但 fixture 里只有 `latest-mac.yml`，没有 `builder-debug.yml`——**闸门只被测过"理想目录"**，没测过 electron-builder 的真实输出。一个拦截发布的程序，它的误报路径和漏报路径一样需要 fixture。

### 问题 3：失败恢复路径没有预演过

第一次失败后，重跑整个 Release 用的是**原来的 workflow 版本**（GitHub 的 re-run 取运行时的 commit），热修不会生效。真正救回来的是 `publish-platform.yml` 自带的 `workflow_dispatch` 输入（`ref` / `version` / `artifact_pattern` / `source_run_id`）——它是为"重发某个 tag"设计的，这次正好用来补发两条腿。这条路径此前没有在文档里出现过。

## 修复

```bash
# 只有更新 feed 是"承诺"；builder-debug.yml 是构建元数据
for yml in dist-electron/latest*.yml; do
...
case "$(basename "$entry")" in
  latest*.yml) feeds+=("$(basename "$entry")") ;;
  *) artifacts+=("$(basename "$entry")") ;;
esac
```

fixture 补了两个用例：目录里同时存在 `builder-debug.yml` + 满足的 feed → 通过；删掉 feed 声明的产物 → 仍然拒绝。

## 用户影响

- 窗口期内线上保持 0.4.238，下载与自动更新都不受影响；
- 0.4.239 的发版被推迟约 75 分钟（其中大部分是等 mac-x64 构建，不是修复本身）；
- 没有产生任何对外可见的错误状态。

## 经验教训

1. **闸门要按契约枚举，不要按目录枚举。** "哪些文件是 feed"是 electron-builder 的约定（`latest*.yml`），不是"目录里所有 yml"。
2. **拦截发布的检查，误报比漏报更常见。** 上线前必须拿真实产物目录（含 `builder-debug.yml` 这类附带文件）跑一遍。
3. **热修要考虑重跑语义。** GitHub 的 re-run 用的是原 run 的 workflow 版本；修复后要用 `workflow_dispatch` + `source_run_id` 补发，而不是 re-run。
4. **闸门失败时"什么都没发"是好设计。** 这次失败发生在任何上传之前，所以线上没有半成品——这正是"产物先传、feed 后传"要保护的性质。

## 预防措施

### 已落地

- [x] 闸门与上传排序都只认 `latest*.yml`
- [x] fixture 覆盖 `builder-debug.yml` 共存、产物缺失两种情形
- [x] 补发路径写进本文档（`workflow_dispatch` + `source_run_id`）

### 待办

- [ ] 把发布 workflow 的 fixture 检查接进 CI（现在只在本机跑），任何改动 `publish-platform.yml` 的 PR 都自动验证闸门
- [ ] 给 `publish-platform.yml` 的 `Verify every advertised artifact is staged` 增加 `builder-debug.yml` 存在性断言，防止将来 electron-builder 改文件名后闸门静默放过

## 相关文档

- `postmortem/291-mac-download-404-feed-before-artifact.md` — 这套闸门的由来（mac 下载 404）
- `postmortem/231-v0440-release-scope-and-gates.md` — 发布门禁与独立核对下载资源

## 追加：同一套闸门的第二次误报（发布重叠）

修好 `builder-debug.yml` 之后，v0.4.243 的 mac 腿又失败了，原因不同：**公告前的收敛检查要求四份 feed 的版本与本次发布完全相同**。

```
##[error]latest.yml reports version '0.4.244', expected '0.4.243'
```

v0.4.243 的 mac 构建跑了近 40 分钟，期间 v0.4.244 已经发出去、win/linux 的 feed 已经是 0.4.244。当天的发版节奏是"两小时四个版本"，所以"最后落地的那条腿"永远会被更新的版本超车——按字面要求版本相等，重叠发布就永远无法完成。

改成只把**落后**当缺陷：

- `version < expected` → 失败（那批用户会被卡在旧版本）；
- `version > expected` → `::notice::`，说明被新版本超车，但仍逐个校验产物；
- 产物缺失 / 404 / size 不符 → 仍然失败。

同时把版本比较换成 awk 的三段数字比较（`sort -V` 在维护者的 BSD 工具链上不存在）。

### 教训

5. **发布闸门要容忍"被超车"。** 版本号不是"必须相等"的事实，而是"至少不落后"的下界；快速迭代的仓库里，相等断言迟早会把正常发布判死。
6. **一个闸门的两种误报（元数据文件、版本重叠）都在同一天出现**，说明新闸门上线时应当先以 `::warning::` 观察一轮，再升级为硬失败。
