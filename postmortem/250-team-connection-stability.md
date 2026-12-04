# Postmortem: 团队连接稳定性修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-250 |
| **严重级别** | P2 - 中等（功能可用性与用户体验问题） |
| **影响范围** | 所有使用团队功能（Team Workspace）的组织者与成员，尤其是跨网/Alma relay 连接场景 |
| **发生时间** | 2026-09-17 03:43 ~ 2026-09-17 17:11 (+0800) |
| **持续时间** | 约 13 小时 28 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

团队功能的连接稳定性存在两类问题：

1. **成员端状态机错误**：当组织者的 Alma relay 掉线或主机不可达时，成员端 WebSocket 会收到 relay 返回的 `502` 等瞬时错误。客户端错误地将这些瞬时错误标记为持久性 `error`，随后 `terminate()` 又用底层 ws 的关闭错误覆盖了有用信息。用户最终看到的不是“正在重连”，而是诸如 `WebSocket was closed before the connection was established` 或 `Host responded 502` 的原始 socket 错误，容易误以为 token 被拒绝或成员资格被撤销。

2. **接入方式限制**：团队主机原先只能通过 LAN 地址或组织者自行配置公网/端口转发来让成员加入。没有公网服务器的组织者无法让跨网成员加入，团队功能在真实网络中基本不可用。

此外还存在成员恢复连接后频道列表不刷新、旧策略提示残留等体验问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-17 03:43 | feat(team): 通过 Alma relay 加入团队，组织者不再需要公网服务器 | `7a716d81` |
| 2026-09-17 17:11 | fix(team): 成员重试期间显示 "reconnecting"，而不是裸 socket 错误 | `ff22c269` |

## 根因分析

### 问题 1: WebSocket 瞬时错误被错误地标记为持久 `error`

**文件**: `electron/team/client.ts`

**问题**：当 relay 返回 `502` 或 socket 连接被拒绝时，`unexpected-response` 事件中所有非 401 状态都被直接调用 `noteError()`，将客户端置为 `error` 状态。随后调用的 `ws.terminate()` 会触发一个自身的 `error` 事件，再次覆盖 `lastError`，最终用户看到的是底层 ws 的关闭错误。

```typescript
// 问题代码
ws.on('unexpected-response', (_req, res) => {
    this.noteError(res.statusCode === 401 ? 'Token rejected by host (revoked?)' : `Host responded ${res.statusCode}`);
    ws.terminate();
});
ws.on('error', err => {
    this.noteError(err.message);
});
```

**修复**：增加 `terminatedByUs` 标记，区分“我们自己终止的连接”和真正的 socket 错误。只有 token 被拒绝（401）才进入持久 `error`，其他瞬时错误统一进入 `noteTransient`，保持 `connecting` 状态并记录原因。

```typescript
// 修复代码
let terminatedByUs = false;
ws.on('unexpected-response', (_req, res) => {
    terminatedByUs = true;
    if (res.statusCode === 401) this.noteError('Token rejected by host (revoked?)');
    else this.noteTransient(`Host responded ${res.statusCode}`);
    ws.terminate();
});
ws.on('error', err => {
    // terminate() on a connecting socket emits its own error — the
    // status line above is the useful message, keep it.
    if (!terminatedByUs) this.noteTransient(err.message);
});
```

同时新增瞬态错误处理：

```typescript
private noteTransient(message: string): void {
    this.lastError = message;
    this.state = this.stopped ? 'error' : 'connecting';
    this.emitStatus();
}
```

### 问题 2: UI 无法区分“首次连接”与“重连中”

**文件**: `src/components/settings/TeamSettings.tsx`, `src/pages/TeamPage.tsx`

**问题**：UI 只展示原始 `state` 和 `lastError`。当客户端保持 `connecting` 状态并带有 `lastError` 时，页面仍显示 `connecting` 或直接显示裸错误，无法向用户传达“正在自动重试”。

```typescript
// 问题代码
{isMember
    ? `${status.client.hostUrl} · ${status.client.state}${status.client.lastError ? ` · ${status.client.lastError}` : ''}`
    : 'Paste the invite link the organizer gave you.'}
```

```typescript
// 修复代码
{isMember
    ? `${status.client.hostUrl} · ${status.client.state === 'connecting' && status.client.lastError ? 'reconnecting' : status.client.state}${status.client.lastError ? ` · ${status.client.lastError}` : ''}`
    : 'Paste the invite link the organizer gave you.'}
```

`TeamPage.tsx` 中的状态文本也同步修复：

```typescript
// 问题代码
status?.mode === 'member' && status.client.state !== 'connected'
    ? status.client.state === 'error'
        ? (status.client.lastError ?? 'error')
        : status.client.state
    : null;
```

```typescript
// 修复代码
status?.mode === 'member' && status.client.state !== 'connected'
    ? status.client.state === 'error'
        ? (status.client.lastError ?? 'error')
        : status.client.lastError
          ? 'reconnecting…'
          : `${status.client.state}…`
    : null;
```

### 问题 3: 成员恢复连接后频道列表未刷新

**文件**: `src/pages/TeamPage.tsx`

**问题**：频道列表来自组织者。成员在主机关联中途启动或主机不可达时，初始化拉取会得到空列表。当连接恢复后，`team_status` 事件只刷新了状态，没有重新拉取频道，导致界面持续显示 “Nothing here yet”。

```typescript
// 问题代码
if (payload.type === 'team_status') {
    void mutateStatus();
    return;
}
```

```typescript
// 修复代码
if (payload.type === 'team_status') {
    void mutateStatus();
    // Channels come from the host; a list fetched while it was
    // unreachable is empty, so refetch once we are back on.
    if (d?.state === 'connected') void mutateChannels();
    return;
}
```

### 问题 4: 团队策略提示未随策略变更而清除

**文件**: `src/pages/TeamPage.tsx`

**问题**：`team_policy` 事件到达时会更新策略，但之前可能显示的 “team Alma is silent for members” / “limit reached” 提示没有清除，导致用户看到过期信息。

```typescript
// 问题代码
if (payload.type === 'team_policy') {
    void mutatePolicy(d as TeamPolicy, { revalidate: false });
    return;
}
```

```typescript
// 修复代码
if (payload.type === 'team_policy') {
    void mutatePolicy(d as TeamPolicy, { revalidate: false });
    // The "silent"/"limit reached" note describes the old policy.
    setQuiet(null);
    return;
}
```

### 问题 5: 团队加入方式依赖组织者公网可达

**文件**: `bin/alma`, `electron/server.ts`, `electron/team/api.ts`, `src/components/settings/TeamSettings.tsx`, `src/services/teamApiClient.ts`

**问题**：旧实现中，邀请信息只输出 LAN 地址，加入命令要求 `<hostUrl> <code>`。如果成员不在同一局域网，组织者必须自行解决公网暴露或端口转发。

```typescript
// 问题代码（bin/alma）
if (st.host.lanAddresses.length) console.log(`  reachable at ${st.host.lanAddresses.map(ip => `http://${ip}:${st.host.port}`).join(', ')}`);
...
console.log(`join with: alma team join ${r.hostUrls[0] || '<hostUrl>'} ${r.code} --name <you>`);
...
const hostUrl = args[2];
const code = args[3];
if (!hostUrl || !code) {
    console.error('Usage: alma team join <hostUrl> <code> [--name <you>]');
    process.exit(1);
}
const r = await api('POST', '/api/team/join', { hostUrl, code, name: flagValue('--name') });
```

**修复**：主机启用时增加第二条 relay tunnel（`MobileRelayClient`），复用 Remote Access 的社区 relay token，但只暴露团队端口。邀请改为一条 `<hostUrl>#<code>` 链接，成员无需登录即可加入。

```typescript
// 修复代码（bin/alma）
const relay = st.host.relay || {};
if (relay.url) console.log(`  relay: ${relay.url}${relay.accountEmail ? ` (${relay.accountEmail})` : ''}`);
else if (!relay.enabled) console.log('  relay: off (alma team relay on)');
else if (!relay.signedIn) console.log('  relay: not signed in — members outside your LAN cannot join (alma team relay sign-in)');
else console.log(`  relay: ${relay.state}${relay.lastError ? ` (${relay.lastError})` : ''}`);
if (st.host.lanAddresses.length) console.log(`  LAN: ${st.host.lanAddresses.map(ip => `http://${ip}:${st.host.port}`).join(', ')}`);
...
if (r.link) console.log(`invite link: ${r.link}`);
console.log(`join with: alma team join ${r.link || `${r.hostUrls[0] || '<hostUrl>'} ${r.code}`} --name <you>`);
...
const hostUrl = args[2];
const code = args[3] && !args[3].startsWith('--') ? args[3] : undefined;
if (!hostUrl || (!code && !hostUrl.includes('#'))) {
    console.error('Usage: alma team join <invite-link> [--name <you>]   or   alma team join <hostUrl> <code> [--name <you>]');
    process.exit(1);
}
const r = await api('POST', '/api/team/join', code ? { hostUrl, code, name: flagValue('--name') } : { invite: hostUrl, name: flagValue('--name') });
```

`electron/server.ts` 中新增团队 relay tunnel 状态和 OAuth purpose 处理：

```typescript
// 修复代码（electron/server.ts）
private teamRelay: MobileRelayClient | null = null;
private teamRelayAppliedConfig: string | null = null;
private relayOAuthPurpose = new Map<string, 'team'>();
...
const purpose = this.relayOAuthPurpose.get(state);
this.relayOAuthPurpose.delete(state);
if (purpose === 'team') {
    await this.mutateMobileRelaySettings(current => ({
        ...current,
        serverUrl: current.serverUrl || DEFAULT_MOBILE_RELAY_URL,
        registrationKey: token,
    }));
    return respond(true, 'You can close this tab and return to Alma — your team is now reachable through the Alma relay.');
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `7a716d81` | feat(team): join through the Alma relay — no public server for the organizer |
| `ff22c269` | fix(team): show "reconnecting" while the member retries instead of a raw socket error |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **连接状态误导** | 中 | 成员看到 `WebSocket was closed before the connection was established`、`Host responded 502` 等原始错误，而非 `reconnecting…` |
| **功能不可用** | 高 | 组织者没有公网服务器时，跨网成员无法加入团队 |
| **数据过期** | 中 | 成员恢复连接后频道列表仍为空，显示 “Nothing here yet” |
| **信息过期** | 低 | 策略提示在组织者修改 policy 后未刷新 |
| **用户困惑** | 中 | 裸 socket 错误让用户误认为 token 被拒绝或成员资格被撤销 |

## 经验教训

### 1. 错误分类必须区分“瞬时”与“持久”

WebSocket/网络错误不能只用一个 `error` 状态表达。401 表示凭据问题，是持久失败；502、连接拒绝、`unexpected-response` 通常表示对端暂时不可达，应由重试逻辑自行恢复。误分类会破坏重试状态机，把正常的自动恢复行为暴露为故障。

**行动项**: 审查所有 `noteError` 调用，确保网络层错误按瞬时/持久分类，并补充 401/502/terminate 场景的单元测试。

### 2. UI 状态展示应基于状态机推导，而不是直接裸露底层消息

底层错误适合写日志，不适合直接展示给终端用户。页面必须把 `connecting + lastError` 推导为 `reconnecting`，并避免展示 ws 库自身发出的无关错误。

**行动项**: 建立统一的状态展示 helper，集中处理团队连接状态到 UI 文案的映射。

### 3. 连接恢复后要主动刷新依赖数据

频道列表、策略提示等都是服务端派生的远端状态。成员恢复连接、策略变更时，必须同步刷新相关联的数据，否则会出现“已连接但列表为空”或“新策略配旧提示”。

**行动项**: 为团队事件建立数据依赖关系，例如 `team_status connected` 时同时触发 `mutateChannels()`，策略变更时清理所有 policy 相关的 UI 状态。

### 4. 网络接入方式不应默认用户拥有公网服务器

LAN-only 的邀请方式在真实跨网场景中高概率不可用。出站 relay tunnel 应该是默认方案，LAN 地址仅作为本地备选。

**行动项**: 评估系统中其他“局域网/公网假设”，优先采用出站连接或 relay 方案。

## 预防措施

### 短期

- [ ] 为 `TeamClient` 增加状态机单元测试：401 → `error`，502/socket error → `connecting/reconnecting`，自身 `terminate()` 错误被忽略
- [ ] 增加集成测试：成员经 relay 加入，关闭 relay 后检查 UI 是否显示 `reconnecting…`，恢复后是否自动回到 `connected` 并刷新频道
- [ ] 为所有 WebSocket 错误处理增加明确的瞬态/持久分类日志
- [ ] 统一 UI 状态文案派生逻辑，避免多处散落的状态判断

### 长期

- [ ] 提取可复用的 WebSocket 客户端状态机，内置错误分类和重试语义
- [ ] 将团队 relay 接入流程纳入 CI E2E 测试，使用本地 `wrangler dev` 模拟 relay
- [ ] 在用户界面中隔离底层传输错误，建立面向用户的错误消息映射
- [ ] 记录 relay 明文模式的已知边界，跟踪 E2E 加密改进

## 相关文档

- `electron/team/client.ts` - 团队客户端 WebSocket 状态机、瞬时错误处理
- `src/components/settings/TeamSettings.tsx` - 团队设置页状态显示
- `src/pages/TeamPage.tsx` - 团队页状态、频道刷新与策略提示
- `bin/alma` - CLI `alma team status/host/invite/join/relay` 命令
- `electron/server.ts` - 团队 relay tunnel、OAuth purpose 处理、设置同步
- `electron/team/api.ts` - 团队 API 路由与 relay 状态接口
- `src/services/teamApiClient.ts` - 前端团队 API 客户端
- `docs/team-workspace-design.md` - P3 relay 接入落地记录与团队工作区设计
- `electron/skills/bundled/team/SKILL.md` - 团队功能 skill 文档