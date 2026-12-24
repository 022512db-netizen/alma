# Postmortem: 网站文档部署路由与产物清理

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-137 |
| **严重级别** | P2 - 高优先级（功能可用性受损，主站部分路径持续不可访问） |
| **影响范围** | 所有访问 `alma.now/docs` 与 `alma.now/docs/*` 文档页面的用户；网站文档发布链路与 Cloudflare Workers 静态资源部署流程 |
| **发生时间** | 2026-05-29 ~ 2026-05-30 |
| **持续时间** | 约 14 小时 7 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故表现为网站文档路径 `/docs/*` 在部署后反复出现 404，且问题具有“部署看似成功、实际很快失效”的特征。最初判断是静态资源上传异常：`website/` 同时作为 Wrangler 的 `[assets]` 目录和 VitePress 源码目录，导致部署时将 `docs-src/` 及其 `node_modules` 一并上传，生成了远超实际所需的资源清单，增加了部署不稳定性。第一阶段修复通过在部署前显式删除 `website/docs-src`，将资源数量从约 5461 个降至约 332 个，解决了“资源清单膨胀”问题。

但随后发现这并非根本原因。真正导致文档持续失效的是：另一个独立的发布流水线也在向同一个 Cloudflare Worker `alma` 部署一个**不包含 docs 内容**的版本，并在本仓库网站部署后约 2 分钟内覆盖上线。结果是，本仓库即使成功发布了文档，`/docs/*` 仍会被后续的“无文档版本”覆盖，最终对外表现为文档再次 404。最终修复通过引入独立的 `alma-docs` Worker，并使用更具体的 Workers Route 绑定 `alma.now/docs` 与 `alma.now/docs/*`，从架构上将文档子树与 apex 站点 Worker 解耦，彻底消除了跨流水线相互覆盖的问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-29 | fix(deploy-website): prune VitePress source from assets dir before deploy | `d1b64da0` |
| 2026-05-30 | fix(deploy-website): isolate docs on dedicated `alma-docs` worker via route | `32f16740` |

## 根因分析

### 问题 1: 将 VitePress 源码目录与部署资产目录复用，导致部署清单膨胀且不稳定

**文件**: `.github/workflows/deploy-website.yml`

**问题**：CI 中 `website/` 目录既承载最终对外发布的静态资源，又包含 `docs-src/` 这类构建输入目录。由于 `docs-src/` 下还包含 VitePress 源码及其 `node_modules`，Wrangler 在扫描 `[assets]` 目录时会把这些无关文件一并纳入部署清单。结果是每次部署都上传大量与线上服务无关的文件，显著增大 manifest 和上传耗时，增加边缘资源同步失败或延迟的概率，进而导致 `/docs/*` 在“看似成功”的部署后仍返回 404。

```typescript
// 问题代码
-            - name: Deploy to Cloudflare Workers
-              env:
-                  CLOUDFLARE_API_TOKEN: ${{ secrets.CLOUDFLARE_API_TOKEN }}
-                  CLOUDFLARE_ACCOUNT_ID: ${{ secrets.CLOUDFLARE_ACCOUNT_ID }}
-              run: npx --yes wrangler@latest deploy
```

**修复**：在部署前增加显式清理步骤，直接删除 `website/docs-src`，确保 `[assets]` 目录只包含真正应该发布的站点内容。由于文档构建产物位于 `website/docs/`，并不在 `docs-src` 子目录中，因此该清理不会误删最终文档输出。

```typescript
// 修复代码
+            # The VitePress source + its node_modules live inside website/,
+            # which is also the wrangler [assets] directory. Once built, the
+            # source is dead weight: it added ~4500 files to the asset
+            # manifest (mostly docs-src/node_modules), and that bloated upload
+            # was unreliable enough that /docs/* served 404 after deploy.
+            # .assetsignore does NOT work for [assets] in this wrangler setup
+            # (patterns are silently ignored), so prune the source explicitly.
+            # website/docs/ is the build output and is NOT under docs-src, so
+            # it survives this removal.
+            - name: Prune build inputs from assets directory
+              run: rm -rf website/docs-src
+
+            - name: Deploy to Cloudflare Workers
+              env:
+                  CLOUDFLARE_API_TOKEN: ${{ secrets.CLOUDFLARE_API_TOKEN }}
+                  CLOUDFLARE_ACCOUNT_ID: ${{ secrets.CLOUDFLARE_ACCOUNT_ID }}
+              run: npx --yes wrangler@latest deploy
```

---

### 问题 2: 依赖 `.assetsignore` 进行 `[assets]` 目录排除，但该机制在当前 Wrangler 部署场景中未生效

**文件**: `website/.assetsignore`

**问题**：原方案试图通过 `.assetsignore` 排除 `docs-src/`，但在当前 Cloudflare Wrangler `[assets]` 配置下，该忽略规则实际上没有生效。提交信息明确指出，经 dry-run 验证，无论如何修改 `.assetsignore`，Wrangler 统计到的文件数都不变。这意味着团队此前依赖了一个“看似存在但实际无效”的过滤手段，导致问题长期未被根本解决。

```typescript
// 问题代码
-# docs-src/ is the VitePress source + node_modules — build input, not output.
-# The built docs land in docs/ at CI time and are what should ship.
-docs-src/
```

**修复**：删除这份无效配置，不再依赖工具的隐式忽略行为，而是改为在 CI 中使用 `rm -rf website/docs-src` 做显式、可验证的清理。

```typescript
// 修复代码
+// 文件已删除，不再依赖 .assetsignore 过滤 assets
```

---

### 问题 3: 文档与主站共用同一个 Worker，导致外部流水线可覆盖 `/docs/*`

**文件**: `wrangler-docs.toml`

**问题**：更深层的根因不是资源清单过大，而是**部署目标隔离不足**。主站与文档共用同一个 Cloudflare Worker `alma`。另一个独立流水线持续向该 Worker 发布仅包含 landing page 的版本，覆盖了本仓库稍早发布的含文档版本。由于 `/docs/*` 也由同一个 Worker 承载，只要其他流水线部署一个“无文档资产”的版本，文档路径就会被直接打回 404。这是典型的“共享发布目标被多源写入”的架构问题。

```typescript
// 问题代码
-// 无独立 docs worker 配置，docs 与 apex 共用 wrangler.toml 指向的同一 Worker
```

**修复**：新增独立的 `wrangler-docs.toml`，创建专用 Worker `alma-docs`，并通过更具体的 Workers Routes 接管 `alma.now/docs` 与 `alma.now/docs/*`。由于子路径路由优先级高于 apex custom-domain，文档流量将始终进入 `alma-docs`，从而不再受任何对 `alma` 的后续覆盖发布影响。

```typescript
// 修复代码
+name = "alma-docs"
+compatibility_date = "2024-12-01"
+workers_dev = false
+
+[assets]
+directory = "docs-publish"
+
+[[routes]]
+pattern = "alma.now/docs/*"
+zone_name = "alma.now"
+
+[[routes]]
+pattern = "alma.now/docs"
+zone_name = "alma.now"
```

---

### 问题 4: 部署产物未按服务边界分离，导致 apex 与 docs 发布相互耦合

**文件**: `.github/workflows/deploy-website.yml`

**问题**：在原始流程中，文档产物与主站产物都依附在同一套目录结构和同一次 Worker 部署中，没有清晰的“发布边界”。即使清理掉 `docs-src/`，只要 apex Worker 被其他系统覆盖，文档仍会一起丢失。这说明问题不仅是“上传了太多文件”，更是“没有为文档建立独立、最小化、可验证的发布工件”。

```typescript
// 问题代码
-            # The VitePress source + its node_modules live inside website/,
-            # which is also the wrangler [assets] directory. Once built, the
-            # source is dead weight: it added ~4500 files to the asset
-            # manifest (mostly docs-src/node_modules), and that bloated upload
-            # was unreliable enough that /docs/* served 404 after deploy.
-            # .assetsignore does NOT work for [assets] in this wrangler setup
-            # (patterns are silently ignored), so prune the source explicitly.
-            # website/docs/ is the build output and is NOT under docs-src, so
-            # it survives this removal.
-            - name: Prune build inputs from assets directory
-              run: rm -rf website/docs-src
-
-            - name: Deploy to Cloudflare Workers
-              env:
-                  CLOUDFLARE_API_TOKEN: ${{ secrets.CLOUDFLARE_API_TOKEN }}
-                  CLOUDFLARE_ACCOUNT_ID: ${{ secrets.CLOUDFLARE_ACCOUNT_ID }}
-              run: npx --yes wrangler@latest deploy
```

**修复**：在 CI 中新增 `docs-publish/` 作为独立的文档发布目录，仅复制 `website/docs/` 到 `docs-publish/docs/`，使 docs Worker 的 assets 清单保持最小、可预测、与 apex 完全隔离。同时保留 apex Worker 的独立部署流程。

```typescript
// 修复代码
+            # Stage the docs build into a clean publish dir for the dedicated
+            # docs worker (see wrangler-docs.toml). The `docs/` subdir is
+            # intentional: `[assets] directory = docs-publish` + URL `/docs/x`
+            # resolves to `docs-publish/docs/x`. Tiny, deterministic manifest.
+            - name: Stage docs for alma-docs worker
+              run: |
+                  mkdir -p docs-publish/docs
+                  cp -R website/docs/. docs-publish/docs/
+
+            # The VitePress source + its node_modules live inside website/,
+            # which is also the wrangler [assets] directory for the apex
+            # worker. Prune the source so the apex manifest is small and
+            # deterministic. (.assetsignore is silently ignored for [assets]
+            # in this wrangler setup, so we prune explicitly.)
+            - name: Prune build inputs from apex assets directory
+              run: rm -rf website/docs-src
+
+            # Apex worker (alma) — serves the landing page at alma.now/. It
+            # may also still contain /docs/, but the alma-docs worker's
+            # Workers route (alma.now/docs/*) takes precedence, so the docs
+            # subtree is immune to anything else that deploys to `alma`.
+            - name: Deploy apex (alma) to Cloudflare Workers
+              env:
+                  CLOUDFLARE_API_TOKEN: ${{ secrets.CLOUDFLARE_API_TOKEN }}
+                  CLOUDFLARE_ACCOUNT_ID: ${{ secrets.CLOUDFLARE_ACCOUNT_ID }}
+              run: npx --yes wrangler@latest deploy
+
+            # Docs worker (alma-docs) — dedicated worker bound to
+            # alma.now/docs/* via Workers Route. Isolating docs here is
+            # what makes /docs/ survive when something redeploys `alma`
+            # with a docs-less payload — the real recurring root cause.
+            - name: Deploy docs (alma-docs) to Cloudflare Workers
+              env:
+                  CLOUDFLARE_API_TOKEN: ${{ secrets.CLOUDFLARE_API_TOKEN }}
+                  CLOUDFLARE_ACCOUNT_ID: ${{ secrets.CLOUDFLARE_ACCOUNT_ID }}
+              run: npx --yes wrangler@latest deploy -c wrangler-docs.toml
```

---

### 问题 5: 部署验证对重定向不兼容，可能将健康路径误判为异常

**文件**: `.github/workflows/deploy-website.yml`

**问题**：原 smoke test 使用 `curl` 直接检查 HTTP 状态码，但不跟随重定向。如果文档页面采用 `.html` 到 clean URL 的 307 跳转，那么即使页面实际可用，检查脚本也可能把中间跳转视为失败，造成告警误差，并降低排障效率。

```typescript
// 问题代码
-                      code=$(curl -sS -o /dev/null -w "%{http_code}" "$url?cb=$RANDOM" || echo 000)
```

**修复**：将 smoke test 改为 `curl -L`，跟随重定向，只对最终响应状态做判断，避免把正常的 `.html`→clean URL 跳转误判为异常。同时此前还将等待上限从 180 秒调整为 240 秒，以覆盖 Cloudflare 边缘 manifest 传播延迟。

```typescript
// 修复代码
+                      # Follow redirects (-L): /docs/foo.html → 307 →
+                      # /docs/foo is healthy, only the final body matters.
+                      code=$(curl -sSL -o /dev/null -w "%{http_code}" "$url?cb=$RANDOM" || echo 000)
```

以及上一阶段对等待时间的修正：

```typescript
// 问题代码
-                        echo "❌ $url still $code after 180s — manifest may not have propagated"

// 修复代码
+                        echo "❌ $url still $code after 240s — manifest may not have propagated"
```

---

### 问题 6: 缺少对新增发布工件目录的仓库忽略规则，可能污染工作区与提交流程

**文件**: `.gitignore`

**问题**：引入独立的 `docs-publish/` 目录后，如果不显式加入 `.gitignore`，CI 生成的中间产物可能出现在开发者本地工作区中，干扰提交、审查和构建一致性。

```typescript
// 问题代码
-website/docs/
```

**修复**：将 `docs-publish/` 加入忽略列表，明确其为 CI 构建产物而非源码内容。

```typescript
// 修复代码
+website/docs/
+docs-publish/
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `d1b64da0` | fix(deploy-website): prune VitePress source from assets dir before deploy |
| `32f16740` | fix(deploy-website): isolate docs on dedicated `alma-docs` worker via route |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **文档不可访问** | 高 | 访问 `alma.now/docs` 或深层文档页时返回 404 |
| **部署结果不稳定** | 高 | CI 显示部署成功，但文档可能在数分钟内再次失效 |
| **发布可信度下降** | 中 | 团队难以从“绿色部署”判断文档是否真正上线 |
| **排障复杂度上升** | 中 | 表面现象像是资源同步慢，实际是后续部署覆盖，误导排查方向 |
| **边缘验证误报** | 低 | smoke test 未跟随重定向时，可能将健康页面误判为异常 |

## 经验教训

### 1. 构建输入与发布输出必须物理隔离

把源码目录、依赖目录和最终静态资源放在同一个 assets 根目录下，会让部署系统难以区分“应发布内容”和“构建中间物”。即使功能暂时可用，也会为后续扩展、缓存传播和排障埋下隐患。

**行动项**: 所有静态站点部署流程统一采用“独立 publish 目录”模式，禁止直接以源码根目录作为最终 assets 根目录。

### 2. 不要依赖未经验证的忽略机制作为关键控制手段

`.assetsignore` 在当前 Wrangler `[assets]` 场景下未按预期工作，但由于缺少文件计数、manifest 比较等验证手段，该错误假设长期存在。关键发布控制不能建立在“工具大概率会这么做”的前提上。

**行动项**: 为部署流程增加构建后资产数量校验与 dry-run 基线比对，任何忽略规则都必须通过自动化验证。

### 3. 共享部署目标会引入跨流水线覆盖风险

多个系统向同一个 Worker 发布内容，本质上属于共享可变状态。只要没有清晰的所有权边界和路径级隔离，任一流水线都可能破坏另一方的线上行为。本次事故的真正根因就是发布目标未隔离，而不是单纯的文件过多。

**行动项**: 按服务边界、路径边界拆分 Worker/Route 所有权，禁止多个独立流水线无约束地共享同一个线上发布目标。

### 4. 健康检查必须贴近真实用户访问路径

如果用户访问过程中会经历 307/308 等正常跳转，那么健康检查也必须覆盖这些行为。否则检查系统看到的不是“用户真实体验”，而只是“中间链路的一段响应”。

**行动项**: 所有文档与静态站点 smoke test 统一使用最终落地 URL 检查，必要时显式跟随跳转并验证 body 特征。

## 预防措施

### 短期
- [ ] 为 `deploy-website` 工作流增加部署前资产文件数统计与阈值告警，防止无关目录再次进入 manifest
- [ ] 为 Cloudflare Worker 部署增加版本来源审计，记录每次上线版本对应的仓库与流水线
- [ ] 在 CI 中对 `alma.now/docs`、`alma.now/docs/` 及至少一个深层页面执行 smoke test，并保留响应头与最终 URL 日志
- [ ] 为 `wrangler` dry-run 或等价检查建立基线，对比 assets 数量和关键路径映射是否异常

### 长期
- [ ] 将主站与文档站的部署架构彻底标准化为独立 Worker、独立发布目录、独立路由所有权
- [ ] 建立跨仓库/跨流水线的 Cloudflare 资源所有权清单，避免多个项目无意识共享同一 Worker
- [ ] 引入发布后外部探测与版本回溯机制，当 `/docs/*` 被覆盖时能自动识别覆盖来源
- [ ] 沉淀静态站点部署规范：构建输入、构建输出、发布工件、健康检查、回滚策略统一模板化

## 相关文档

- `.github/workflows/deploy-website.yml` - 网站与文档的 CI 构建、清理、发布及 smoke test 流程
- `website/.assetsignore` - 已删除的无效 assets 忽略配置
- `wrangler-docs.toml` - 新增的独立文档 Worker 配置与 `/docs/*` 路由绑定
- `.gitignore` - CI 文档发布产物 `docs-publish/` 的忽略规则