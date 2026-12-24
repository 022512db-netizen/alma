# 团队协作 (Team Host) — 设计草案

一句话：一台 Alma 当团队主机，成员各自的 Alma 仍是自己的大脑；团队只收"提交"，
永远收不到草稿。

来源：Been 2026-09-16 的概念稿（左=团队对话流水、右上=我的项目/文件/产出/时间线、
右下=我与自己 Alma 的私聊；跨轮次勾选片段 → 自己的 Alma 整理 → ◀ 提交到团队）。
本稿把它落到 Alma 现有的件上，标出哪些是复用、哪些是新造、哪些先不做。

状态：草案，未实现。

## 原则（不可协商）

1. **草稿不出机**。私聊、勾选、整理预览、被否掉的版本全部只在成员本机。
   团队主机上唯一的写入口是"提交"；代码里不存在任何读取成员本机线程的路径。
2. **大脑在本地，主机只是公共场地**。成员配了自己的模型就用自己的模型思考；
   团队模型是主机上的一个"成员"，不是成员的代理。没配模型的人直接对团队 Alma
   说话——那是 channel bridge 早就有的形态，不是新机制。
3. **引用 = 指针，指针必须在主机可解析**。提交里带的 `alma://` 引用只能指向主机
   上的对象（团队文件、团队消息、团队项目）。指向本机对象的引用要么在提交前
   物化成 snippet（内容随提交一起上去，成员看得见自己交了什么），要么被拒。
4. **确认态是人的**（沿用结晶/置顶引用/项目卡片家规）。团队 Alma 可以 propose：
   整理、总结、建议话题；它不能替任何成员提交、不能改任何人的消息、不能改自己
   的参与策略。策略只在组织者手里。
5. **单向连接**。成员连主机；主机永远连不回成员机（无反向 RPC，无回连端口）。
   主机被入侵最多丢团队数据，拿不到成员的本机、模型 key、私聊。
6. **能力边界是白名单不是沙箱**（与项目卡片同一句诚实话）。组织者放开的
   工具/MCP/文件是"允许调用的集合"，不是文件系统隔离。

## 复用地图

| 概念稿里的东西 | Alma 现有件 | 差距 |
|---|---|---|
| 团队主机（组织者指定的一台机器） | headless server（`bin/server.mjs`，ELECTRON_RUN_AS_NODE 跑 Express+SQLite）或普通 GUI 实例 | 无成员身份；API 无鉴权（loopback 假设） |
| 成员连主机 | mobile relay（桌面外连 relay，客户端拿 `relay/c/<code>` 当 baseURL；E2E 加密；社区账号发 token） | 一次只连一个后端；renderer 里 apiClient 是单例 |
| 左栏：团队对话流水 | 普通 thread + WS `/ws/threads` 实时；channel bridge（discord/telegram/feishu）已经是"多人一线程、Alma 是参与者" | 消息没有 `author`；线程默认单写者 |
| 组织者配模型/MCP/共享文件、决定成员的 Alma 能调什么 | 项目卡片 `project_config.restricted{tools,mcpServers,models,agents}` + `filterToolsByProjectBoundary` 单一扼流点 + 置顶引用 | 边界现在按 thread→workspace 生效，要再按"调用者=成员"叠一层 |
| 跨轮次勾选片段 → 整理成一条 | 结晶的记录束（纯指针）+ 结晶书记员模式；snippet 引用（选区→对象） | 整理后要"物化"再提交 |
| 回复某条团队消息、带公开引用 | 消息按 slot 寻址 `alma://thread/<t>/message/<slot>`；`@[label](uri)` 内联；反向链接索引挂在 FTS 写钩子 | 无 |
| 修改留版本（v1 我提交 → v2 成员C修改） | slot 内多版本 + activePath（edit 本来就产生新版本） | 版本要记 author；"改别人的"需策略允许 |
| 团队 Alma 参与度（只记录/按话题/限频/给指定成员自动答） | 尚无 | 新造：参与策略 |
| "现在做到哪了" 直接按提交记录答 | thread brief（turn-end 增量摘要）+ 项目卡片 resume + 引用图 | 触发点改成"被 @ 或策略命中"而非 turn-end |
| 右上：我的项目/文件/产出/时间线 | 现有 ProjectSidebar / artifact sidebar / Timeline，全是本机 | 无 |
| 右下：我与自己 Alma 私聊 | 现有 Chat | 无 |

结论：新造的只有四件——**成员身份、双后端 renderer、多写者线程、团队 Alma
参与策略**。其余是接线。

## 拓扑

```
成员机 A                          团队主机 (organizer)                成员机 B
┌────────────────┐               ┌──────────────────────┐          ┌──────────────┐
│ renderer       │  member token │ Alma server (headless │  token   │ renderer     │
│  左栏 ──────────┼──────────────▶│  or GUI)             │◀─────────┼── 左栏       │
│  右栏 ─▶ 本机   │  WS+HTTP      │  team workspace       │          │  右栏 ─▶ 本机│
│  本机 server   │               │  team thread(s)       │          │  本机 server │
│  自己的模型    │               │  team model/MCP/files │          │  (无模型也行)│
└────────────────┘               │  team Alma (policy)   │          └──────────────┘
                                 └──────────────────────┘
        连接方式：同网直连 / SSH -L 隧道 / 社区 relay（三者对 renderer 同形：一个 baseURL）
```

- 团队主机 = 一个普通 Alma 实例开了 `team.enabled`。它自己的用户（组织者）
  照常用；团队部分只是一个带成员表的 workspace + 若干 thread。
- 成员 renderer 同时持两个 API base：`local`（本机 23001）和 `team`（主机）。
  左栏整棵组件树跑在 `team` base 上，右栏跑在 `local`。两棵树互不共享 SWR 缓存、
  WS 连接、threadState。
- 主机上没有"成员的 Alma"。成员的 Alma 在成员机上；它对主机的一切访问都是
  以成员 token 发起的 HTTP/WS 调用，逐条落审计。

## 身份（v1 刻意简陋）

- 组织者 `alma team invite --name 成员C` → 一次性邀请码（同 relay connect code 形态）。
- 成员在设置 → Team 里贴邀请码 + 主机地址 → 主机换发长期 `member token`
  （随机 32B，主机只存 sha256）。成员 id = 主机分配的短 id，显示名可改，id 不可改。
- 提交署名 = member id + 主机时间；成员机时钟不可信。
- 不做：密码、SSO、组织层级、跨主机身份。社区账号（Google 登录）留作 relay
  接入的门票，不做团队身份——一个人可以在两个团队里叫不同的名字。
- 撤销 = 删成员行；token 立即失效；历史提交署名保留。

## 数据模型（主机侧，全部新表或新列）

```
team_members        id, name, token_hash, role(organizer|member), status, created_at, revoked_at
team_channels       = chat_threads 加列 channel_kind('team'), topic_uris(json)
chat_messages       加列 author_member_id, submitted_at, reply_to_slot_id
                    （版本仍走 slot：改别人的消息 = 同 slot 新版本 + 不同 author）
team_policy         workspace_id, mode, topics(json), rate, auto_respond(json), edit_others(bool)
team_audit          member_id, action(submit|edit|call_tool|read_file|call_model), ref, at
```

- 团队项目 = 一个 workspace（`project_card` 给背景，`project_config.restricted`
  给能力边界，`pinned_references` 给常备资料）。这三样已存在。
- 左栏一个团队可有多条线程（按话题/子项目），每条都是多写者线程。
- 消息 `parts` 不变，所以 renderer 的消息渲染零改动。

## 提交协议

```
成员机                                                     主机
私聊里勾选 N 个片段（跨轮，Timeline 多选 → 记录束）
  └─ 本地 Alma 按语气整理 → 预览（可编辑）
       └─ 物化：本机引用 → snippet 内容；主机引用原样保留
            └─ POST /api/team/channels/:id/submit
               { text, parts, replyToSlot?, refs:[alma://…(主机)], snippets:[…] }
                                                            校验 token / 策略 / 引用可解析
                                                            插入消息(author=member) → WS 广播
                                                            按策略决定团队 Alma 是否接话
```

- 提交是 append-only 的一次事务；失败整条不进。
- `replyToSlot` 指向主机上某条消息的 slot，edit/retry 后仍指对。
- 团队 Alma 接话是主机上的一次普通 generation（受 `project_config` 边界），
  在线程上串行：一条线程同一时刻只有一个 generation（沿用 isGenerating 锁），
  提交在生成中到达就排队，不打断。
- 成员"用团队模型"= 提交时勾 `ask_team_alma: true`：主机把这条当作对团队 Alma
  的直接提问。没配本地模型的成员默认勾上——这就是概念稿里"没配模型也能参与"。

## 团队 Alma 参与策略（组织者配置）

```
mode:        silent      只记录、只索引，从不主动开口（可被 @ 或 ask_team_alma 叫起）
             on_mention  被 @团队Alma 或 ask_team_alma 才答（默认）
             topics      只在命中 topic 时接话
topics:      [ alma://… ]   置顶引用式的对象列表；成员输入 @ 时出现在候选里
                             （概念稿里的 @新手引导 / @用户反馈）
rate:        { perMember: N/小时, perChannel: N/小时 }
auto_respond:[ { memberId, kinds:['status','todo'] } ]   给老板/负责人的"做到哪了"
edit_others: false      默认成员不能改别人的提交；开了也留版本
tools/mcp/files/models:  走 project_config.restricted，不另起一套
```

"做到哪了"这类问题不跑工具：主机用 thread brief（turn-end 摘要）+ 项目卡片的
resume + 最近提交列表，让团队模型只做书记员式整理，回答里每一句带 `alma://`
指针指向提交，成员点开能核。

## 成员的 Alma 能调什么

- 成员机上的 Alma 对主机的访问只经 `alma team …` CLI（skill-first，零新内置工具），
  每次调用带成员 token，主机按 `project_config.restricted` + 成员角色过滤，
  全部落 `team_audit`。
- 可调：读团队线程/消息/文件（置顶引用范围内）、`alma ref resolve` 主机对象、
  提交草稿（仍要人确认——CLI 在 `ALMA_TOOL_CALL_ID` 下只能 `--draft`，真提交按钮
  在成员手里，与邮件发送同一收口）。
- 不可调：主机上的 Bash/Write、团队模型的 key、其他成员的任何东西。
- 团队模型对成员是黑盒：成员只能"问团队 Alma"，拿不到 provider 配置。

## Renderer：双后端

这是最大的一块工程，与团队功能本身无关，但它是前提：

- 现状：`apiClient` 单例，`baseURL` 全局；两处曾硬编码 23001 已修（见 mobile relay）。
  所有 service（chatApiClient、settingsApiService…）和 `/ws/*` 都从它派生。
- 目标：`ApiScopeProvider value={{ base, token }}`，service 单例改为按 scope
  取实例（`useApiScope()`），SWR key 前缀带 scope，WS 连接按 scope 管理。
  ChatLayout/Chat/VirtualizedMessageList 整棵树在左栏以 `team` scope 挂载。
- 左栏是只读优先的：不显示 composer 的工具/技能/模型选择（那些是主机的事），
  composer 只有一个 ◀ 提交入口 + 回复/引用。
- 左右两栏之间唯一的通道 = "提交"和"引用主机对象到私聊"（拖一条团队消息到右栏
  = 插入 `@[…](alma://thread/…)`，私聊里的 Alma 通过 `alma team ref resolve` 读）。
- 概念稿三栏布局：左栏团队线程列表+对话，右上现有 ProjectSidebar/Timeline，
  右下现有 Chat。先不做拖拽分栏，固定比例，宽度不够时左栏可折叠成图标。

## 分期

**P0 走通闭环（1–2 周）**
- 主机：`team.enabled`、成员表、邀请/撤销 CLI、member token 鉴权中间件
  （只保护 `/api/team/*` 与团队线程的读写；loopback 其余路径不动）。
- 消息加 author；提交端点；WS 广播带 author。
- Renderer：ApiScope + 左栏挂一个团队线程（只读+提交）。
- 提交只支持纯文本 + 回复某条；无引用、无物化。
- 团队 Alma：`on_mention` 一种模式，边界走 project_config。
- 验收：两台隔离实例（headless 主机 + GUI 成员）在本机走通：邀请→连接→提交→
  团队 Alma 接话→另一成员实时看到；主机日志里搜不到成员私聊任何字节。

**P0 落地记录（2026-09-16，`c96a817c` + 后续提交）**

已按上面的验收在本机两台隔离实例（headless 主机 + headless 成员 + 隐藏 GUI 成员）
走通：邀请→加入→纯文本提交→`@alma` 团队 Alma 接话并流式广播到每个成员→回复某条→
撤销即断连→重启后成员关系与频道仍在；主机日志/DB/LLM 请求里没有成员私聊；主机 DB
里只有 token 的 sha256。代码：`electron/team/{service,host,client,core,api}.ts`、
`src/pages/TeamPage.tsx`、`src/components/settings/TeamSettings.tsx`、
`bin/alma team …`、`electron/skills/bundled/team/SKILL.md`。

与草案的偏差（都是"先走通"的取舍，不改原则）：
- **成员监听是独立 listener**（`0.0.0.0:<port>`，默认 23111，仅 `/api/team/*`
  + `/ws/team`），不是 loopback 上加中间件——loopback 一行不改，member token 到不了
  任何非团队路由。组织者和成员的 renderer/CLI 都只打自己实例的 loopback
  `/api/team/*`，成员实例由 `TeamClient` 代转（token 不进 renderer）。
- **频道白名单是 `team_channels` 表**（+ `thread.metadata.teamChannel:true` 供 UI），
  没加 `channel_kind` 列——不在表里的线程对成员就不存在，路由有 bug 也漏不出去。
- **author / reply / submittedAt 存在 `chat_messages.metadata`** 里（`teamAuthor`、
  `replyToSlotId`、`source:'team'`），没加新列；主机自己发的 user 消息没有 teamAuthor，
  读出来时视为组织者。
- **Renderer 是独立 `/team` 页**（读 + 提交 + reply + "ask team Alma" 开关），不是
  ApiScope 双后端；侧栏挂团队线程等 P1 三栏一起做。
- **`team_policy` 表未建**，`on_mention` 写死；组织者策略面板归 P1（已在 P1 落地记录里补上）。
- **成员的 Alma 只能起草**：`alma team submit … --draft` 在 `ALMA_TOOL_CALL_ID`
  下允许，落到成员自己实例的 `POST /api/team/drafts` → `/ws/team` `team_draft`
  → Team 页 composer 预填（频道、正文、回复对象），真提交仍是人按 Enter；
  不带 `--draft` 的 submit 与 join/leave/host/invite/revoke 在工具调用下一律拒绝。
- **"没配本地模型的成员默认勾 ask_team_alma"** 已做：composer 的开关按
  `settings.chat.defaultModel` 是否为空取默认值。
- **边界走 project_config 是自动的**：`alma team channel create <name> --workspace <id>`
  把频道线程挂到该 workspace，`resolveAllAvailableTools(threadId)` →
  `filterToolsByProjectBoundary` 读线程 workspace 的 `restricted`，团队 Alma 的工具/
  模型/skill 因此受限，无需额外接线。

**P1 概念稿完整形态**
- 勾选片段→整理→预览→提交（记录束 + 本地模型书记员）；引用物化；`@` 候选里
  出主机对象与 topics。
- 版本+署名 UI（"v1 我提交 → v2 成员C修改"）、`edit_others` 策略。
- 策略面板（组织者）：mode/topics/rate。
- 三栏布局。

**P1 落地记录 · 策略面板 + `@` 候选（2026-09-17）**

做了"策略面板（组织者）：mode/topics/rate"和"`@` 候选里出主机对象与 topics"两条；
其余 P1 条目（记录束/引用物化/版本署名/`edit_others`/三栏）未动。

- **`team_policy` 表**：一行 JSON（`id=1, data, updated_at`），`mode / topics / rate`
  三项；`auto_respond`、`edit_others` 仍未建（归 P2 / 未做）。写入只走组织者自己
  loopback 的 `PUT /api/team/policy`（成员实例 409）；`GET` 成员经 `TeamClient`
  代转主机 `GET /api/team/policy`；改动经 `team_policy` WS 事件扇出，成员 Team 页
  实时切换。CLI：`alma team policy [set --mode … --topics a,b --rate-member N|off
  --rate-channel N|off]`，`set` 在工具调用下拒绝。
- **判定在提交入口一处**（`decideTeamAlma`）：`asked`（勾 ask_team_alma）或 `mention`
  （`@alma`）视为点名；`topics` 模式再加"正文命中任一 topic"（大小写无关子串，
  `alma://` 引用按原文匹配）。回执 `reason` 随 submit 返回，composer 用它解释
  "为什么这条没答"（silent / rate_member / rate_channel）。
- **与草案的偏差——`silent` 对成员是真沉默**：草案写"可被 @ 或 ask_team_alma 叫起"，
  落地改成成员 @ 也不答（否则 silent 与 on_mention 无差别）；组织者在自己机器上
  不受任何模式/限频约束，仍可 @alma。成员侧 composer 在 silent 下隐藏 "ask team
  Alma" 开关、`@` 候选去掉 `alma`，占位符改写，避免"看起来能问其实不答"。
- **限频从审计表数**：`team_audit` 里 `action='alma.answer'`（detail 带 threadId /
  memberId / reason）在提交入口、开始生成之前就落一行，按滚动一小时用
  `json_extract` 计数——连发也压不过阈值；perChannel 不计组织者自己的回答。
  没有另起计数表，审计面板（P2）直接用同一批行。
- **`@` 候选**：成员 composer 里 `@` 后出候选行（`alma` + 当前 topics，前缀过滤，
  Tab 补全第一个），`alma://` 引用补全为裸引用而非 `@alma://`。只是文本补全——
  引用仍不物化，主机对象列表也还是 topics 而非真正的对象目录。

**P2 团队资源**
- 共享文件（主机 workspace 目录只读暴露，置顶引用范围内）、共享 MCP（主机代跑，
  成员只见结果）、`auto_respond`、审计面板、成员在线状态。

**P3 接入方式**
- ~~社区 relay 上的团队入口~~（已落地，见下）；LAN 发现；SSH 隧道一键。

**P3 落地记录 · relay 接入（2026-09-17）**
- 动机：P0 的主机只监听 LAN，跨网成员要组织者自己开公网/端口转发——太麻烦。
- 做法：开团队时主机自动起**第二条** `MobileRelayClient` tunnel，`localPort` 指向
  团队监听端口（**不是** loopback API 端口，relay 那头永远只看得到 `/api/team/*` 与
  `/ws/team`），`connectCode = settings.team.host.relayCode`（首次自动生成、长期不变，
  相当于主机的公网地址），token 复用 `settings.mobileRelay.registrationKey`。
  relay 的 `/c/<code>/*` 前缀路由对成员 `TeamClient` 透明——HTTP 与 WS 都不用改。
- 组织者一次 Sign in with Google（团队面板里的入口走 `POST /api/team/host/relay/sign-in`，
  OAuth 回调按 state 识别 purpose=team，**只存 token、不顺手打开 Remote Access**）。
- 邀请变成一条字符串 `<hostUrl>#<code>`（relay URL 优先，其次 LAN）；成员 UI 一个框、
  CLI `alma team join <invite-link>`。code 在 fragment 里，误贴进浏览器也不会送到 relay。
- 开关：`alma team relay on|off|sign-in`；`/api/team/status.host.relay`
  = `{enabled, signedIn, accountEmail, url, state, lastError}`。
- 偏离草案："成员凭邀请码 + 社区账号接入"改为**只有组织者需要社区账号**，成员什么
  都不用登录（relay 客户端侧本来就不鉴权，成员那道门仍是 `alma_tm_*` token）。
- 已知边界：团队 tunnel 是明文模式（E2E 需要浏览器端派生密钥，成员是 Node 后端，
  暂不做），relay 能看到团队消息与成员 token；同一 relay 账号可同时挂 Remote Access
  与团队两条 tunnel（不同 code → 不同 DO）。
- 验收：本地 `wrangler dev` 起 CF relay（带 `RELAY_TOKEN_SECRET`），headless 主机
  +成员 + 隐藏 GUI：sign-in 回调→tunnel 注册→invite link→成员经 relay join→HTTP
  提交/读历史与 WS 扇出（含 `@alma` 回答）全经 relay；`relay off` 断、`on` 后成员
  自动重连。

## 先不做（明确拒绝）

- CRDT/协同编辑。团队线程是 append-only 的提交流 + slot 版本，不是共享文档。
- 主机多租户。一台主机一个团队；要两个团队就跑两个实例。
- 权限矩阵。只有 organizer/member 两种角色；细粒度全靠 `project_config.restricted`。
- 主机代成员跑工具到成员机。永远不做（原则 5）。
- 消息级私密可见性。左栏里的东西对全体成员可见；想私密就别提交。

## 风险

- **双后端 renderer 是重构不是功能**，动到 apiClient 的每一个消费者；先做这一步
  的 no-op 版本（scope 恒为 local）过一遍全量 E2E 再接团队。
- **多写者线程 vs threadStateLedger**：ledger 假设"live write 来自本机"。别人提交
  经 WS `message_added` 到达，等价于本机看到的服务器快照——走 `reconcileSnapshot`
  而非 `markLiveWrite`，不然 VanishGuard 会误判。要加 ledger 测试场景。
- **主机 SQLite 单写者**：提交并发不高，但团队 Alma 生成中的流式写 + 提交插入要
  同事务纪律（见 CLAUDE.md 第 9 条）。
- **主机是别人的电脑**：组织者自己的私聊与团队数据同库。P0 就把团队 workspace
  的线程用 `channel_kind` 隔开，团队 API 只能查到这些线程，避免一个 SQL 漏出组织者
  的私聊。
- **API 鉴权是第一次进主进程**。中间件只挂 `/api/team/*`，其余路径保持 loopback
  假设；relay 接入时 relay 的 connect code 与成员 token 是两道门，缺一不可。

## 待与 Been 确认

1. 组织者是否也用左栏提交，还是组织者在主机上直接说话就算提交？（草案：一视同仁，
   组织者也是成员，只多一个策略面板。）
2. "成员修改别人的提交"是概念稿里的必需项，还是可以先只允许改自己的？
3. 团队模型接话时要不要看成员的私聊上下文？（草案：绝不看，原则 1；成员想让它
   知道就物化进提交。）
4. 共享文件是"主机目录只读"够不够，还是要上传/同步？
5. 概念稿里"时间线索"在右上是本机的；团队线程要不要自己的 Timeline？
