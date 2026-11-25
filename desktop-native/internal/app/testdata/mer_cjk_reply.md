当前目录 `/Users/me/workspace/projects/naive-ai` 下 6 个仓库此前均已克隆，本次已对全部仓库执行 `git fetch --all` 并将干净分支 fast-forward 拉取至最新提交（其中 `data-center`、`nv-model-gateway`、`gateway-log-center` 已更新至 2026-11-24/25 最新代码）。

---

## 一、仓库状态与规模总览

| 仓库 | 本地分支 @ 最新提交 | 关键并行开发分支（未合入 main） | 技术栈 | 代码规模 (LOC) | 体系定位 |
|---|---|---|---|---|---|
| [data-center](file:///Users/me/workspace/projects/naive-ai/data-center) | `main` @ `884558d6` (2026-11-24) | `origin/v2-gateway-dev` (11-25，配额/Key/日志中心切流) | Go 1.26 + Vue 3 (Vben/AntDV) + PG + Redis | ~29.5万 | **控制面中枢**：节点/Pod/账号/代理/授权/配额与计价投影 |
| [CRS](file:///Users/me/workspace/projects/naive-ai/CRS) | `dingchenglin-dev` @ `091a78753` (11-10) | `origin/main` 仅为空初始提交，`dingchenglin-dev` 为主线 | Go 1.26 (Gin/Ent) + Vue 3 + PG + Redis | ~142.0万 | **旧版一体化网关**：基于开源 Sub2API 深度魔改 |
| [nv-model-gateway](file:///Users/me/workspace/projects/naive-ai/nv-model-gateway) | `main` @ `9d9d3e2` (2026-11-25) | — | Go 1.26 + Redis Lua + Kafka | ~11.2万 | **新版无状态数据面网关**：鉴权/准入/IR/调度/结算/上报 |
| [pod-quay](file:///Users/me/workspace/projects/naive-ai/pod-quay) | `main` @ `33cf99f` (2026-11-20) | `Dchenglin/codex-ws-gateway`、`Dchenglin/antigravity-pod-acp`、`claude_261009`、`claude/unify-status-codes-and-pod-reports` | Go 1.22 + Rust (`codex-relay`) + Docker/K8s | ~4.2万 (`main`) | **多形态反代数据面**：Codex / 部分 Claude / 反重力 ACP |
| [cc2api](file:///Users/me/workspace/projects/naive-ai/cc2api) | `main` @ `48baa5f` (v3.0.4, 11-17) | `origin/xinhui` (+1.46万行，接入 DC / 管理接口 / 强类型错误) | Python (FastAPI/SQLite) + Docker + Node.js/PTY | ~3.2万 (`main`) | **Claude 账号池与多内核容器运行时** |
| [gateway-log-center](file:///Users/me/workspace/projects/naive-ai/gateway-log-center) | `codex/phase1-implementation` @ `19fdfab` (11-24) | `origin/main` 仅含初版文档，一期全量实现在当前分支 | Go 1.26 + 腾讯云 CKafka / CLS / COS / TKE | ~2.7万 | **新版日志与账单审计中心**（替代 ES `pod-quay-cache-logs-*`） |

---

## 二、全局演进与端到端架构

这 6 个仓库构成了一套完整的 **商业级多订阅账号反代与统一模型分发平台**，当前正处于从 **V1 单体架构（CRS/Sub2API + ES）** 向 **V2 解耦架构（DC 控制面 + nv-model-gateway 无状态网关 + 多协议反代池 + CKafka/CLS/COS 日志中心）** 切换的临界点（最新联调确认单日期为 `2026-11-25`）。

```mermaid
flowchart TB
  Client["下游客户端 (Codex / Claude Code / OpenAI & Anthropic SDK)"]

  subgraph V1["V1 旧链路（逐步下线 / 反重力仍在承接）"]
    CRS["CRS (Sub2API 深度魔改)\n鉴权+支付+调度+代理+前端一体"]
    ES[("Elasticsearch\npod-quay-cache-logs-*")]
  end

  subgraph V2["V2 新一代解耦架构（开发中 / 切流联调中）"]
    GW["nv-model-gateway\n无状态数据面网关 (HTTP/2 SSE & WS v2)"]
    DC["data-center (vps-dc)\n控制面 + 运营后台 + 配额/Key/模型目录写方"]
    QRedis[("配额 Redis (DC写 / GW只读Lua)\nKey/用户/组/模型/余额/RPM")]
    SRedis[("调度 Redis (GW共享)\n会话/粘性/占位/冷却/续接")]
    DCRedis[("DC主 Redis\n热观测/账号限额/Key分组绑定")]
    PG[("PostgreSQL\n资源归属/意图/证明")]

    subgraph LogCenter["gateway-log-center (腾讯云)"]
      Kafka["CKafka\ncall / billing / runtime / payload"]
      CLS["CLS 原生订阅\n实时检索 + SQL 聚合"]
      Archiver["cmd/archive (Go)\ngzip + summary.json"]
      COS[("COS 冷归档\n请求正文 + 定时报表")]
      StatsAPI["cmd/stats\n/v1/data-center/events & 统计API"]
    end
  end

  subgraph Proxies["反代数据面集群（一账号一独享出口/持久化身份）"]
    CodexPod["pod-quay / codex-ws-gateway\nCodex 反代 (官方Rust relay / app-server / HTTP)"]
    CCPool["cc2api (xinhui)\nClaude 账号池 (Native / Patched / TUI-in-PTY)"]
    ClaudeGW["pod-quay (claude_261009)\nGo Claude 网关 (直通身份重写 / CLI)"]
    AgyPod["pod-quay (antigravity-pod-acp)\n反重力 ACP + MCP 工具桥 (agy 1.5.5)"]
    ExtProv["外部 API Provider\nDeepSeek / OpenRouter"]
  end

  Client --> GW
  Client -.-> CRS

  GW -->|只读配额/扣费Lua| QRedis
  GW -->|调度共享状态| SRedis
  GW -->|feed长轮询 / key-lookup / 事件回报| DC
  GW -->|读账号限额与Key分组| DCRedis

  DC --> PG
  DC --> DCRedis
  DC -->|投影写入| QRedis
  DC <-->|"ACP WS (vps-agent.v2)\n心跳/代理/授权URL/调度控制"| CodexPod
  DC <-->|"每账号独立注册为 claude_code 设备"| CCPool
  DC <-->|ACP WS| AgyPod
  DC -->|增量拉取明细取代ES| StatsAPI

  GW -->|HTTP/2 SSE & WS v2| CodexPod
  GW -->|Anthropic Messages SSE| CCPool
  GW -->|Anthropic Messages| ClaudeGW
  GW -->|Responses API| ExtProv
  CRS -->|Sub2API v0.2.23| AgyPod
  CodexPod -.->|旧缓存/调用日志| ES

  GW -->|直投Kafka + 本地Spool| Kafka
  Kafka -->|call/billing/runtime| CLS
  Kafka -->|payload| Archiver --> COS
  CLS --> StatsAPI
```

### 核心架构代际跃迁（V1 → V2）

1. **职责彻底解耦**：V1 的 `CRS` 把“账号池、代理管理、支付计费、协议转发、Web 后台、观测”全揉进一个 142 万行单体；V2 拆成 **DC（唯一控制面与写方） + `nv-model-gateway`（只读投影的无状态数据面） + `pod-quay`/`cc2api`（账号隔离与反风控数据面） + `gateway-log-center`（异步日志/计费审计）**。
2. **数据面零凭据外泄**：在 `codex-ws-gateway`（Rust relay）与 `cc2api` 中，上游订阅账号的 OAuth `access_token`/`refresh_token` 严格不出反代节点，网关只持有 DC 动态下发的 `relay key`。
3. **存储与通信边界清晰**：PG 管强一致归属与意图，Redis 分离为“DC 热观测/Key 分组”、“DC→GW 配额投影（Lua Fail-Closed）”和“GW 调度共享态”；日志完全放弃 HTTP 同步写和 ES 旁路，改为直投 CKafka。

---

## 三、六个项目深度剖析

### 1. `data-center`（控制中心 / `vps-dc`）

- **入口与文档**：[README.md](file:///Users/me/workspace/projects/naive-ai/data-center/README.md)、[docs/README.md](file:///Users/me/workspace/projects/naive-ai/data-center/docs/README.md)、[agent-control-protocol.md](file:///Users/me/workspace/projects/naive-ai/data-center/docs/spec/agent-control-protocol.md)、[client-assembly-pipeline.md](file:///Users/me/workspace/projects/naive-ai/data-center/docs/spec/client-assembly-pipeline.md)
- **核心领域模型**：采用三层资源树 `Host → Pod (agent_id) → Client (client_id)`，同一个 Pod 内按 `(agent_id, client_type)` 区分客户端，当前注册表支持 `codex`、`claude_code`、`gemini_cli`、`antigravity`（见 [clienttype.go](file:///Users/me/workspace/projects/naive-ai/data-center/pkg/protocol/clienttype.go)）。**代理绑定、授权 URL、账号绑定全部独占到 `client_id` 级别**，而非 Host 级别。
- **核心状态机与决策分离**：
  - 严格区分 **观测（Observation，节点心跳实际汇报）**、**意图（Intent，管理员下发要求）**、**证明（Proof，指令投递/执行回执）** 三类事实。
  - 核心链路为：`设备连接 → 接纳心跳事实 (owner/boot/seq/freshness 屏障) → SnapshotProvider 汇集统一快照 → Evaluator 计算展示状态 → ActionPolicy 判定动作准入 → 锁内复核执行`。
  - 明确解耦 `在线 ≠ 心跳有效 ≠ ready ≠ schedulable`，避免经典的控制面“脑裂误调度”。
- **录入装配流水线（Enroll Assembly）**：以 `client_id` 为唯一装配键，按顺序原子化编排 `空闲槽位 → 绑定独享住宅代理 → 申请授权 URL（强制先有生效代理，避免登录与推理出口不一致）→ 登录观测/账号自动纳管`，且在授权 URL 有效窗内锁定代理禁止换绑。
- **V2 演进（`origin/v2-gateway-dev`，2026-11-25 仍在高速迭代）**：
  - DC 正在全面接管原 CRS 的运营控制面：新增 `internal/quota`、`internal/gwkey`、`internal/gwaccount`、`internal/delivery`、`internal/usage` 等模块。
  - 签发 `nvk-` 网关 API Key（已下线 `sk-nv-`），Key 绑定 **API Key 分组（决定可调度账号集合与优先级 `vps:gw:group:{id}:accounts`）** 与 **模型权限集合（`nvgw:kmodels`）**，通过 Lua 函数库（v4）把用户/组/Key/模型目录与单价投影到配额 Redis 供 `nv-model-gateway` 只读消费。
  - 正在推进停读 ES `pod-quay-cache-logs-*`，改为后台增量拉取 `gateway-log-center` 的 `/v1/data-center/events`。

---

### 2. `CRS`（旧版统一网关 — 基于 Sub2API 魔改）

- **入口与文档**：[PROJECT_DOC.md](file:///Users/me/workspace/projects/naive-ai/CRS/docs/PROJECT_DOC.md)、[SCHEDULING_FLOW_AND_CONCURRENCY_ANALYSIS.md](file:///Users/me/workspace/projects/naive-ai/CRS/docs/SCHEDULING_FLOW_AND_CONCURRENCY_ANALYSIS.md)、[force-sticky-virtual-group-scheduling.md](file:///Users/me/workspace/projects/naive-ai/CRS/docs/virtual-group/force-sticky-virtual-group-scheduling.md)、[OPENAI_GROUP_SWITCH_CLEANUP.md](file:///Users/me/workspace/projects/naive-ai/CRS/docs/OPENAI_GROUP_SWITCH_CLEANUP.md)
- **定位与改造内容**：基于 `github.com/Wei-Shaw/sub2api` 的全功能网关（内置用户、API Key、余额/订阅、支付宝/微信/Stripe/易支付、管理后台、多平台转发）。`naiveai-team` 在 `dingchenglin-dev` 上做了大量高复杂度生产定制：
  1. **强制粘性组与虚拟组调度（Virtual Group & Force-Sticky）**：通过 Preamble 接受/Spool 缓冲边界、Owner CAS、Busy-Cooling 准入与静默上游熔断（见 `openspec/changes/virtual-group-*`），实现在首个有效业务事件交付前可安全回退并重绑。
  2. **组级换号清理（Account Switch Cleanup）**：当会话被迫从账号 A 切到账号 B 时，基于策略修订号与 Redis 租约剥离上一个账号生成的加密推理/专有字段，防止跨号污染触发上游 400 或风控。
  3. **OpenAI Codex 深度适配**：身份收敛、Header/Body 一致性校验、Ticket Cookie、Native WebSocket/SSE 加速、压缩后自动重放（compacted auto-replay），以及将 `intel_probe`（降智探测）结果自动路由到不同分组。
  4. **多平台支持**：除 OpenAI/Claude/Gemini 外，还包含 Antigravity（`/antigravity/*`）、Sora、Grok、异步批量生图与合规审计。
- **架构瓶颈（催生 `nv-model-gateway` 的根本原因）**：
  - 如 [SCHEDULING_FLOW_AND_CONCURRENCY_ANALYSIS.md](file:///Users/me/workspace/projects/naive-ai/CRS/docs/SCHEDULING_FLOW_AND_CONCURRENCY_ANALYSIS.md) 所述，Handler 热路径在抢占账号槽位前先占住用户并发槽位，热点账号拥塞会级联打满用户配额；Redis 调度快照与 DB 回源存在热点抖动；142 万行代码与上游 Sub2API 耦合过深，难以独立演进控制面与计费审计。

---

### 3. `nv-model-gateway`（新版统一网关）

- **入口与文档**：[README.md](file:///Users/me/workspace/projects/naive-ai/nv-model-gateway/README.md)、[architecture.md](file:///Users/me/workspace/projects/naive-ai/nv-model-gateway/docs/architecture.md)、[scheduler.md](file:///Users/me/workspace/projects/naive-ai/nv-model-gateway/docs/scheduler.md)、[podquay-integration.md](file:///Users/me/workspace/projects/naive-ai/nv-model-gateway/docs/podquay-integration.md)、[admission-integration.md](file:///Users/me/workspace/projects/naive-ai/nv-model-gateway/docs/admission-integration.md)
- **架构亮点（工程质量极高）**：
  - **严格单向分层与契约驱动**：`server/middleware → handler → gateway → (ir / quota / scheduler / upstream / observability)`；配有详尽的 spec、错误处置真值表（并与单测 `TestUpstreamErrorMatchesVerdict` 强绑定）、WebSocket 12 种结束状态表。
  - **统一 IR 与字节级直通共存**：`internal/ir` 覆盖 OpenAI Responses、Chat Completions、Anthropic Messages 三协议互转；但**同协议发往 Pod 时走零破坏透传**（`PrepareResponsesBody` / `PrepareMessagesBody` 仅在必要时原地改写 `model` 和强制 `stream:true`，保留 JSON 键序与所有客户端自定义 Header，仅剥离鉴权与逐跳头），最大限度保真客户端指纹与 Prompt Cache。
  - **纯函数策略 + 分布式 Redis 调度（`internal/scheduler`）**：
    - `policy` 子包纯逻辑无 I/O，兼顾三目标：**稳定/智商（拒绝降智号、等得起不换号，主动换号默认关闭）**、**Prompt Cache 命中率（会话钉死主号，response 续接钉死原 Client）**、**临期额度优先消耗（同负载优先用 5h/7d 临期号）**。
    - 统一编排 **DC 下发订阅 Pod** 与 **外部 API Provider（DeepSeek / OpenRouter，支持 `provider/model` 指定与按优先级分层）**；外部 Provider 路径会自动剥离终端用户标识并做租户级 `HMAC` 映射 `prompt_cache_key`，避免跨租户缓存泄露。
    - 调度共享态全部支持多实例 Redis（`nvgw:sess:*`、`nvgw:occ:*`、`nvgw:resp:*`、`nvgw:cool:*`、`nvgw:cost:*` + ZSET/Lua 原子占位与 30s 租约续期），带 2s 超时与 1s 熔断降级。
  - **Fail-Closed 准入与计费结算（`internal/identity` + `internal/quota`）**：
    - 从 DC 写入的配额 Redis 读取 `nvk-` Key → User → Group 投影（未命中才回查 DC `key-lookup`），通过 Redis Lua 原子执行模型权限校验与三层余额/并发/RPM 准入；`billing` 事件只允许由 `Settle()` 产出，防止重复/漏计费；网关自身生成 `request_id`（拒绝信任客户端 `X-Request-Id` 导致的去重逃费漏洞）。
  - **双协议数据面与可靠遥测**：对 `pod-quay` 同时维护 HTTP/2 SSE 连接池（30s PING 保活 + 120s 流空闲看门狗）与 HTTP/1.1 WebSocket v2 连接池；日志通过三条独立 Kafka `Shipper`（`call` / `billing` / `runtime`）异步批量投递，带本地磁盘 Spool 兜底。

---

### 4. `pod-quay`（多形态模型反代数据面）

`pod-quay` 最容易被误解为单一服务，实际上它通过 **多个长期演进分支** 承载了团队的四条反代技术路线：

1. **`main` 分支 — Codex Pod 反代（Go，已集成 DC ACP）**
   - 入口：[README.md](file:///Users/me/workspace/projects/naive-ai/pod-quay/README.md)、[fingerprint-boundary.md](file:///Users/me/workspace/projects/naive-ai/pod-quay/docs/fingerprint-boundary.md)
   - 对外暴露 TLS HTTP/2 (`POST /v1/responses`, `/v1/chat/completions`) 与 HTTP/1.1 WS (`GET /v1/responses`)，支持 `websocket`（转 `codex app-server` JSON-RPC）、`cli`（`codex exec`）和 `http`（直连 `chatgpt.com/backend-api/codex/responses`）三种底层传输；内置 `internal/outbound` 全套指纹对齐（本地 MITM 代理 `uamitm`、UA/Locale/TZ/JSON 键序对齐）。
   - **极具特色的降智检测（Intel Probe）**：[internal/pelican/classify.go](file:///Users/me/workspace/projects/naive-ai/pod-quay/internal/pelican/classify.go) 内嵌 gzip 压缩的 TF-IDF 原型分类模型（`model_pure.json.gz`），通过让模型画“鹈鹕骑自行车 SVG”（且外层包裹仿真实 CLI 的 `additional_tools` noop 声明防探测识别）自动判别账号处于 `normal` / `review` / `degraded`，并随心跳上报 DC 供调度避让。
2. **`origin/Dchenglin/codex-ws-gateway` — 下一代定制 Rust Relay 架构（`nv-model-gateway` 当前联调目标）**
   - 直接魔改官方 Rust 版 `openai/codex`（`rust-v0.162.1`，`runtime/codex-relay`），启用 `POD_QUAY_RESPONSES_RELAY=1` 后在进入 Agent `ThreadManager` 前拦截，复用官方 `AuthManager`、`HttpClientFactory`、`resolve_installation_id` 与原生 TLS/WS 栈直通上游。
   - **最大收益**：OAuth Token 彻底不出 Rust 进程，Go 层只做会话映射与字段白名单校验，无本地 Agent 线程与 Prompt 污染，指纹与官方 CLI 高度一致；另配套 `deploy/egress/` 强出口管控。
3. **`origin/Dchenglin/antigravity-pod-acp` — 反重力 ACP 方案（`AGY-ACP-001 v2.10`）**
   - 通过 `cmd/antigravity-pod` + `internal/antigravity` 封装 Antigravity CLI（`agy 1.5.5`），使用 **ACP + 本地 MCP 工具桥** 将原生交互转译为 `POST /v1/responses` 与 `POST /v1/messages`。
   - 解决了大量上游硬限制：针对 `agy 1.5.5` 约 192KB 实测截断设置了 `180,000 bytes` 保护阈值（`native_prompt_limit`）；实现 **增量 Suffix 热续接 + 最多 16 块的有损摘要压缩重建**、主会话与辅助请求隔离、单号 3-worker 并发、`Idempotency-Key` 逐操作收据。目前反重力生产部署仍挂在 **Sub2API v0.2.23** 后，ACP 方案尚有生产门禁（B01–B12）待完全关闭。
4. **`origin/claude_261009` & `origin/claude/unify-status-codes-and-pod-reports`**
   - 前者为独立 Go 版 `claude_gateway`（支持不经服务端 CLI 的原生 Anthropic 直通 + 零重序列化字节级 `account_uuid`/`device_id`/CCH 身份重写 + K8s 每账号独立 PVC StatefulSet，及对接 `cc2api` 的 manager）；后者引入 `internal/logcenter` 直报新日志中心。

---

### 5. `cc2api`（Claude 账号池与多内核容器平台）

- **入口与文档**：[README.md](file:///Users/me/workspace/projects/naive-ai/cc2api/README.md)、[KERNELS.md](file:///Users/me/workspace/projects/naive-ai/cc2api/docs/%E6%9B%B4%E6%96%B0%E6%96%87%E6%A1%A3/KERNELS.md)、[WORKER_NODES.md](file:///Users/me/workspace/projects/naive-ai/cc2api/docs/%E6%9B%B4%E6%96%B0%E6%96%87%E6%A1%A3/WORKER_NODES.md)、[egress.py](file:///Users/me/workspace/projects/naive-ai/cc2api/runtime/client/egress.py)
- **定位**：专门针对 Claude Code 订阅号防风控、高保真模拟与多节点编排构建的 Python 控制面 + Docker 容器化运行时（`main` 为单机/独立版本 v3.0.4；**`origin/xinhui` 分支为生产接入版，多出 1.46 万行代码**，完整实现了 DC ACP 对接、代理绑定 OAuth 登录、强类型网关错误码与模型目录）。
- **核心技术创新**：
  1. **三内核按账号共存**：每账号独占一个 Docker 容器与持久化 HOME 卷（`cc2api-home-*`，UID 1001，容器时区随代理地区同步），支持三种内核随时切换：
     - **Native CLI (`claude-native-cli`)**：原生 `claude -p` + 捕获代理；
     - **Patched CLI (`claude-single-slot-2.1.314-r8-v2`)**：对固定版本官方 Claude Code 二进制打单槽 RPC 补丁，维护常驻进程池；
     - **TUI Kernel (`claude-tui-2.1.314-r2`)**：在 PTY 中直接驱动**未修改的官方 Claude Code TUI**（每进程 ~420MB 内存），配合回环抓包代理 `capture_proxy.py` 取线上真实字节，支持按对话键热续接与工具调用对齐，极大降低协议指纹偏差。
  2. **Fake-DNS + iptables + SOCKS5 域名出口中继（Fail-Closed）**：因住宅代理普遍拒绝 IP 直连且 TUN 大包性能差，容器内自建假 DNS（`127.0.0.1:53` 分配 `198.19.0.0/16`）+ `iptables REDIRECT :7895` + `SO_ORIGINAL_DST` 还原域名，以 SOCKS5 `ATYP=domain` 走账号独享代理，并阻断 IPv6 与所有直连，做到零泄漏。
  3. **Guest 遥测沙盒（`guest_telemetry`）**：可选放开 CLI 真实遥测与 GrowthBook/bootstrap 请求，用容器内私有 CA 拆包拦截 Datadog/Sentry/event_logging 本地回 200 落盘，既保留真实客户端行为特征又不外泄宿主机信息。
  4. **精细准入与分布式 Worker 隧道**：按 `X-Claude-Code-Session-Id` 归组并发（主线程与子代理共享 1 个账号并发位，组内最多 5 并行），同一对话 FIFO 排队（上限 40/30s）；本地预留 5h/7d 额度阈值（默认 `80% ± 5%` 触发 409 并通过心跳通知 DC `rest.active=true`）；跨机通过 `cc2api-node-agent` 建立 `control.sock`/`stream.sock` 反向复用隧道管理 rootless DinD 节点，配合 `cc2api-node-monitor` 追踪 cgroup RSS 与 OOM。
  5. **巧妙接入 `data-center`（`origin/xinhui:DATA_CENTER.md`）**：由于 DC 的 ACP 规定同一设备每种 `client_type` 仅限 1 个槽位，`cc2api` 让**每个 Claude 账号在逻辑上独立注册为一个 `claude_code` 设备**（共享 `host.external_id`），暴露各自唯一的转发路径 `/relay/<account_uuid>/v1/messages`，无缝融入 `nv-model-gateway` 的统一 Pod 调度池。

---

### 6. `gateway-log-center`（新版日志与审计中心）

- **入口与文档**：[README.md](file:///Users/me/workspace/projects/naive-ai/gateway-log-center/README.md)、[日志中心建设方案.md](file:///Users/me/workspace/projects/naive-ai/gateway-log-center/docs/%E6%97%A5%E5%BF%97%E4%B8%AD%E5%BF%83%E5%BB%BA%E8%AE%BE%E6%96%B9%E6%A1%88.md)、[日志上报协议与字段说明.md](file:///Users/me/workspace/projects/naive-ai/gateway-log-center/docs/%E6%97%A5%E5%BF%97%E4%B8%8A%E6%8A%A5%E5%8D%8F%E8%AE%AE%E4%B8%8E%E5%AD%97%E6%AE%B5%E8%AF%B4%E6%98%8E.md)、[数据中心取数API.md](file:///Users/me/workspace/projects/naive-ai/gateway-log-center/docs/%E6%95%B0%E6%8D%AE%E4%B8%AD%E5%BF%83%E5%8F%96%E6%95%B0API.md)
- **架构设计（云原生极简化）**：
  - 彻底废弃旧版自建 `ingest/query/worker + DB` 架构，改为 **业务直写腾讯云 CKafka（零 HTTP 中转）**，划分 4 类事件：
    - `call`（入口最终结果，单请求无论内部重试多少次仅记 1 条，含 `first_token_ms`、`error_type`、`error_source`）
    - `billing`（最终用量与计费金额，不从正文反推，权威来自网关 `Settle`）
    - `runtime`（各平台按独立 Topic 自定义运维日志）
    - `payload`（完整脱敏后的请求/响应快照）
  - **热冷彻底物理隔离**：`call`/`billing`/`runtime` 通过 **腾讯云 CLS 原生 Kafka 订阅** 直接入库并执行固定 SQL 聚合；**`payload` 严禁进入 CLS**，由自建 Go `cmd/archive` 校验来源/租户、gzip 压缩并生成 `summary.json` 写 COS，核对成功后再提交 Kafka 位点（重放幂等复用同一对象键）。
  - **受控查询与 DC 切流接口**：`cmd/stats` 封装固定 CLS SQL 模板、租户/来源鉴权、缓存和查询预算；11-24 新增 `GET /v1/data-center/events` 游标分页明细 API 和 `cmd/report-archive`（TKE CronJob 按北京时间小时/天归档 COS 报表），专门承接 `data-center` 从 ES 切流。

---

## 四、跨系统现状评估、关键风险与待闭环事项

通过交叉核对 6 个仓库的源码和 `2026-11-24/25` 最新联调文档，目前整个体系有以下 **5 个最值得关注的结构性风险与未闭环缺口**：

1. **分支高度碎片化（生产基线与 `main` 严重漂移）**
   - `CRS`：`main` 几乎为空，生产在 `dingchenglin-dev`。
   - `data-center`：V2 网关核心（配额控制面、Key 分组、模型计价、日志切流）全部在 `origin/v2-gateway-dev`，未合入 `main`。
   - `pod-quay`：4 条主产品线分别散落在 `main`、`Dchenglin/codex-ws-gateway`、`Dchenglin/antigravity-pod-acp`、`claude_261009`、`claude/unify-status-codes-and-pod-reports`，跨分支契约同步成本极高。
   - `cc2api`：DC 接入与强类型错误码全部在 `origin/xinhui`（比 `main` 多 1.46 万行），且需持续手动 rebase/merge `main` 的 release。
   - `gateway-log-center`：一期代码全部在 `codex/phase1-implementation`，`main` 仍停留在初版文档。
2. **ES → 日志中心切流的字段与权限缺口（见 DC `v2-gateway-dev` 11-25 两份确认单）**
   - 数据中心要停读 ES `pod-quay-cache-logs-*`，但目前 `gateway-log-center` 仅接收 `source=gateway`（直连反代的流量将丢失视野）；测试环境 Key 尚未开通 `user_id`/`group_id`/`key_id`/`provider_account_id` 筛选权限（返回 `403 scope_forbidden`），且缺失鉴权前无 `tenant_id` 记录的可视性。
   - ES 原有的 `session_id`/`prompt_cache_key`、WebSocket 传输类型、上游原始错误码尚未进入日志中心 v1 协议，且 `stats` 预置聚合暂不支持按 `client_type` 分组，当前处于 `source_completeness=unverified`。
3. **`nv-model-gateway` 生产化最后几步**
   - `store.TenantDB`（读取 `gw_group_v1`、`gw_provider_v1`）目前仍是内存实现 `MemoryTenantDB`（依赖配置 `seed`），尚未接入腾讯云 PostgreSQL 生产实现；`observability.Span` 仍是空实现（未接 OTel SDK）。
   - `observability.md §9` 仍有两项 P1 遗留：feed 陈旧度未暴露为独立 Prometheus 告警指标；当所有 Client 因额度满/上游限流冷却时，调度器目前回 503 而非 429。
4. **反重力（Antigravity）双轨过渡风险**
   - 生产仍依赖旧版 Sub2API v0.2.23；新版 `antigravity-pod-acp`（`agy 1.5.5`）受限于上游 192KB 输入截断、无真实 token usage 回传（HTTP 侧仅估算/unknown）、多 worker 并行刷新 RT 轮换风险（门禁 B11），距离全面取代旧方案并接入 `nv-model-gateway` 尚需关闭多个生产门禁。
5. **Claude 反代存在两套并行实现**
   - `pod-quay`（`claude_261009` Go 原生转发 + 身份重写）与 `cc2api`（Python + Docker + Native/Patched/TUI 三内核）互不共享账号池与准入锁，运维模型差异较大（K8s Pod vs 宿主机/DinD 容器池），长期需明确两条路线在不同账号等级/风控强度下的分工边界。

---

如果你希望进一步聚焦其中某一个方向（例如：**深入剖析 `nv-model-gateway` 调度与配额 Lua 脚本**、**梳理 `pod-quay` 各分支合并与代码治理方案**、**对比 `cc2api` TUI 内核与 Go `claude_gateway` 的防风控优劣**，或**逐项排查 V2 上线切流阻塞点**），告诉我即可继续深挖。