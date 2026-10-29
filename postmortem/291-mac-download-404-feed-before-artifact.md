# Postmortem: 官网 macOS 下载 404 —— feed 先于产物上线

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-291 |
| **严重级别** | P1 - 高（官网 Apple Silicon 下载全部 404，同时段 mac 自动更新不可用） |
| **影响范围** | 2026-10-28 23:24Z ~ 2026-10-29 02:35Z 期间点击官网 “Apple Silicon · .dmg” 的所有用户；该时段内检查更新的 macOS 客户端 |
| **发生时间** | 2026-10-28 23:24:07Z ~ 2026-10-29 02:35:51Z（UTC） |
| **持续时间** | 3 小时 11 分钟 |
| **修复** | 发布链路加四道闸门（见「修复」），官网下载按钮不再依赖 feed 才能点击 |

## 事故描述

v0.4.231 发布后，有用户反馈官网 macOS 下载链接返回 404。核查结论：

- `latest-mac.yml` 在 23:24Z 已对外提供，其中列出 `alma-0.4.231-mac-arm64.dmg`（size 508681255）；
- 但该对象直到 **02:35:51Z** 才写进 Cloudflare R2（`last-modified` 证据），在这 3 小时 11 分钟里 `https://updates.alma.now/alma-0.4.231-mac-arm64.dmg` 就是 404；
- 官网的 macOS 按钮 href 由该 feed 现场的 `files[].url` 拼出，因此忠实把用户送到了 404；
- 同一时段 macOS 自动更新同样不可用（feed 指向的产物不存在）；
- 期间 Intel（x64）dmg 于 23:24Z 正常上线，所以只有 Apple Silicon 用户中招，反馈看起来像“mac 下载坏了”。

02:35Z 的一次发布重跑补齐了 `latest-mac.yml` + arm64 dmg，事故自行恢复。

## 时间线

| 时间（UTC） | 事件 | 证据 |
|------|------|------|
| 10-28 22:5x | Linux / Windows 构建完成 | R2 `last-modified` 23:00:4x |
| 10-28 23:00:55 | `latest.yml`、`latest-linux.yml` 上线 R2 | R2 `last-modified` |
| 10-28 23:01:42 | GitHub Release v0.4.231 发布，**资产只有 linux + windows** | GitHub API `published_at`、各资产 `created_at` |
| 10-28 23:10:45 | mac 侧 `latest-mac.yml` 生成 | 文件内 `releaseDate` |
| 10-28 23:22:42 | `publish-mac` 第 1 次尝试开始 | Actions job `started_at` |
| 10-28 23:24:07 | `arm64.zip` / `x64.zip` / `x64.dmg` 进 R2，**arm64.dmg 上传失败** | R2 `last-modified` |
| 10-28 23:24:14 | `publish-mac` 第 1 次尝试失败，整个 job 只跑了 92 秒 | Actions job `completed_at` |
| 10-28 23:24:07 → 10-29 02:35:51 | **`arm64.dmg` 在 feed 里，但 CDN 上不存在 → 404** | feed 内容 vs R2 `last-modified` |
| 10-29 02:30:37 | 整个 Release run 重跑（`run_attempt=2`），`publish-mac` 重新执行 | Actions `run_attempt`、job `started_at` |
| 10-29 02:35:50 | `latest-mac.yml` 重新写入 R2 | R2 `last-modified` |
| 10-29 02:35:54 | arm64 dmg 上线 R2；全部 mac 资产首次出现在 GitHub Release | R2 `last-modified`；GitHub `created_at` |
| 10-29 11:5x（本地） | 修复验证：arm64 dmg 200、508681255 字节、sha512 与 feed 一致、dmg 可挂载、`spctl` 公证通过 | 手动核对 |

> 注意：release 进行中 `latest.yml`(0.4.232) 与 `latest-mac.yml`(0.4.231) 版本不一致是**设计如此**（win/linux 腿先发，mac 腿约 50 分钟后跟上）。这不是事故，任何“三份 feed 版本必须一致”的检查只能在 mac 腿末尾执行。

## 根因分析

### 问题 1：publish 腿静默接受“产物缺失”

`publish-platform.yml` 合并产物时每一行都以 `|| true` 结尾：

```yaml
# 问题代码
cp dist-artifacts/build-mac-arm64/*.dmg dist-electron/ 2>/dev/null || true
```

arm64 dmg 没进 `dist-electron/` 时，这一步既没有报错也没有日志。随后合并出的 `latest-mac.yml` 仍然把两条架构的 `files:` 拼在一起（`ARM64_FILES` + `X64_FILES`），于是 feed 承诺了一个根本不存在的文件。

### 问题 2：上传顺序不确定 + 单文件失败不回滚，feed 先于产物上线

```yaml
# 问题代码
ls dist-electron/ | xargs -P 4 -I {} sh -c 'aws s3 cp ...'
```

`ls` 的字典序让 `.yml` 与安装包混在一起并发上传。第 1 次 `publish-mac` 只跑了 92 秒：其中 arm64 dmg 的 `aws s3 cp` 失败（xargs 因此返回 123、步骤失败、job 在 23:24:14 终止），但**另外三个 mac 文件与 feed 已经在同一批并发上传里落地了**。于是 job 失败也没能阻止坏 feed 对外可见——失败发生在上传过程中，而不是上传之后。

这正是“产物先传、feed 最后传”的价值：任何产物上传失败都必须发生在 feed 写入之前。

### 问题 3：GitHub Release 资产缺失不留痕

`softprops/action-gh-release` 的 `files:` 是 glob，匹配不到就少传一个资产，不会失败。v0.4.231 的 Release 在 23:01 发布时没有任何 mac 资产，直到 02:35 重跑才补上，过程中没有一步检查“这次该有的资产到了没有”。

### 问题 4：发布后没有回读校验

整条链路里没有一步去公开域名 HEAD 一下 feed 里列出的每个 url。产物大小、可下载性、feed 承诺三者从未被对照过——这也是为什么问题只能由用户发现。

## 修复

### 1. 官网按钮不再依赖 feed 才能点击（`website/index.html`）

原实现里按钮是 `href="javascript:void(0)"` + `pointer-events: none`，必须等 `updates.alma.now` 的三份 yml 全部返回才变成真链接；`fetch` 没有超时，请求挂住时按钮永久“灰着、点了没反应”。现改为：

- 六个按钮的静态 `href` 直接指向 `alma-releases/releases/latest`，无 JS 也能点；
- 去掉 `pointer-events: none`（保留 dim + `cursor: progress`）；
- 三份 feed 改为 `Promise.allSettled`，单平台 feed 挂掉不影响 mac；
- 8 秒 `AbortController` 超时；
- `finally` 强制清 `data-loading`，保证按钮一定恢复可点。

> 这一类加固只解决“请求挂住”；当 feed 诚实地指向一个不存在的文件时，官网只能把用户送到 404——所以真正的修复在发布链路。

### 2. 发布链路四道闸门（`alma-releases` 的 `publish-platform.yml`）

1. **上传前对齐 feed**：解析每份 `latest-*.yml` 的 `files:` 块（只认该块，`releaseNotes` 是缩进块标量，其中的 `- url:` 行不能算产物），要求每个 url 都在 `dist-electron/` 里且非空，否则 `exit 1`；
2. **产物先传、feed 后传**：拆成两批 `xargs`，安装包并发上传完成（任一失败即整步失败）后才上传 `.yml`；
3. **上传后回读公开域名**：逐个文件 `HEAD https://updates.alma.now/<name>`，断言 `200` 且 `Content-Length` 等于本地 `stat` 字节数，最多重试 5 次；
4. **校验 GitHub Release 资产**：`Create Release` 之后用 `gh api` 拉资产列表，断言每个待发文件都在且 size 一致；
5. **公告前全平台收敛检查**（mac 腿，`announce: true`）：从公开域名拉 `latest.yml` / `latest-mac.yml` / `latest-linux.yml` / `latest-linux-arm64.yml`，要求每份 feed 的 `version:` 都是本次版本，且每个 `files:` 条目 `HEAD` 返回 200 且字节数与 feed 自报的 `size:` 一致，不通过就不发 Discord 公告。

### 3. 可复用的校验脚本（本仓库）

`electron/release-feed.ts`（纯函数，12 个单测）+ `scripts/verify-release-feed.ts` CLI：

```bash
pnpm verify:release                          # 校验线上 feed 与 CDN
pnpm verify:release -- --version 0.4.231     # 同时断言版本
pnpm verify:release -- --local-dir dist-electron   # 上传前校验暂存目录
```

## 用户影响

- 窗口期内点击官网 macOS（Apple Silicon）下载的用户得到 404，无法安装；
- 窗口期内 macOS 客户端的自动更新检查会拿到不存在的产物，更新失败；
- Intel 用户、Windows、Linux 用户不受影响；
- 02:35Z 重跑后恢复，最终产物与 feed 的 sha512 一致，未出现损坏安装包。

## 经验教训

1. **feed 是承诺，不是状态播报。** 只要它对外可见，客户端就会按它取文件；上传顺序必须是“产物 → feed”。
2. **`|| true` 在发布链路里等于静默丢包。** 发布脚本里的每一步 `|| true` 都要问一句“这一步失败时，谁会知道？”
3. **glob 型上传（`files:` / `*.dmg`）不会因为没匹配到而失败**，必须在之后核对“该到的都到了”。
4. **发布完成需要回读公开域名**，而不是只看 CI 绿灯和 `aws s3 cp` 退出码。
5. **校验要解析结构，不要 grep 文本。** YAML 的块标量会把任意内容当作缩进行的字面值，用正则捞 `- url:` 会误判（本次在本机复现过这个误判，已改为限定 `files:` 块）。
6. 官网按钮这类关键入口，**静态可用性应当先于动态增强**：先能下载，再追求“直链到最新版本”。

## 预防措施

### 已落地

- [x] `publish-platform.yml` 上传前 feed ↔ 暂存产物对齐检查
- [x] 上传顺序：产物先、feed 后；产物上传失败则 feed 不上传
- [x] 上传后公开域名 `HEAD` 回读 + size 校验（5 次重试）
- [x] GitHub Release 资产存在性 + size 校验
- [x] `electron/release-feed.ts` + `scripts/verify-release-feed.ts` + `pnpm verify:release`
- [x] 官网下载按钮静态 fallback + 8s 超时 + `allSettled` + `finally` 复原
- [x] mac 腿在发公告前做全平台收敛检查（四份 feed 版本一致 + 逐个 url 回读 200 与 size），不通过则拒绝公告

### 待办

- [ ] 把 `pnpm verify:release` 接进发布后的人工验收清单（与 `postmortem/231` 的“独立核对下载资源”条目合并）
- [ ] 评估在官网加一次轻量 `HEAD` 探测（仅对当前架构按钮），把“feed 承诺了不存在的文件”也挡在用户之前

## 相关文档

- `postmortem/231-v0440-release-scope-and-gates.md` — 发布门禁与独立核对下载资源的既有约定
- `postmortem/026-build-ci-crossplatform.md` — 跨平台构建流水线
- `website/index.html` — 下载区块与 feed 解析
- `electron/release-feed.ts` — feed 解析与校验实现
