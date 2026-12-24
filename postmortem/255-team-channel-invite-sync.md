# Postmortem: 团队频道同步与邀请修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-255 |
| **严重级别** | P1 - 严重（团队核心协作流程受损） |
| **影响范围** | 所有使用 Team 页面的用户，尤其是 Windows 用户、局域网成员、代理网络环境用户；涉及邀请链接生成/加入、频道消息同步、回复时 AI 触发策略 |
| **发生时间** | 2026-09-17 |
| **持续时间** | 约 2 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故由两个相关联的团队功能修复组成，主要影响团队频道的邀请、加入与消息同步体验。

第一个问题集中在团队邀请与入队链路。用户通过 Google 登录后，Team 页面的邀请区域不会自动从 "Sign in" 切换到 "Connecting…" 再到 "Copy an invite link"；中继隧道实际上已经在主进程中建立，但状态变化没有被广播到 Team 页面监听的 WebSocket 通道，导致用户无法确认邀请链接是否可用，只能刷新页面或重新进入。另一个表现是同一局域网内的两台机器无法互相加入团队：邀请链接只包含中继地址，当成员机器无法访问中继时，只会看到一句模糊的 `"fetch failed"`，即使主机就在同一局域网内也无法通过 LAN 地址加入。此外，出站中继 WebSocket 没有走用户配置的代理，代理网络环境下的用户无法建立中继连接。

第二个问题集中在频道消息同步。成员自己发送的消息在 WebSocket 事件丢失时不会出现在自己的界面上，可能直到重启应用后才出现；典型报告是：图片消息已成功到达组织者，但发送者本人看不到。根因是页面只加载一次频道历史，之后完全信任 `/ws/team` 的实时事件，没有补偿性同步。同时，回复人类成员时默认会召唤团队 Alma，造成不必要的 AI 介入。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-17 21:13 | 修复邀请块不联动、LAN 成员无法绕过不可达中继加入、中继 WebSocket 未走代理 | `15dc9843` |
| 2026-09-17 23:13 | 修复发送消息后及重连后频道不重新同步、回复人类成员误触发 Alma | `f9fd0a08` |

## 根因分析

### 问题 1：中继状态变化未广播到 `/ws/team`，邀请块无法实时更新

**文件**: `electron/mobile-relay-client.ts`, `electron/server.ts`

**问题**：Team 页面只监听 `/ws/team` 通道，但 `MobileRelayClient` 没有提供状态变化回调；服务端在 `broadcastLocal` 中把 `team_status` 只发送到了 `/ws/threads`，Team 页面无法收到。因此页面上的邀请块不会根据中继状态自动变化。

```typescript
// 问题代码 - electron/mobile-relay-client.ts
this.state = 'stopped';
this.state = 'connecting';
this.state = 'connected';
this.state = 'error';

// 问题代码 - electron/server.ts
broadcastLocal: (type, data) => this.broadcastThreadSync(type, data),

// 问题代码 - electron/server.ts
if (!shouldRun) return;
```

**修复**：`MobileRelayClient` 引入 `setState` 与 `onStateChange` 回调，所有状态变更都通知上层；服务端在 `broadcastLocal` 中增加对 `team_status` 的本地 `/ws/team` 广播，并在中继启动/停止时主动调用 `broadcastTeamStatus()`，同时兼顾 `/ws/threads` 与 `/ws/team`。

```typescript
// 修复代码 - electron/mobile-relay-client.ts
private setState(state: MobileRelayState): void {
    if (this.state === state) return;
    this.state = state;
    try {
        this.config.onStateChange?.(this.getStatus());
    } catch (error) {
        console.warn('[MobileRelay] onStateChange threw:', error);
    }
}

this.setState('stopped');
this.setState('connecting');
this.setState('connected');
this.setState('error');

// 修复代码 - electron/server.ts
broadcastLocal: (type, data) => {
    this.broadcastThreadSync(type, data);
    if (type === 'team_status') this.emitTeamLocal(JSON.stringify({ type, data, timestamp: new Date().toISOString(), team: true }));
},

if (!shouldRun) {
    this.broadcastTeamStatus();
    return;
}

onStateChange: () => this.broadcastTeamStatus(),
this.teamRelay.start();
console.log('[Team] relay tunnel started for', serverUrl);
this.broadcastTeamStatus();
```

### 问题 2：邀请链接只指向中继，缺少 LAN 回退导致局域网成员加入失败

**文件**: `electron/team/api.ts`, `electron/team/client.ts`

**问题**：原邀请链接格式为 `<hostUrl>#<code>`，只包含中继地址。当成员机器无法访问中继时，加入流程直接失败，即使主机与成员位于同一局域网内，也无法使用主机的 LAN 地址。同时 LAN 地址列表未排序，也可能包含不必要的 169.254 链路本地地址。

```typescript
// 问题代码 - electron/team/api.ts
export function parseInviteLink(raw: string): { hostUrl: string; code: string } | null {
    const m = /^(https?:\/\/[^#\s]+)#([A-Za-z0-9_-]+)$/.exec(raw.trim());
    return m ? { hostUrl: m[1], code: m[2] } : null;
}

const hostUrls = [...(relay.url ? [relay.url] : []), ...lanAddresses().map(ip => `http://${ip}:${port}`)];
// ...
link: relay.url ? `${relay.url}#${invite.code}` : null
```

**修复**：邀请链接格式扩展为 `#<code>,<ip>:<port>…`，最多携带 3 个主机 LAN 地址。成员端在传输层失败或中继端错误时，会依次尝试 LAN 地址；只有主机本地明确判定为无效或已使用的中继拒绝才是最终失败。同时 `lanAddresses()` 会过滤链路本地地址，并按常见家庭/办公网段排序。

```typescript
// 修复代码 - electron/team/api.ts
export function parseInviteLink(raw: string): { hostUrl: string; code: string; lan: string[] } | null {
    const m = /^(https?:\/\/[^#\s]+)#([A-Za-z0-9_-]+)((?:,[A-Za-z0-9.-]+:\d{1,5})*)$/.exec(raw.trim());
    if (!m) return null;
    const lan = m[3]
        .split(',')
        .filter(Boolean)
        .map(hp => `http://${hp}`);
    return { hostUrl: m[1], code: m[2], lan };
}

const LAN_HINTS_IN_LINK = 3;

export function buildInviteLink(relayUrl: string, code: string, lanUrls: string[]): string {
    const hints = lanUrls
        .map(u => u.replace(/^https?:\/\//, ''))
        .slice(0, LAN_HINTS_IN_LINK)
        .join(',');
    return `${relayUrl}#${code}${hints ? `,${hints}` : ''}`;
}

// 修复代码 - electron/team/api.ts
function lanAddresses(): string[] {
    const out: string[] = [];
    for (const list of Object.values(os.networkInterfaces())) {
        for (const iface of list ?? []) {
            if (iface.family === 'IPv4' && !iface.internal && !iface.address.startsWith('169.254.')) out.push(iface.address);
        }
    }
    const rank = (ip: string) => (ip.startsWith('192.168.') ? 0 : ip.startsWith('10.') ? 1 : 2);
    return out.sort((a, b) => rank(a) - rank(b));
}
```

### 问题 3：出站中继 WebSocket 未使用配置的代理

**文件**: `electron/mobile-relay-client.ts`

**问题**：主机隧道和成员流的出站中继 WebSocket 连接没有使用统一的网络代理 agent。在代理网络环境中，这类连接会失败，导致中继隧道无法建立。

```typescript
// 问题代码
ws = new WebSocket(`${base}/agent?th=${tokenHash}`, { maxPayload: 256 * 1024 * 1024 });
```

**修复**：通过 `getProxyNodeAgent()` 获取代理 agent，并在创建 WebSocket 时传入，使中继 WebSocket 与其他出站请求一致。

```typescript
// 修复代码
const agent = getProxyNodeAgent();
ws = new WebSocket(`${base}/agent?th=${tokenHash}`, { maxPayload: 256 * 1024 * 1024, ...(agent ? { agent } : {}) });
```

### 问题 4：TeamPage 只加载一次历史并信任 `/ws/team`，消息可能不会回到发送者屏幕

**文件**: `src/pages/TeamPage.tsx`

**问题**：页面首次进入频道时读取一次历史消息，随后完全依赖 `/ws/team` 的实时事件。如果 WebSocket 在发送消息时断开、中继不稳定，或者 `message_added` 扇出没有到达发送者渲染进程，那么自己的消息不会显示，直到重启应用后重新加载历史。修复前 WebSocket 建立后没有 `onopen` 补偿，发送成功后也没有重新拉取。

**修复**：新增 `sync` 函数，使用 `GET /messages` 获取频道消息，并按 `id` 进行增量合并，不会替换或丢弃已在屏幕上的消息。在以下时机触发：发送成功后、发送后 2 秒二次确认、WebSocket 重新打开、成员客户端重新连接。

```typescript
// 修复代码 - 新增 sync
const sync = useCallback(async (id: string) => {
    const epoch = loadEpoch.current;
    let list: TeamMessage[];
    try {
        list = await teamApiClient.getMessages(id);
    } catch {
        return;
    }
    if (epoch !== loadEpoch.current) return;
    setMessages(prev => {
        const known = new Map(prev.map(m => [m.id, m] as const));
        const fresh = list.filter(m => !known.has(m.id));
        if (fresh.length === 0) return prev;
        const byTime = (a: TeamMessage, b: TeamMessage) => new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime();
        return [...prev, ...fresh].sort(byTime);
    });
}, []);

// 修复代码 - WebSocket 打开时同步
ws.onopen = () => {
    if (channelIdRef.current) void sync(channelIdRef.current);
};

// 修复代码 - 成员客户端重新连接时同步
if (d?.state === 'connected') {
    void mutateChannels();
    if (channelIdRef.current) void sync(channelIdRef.current);
}

// 修复代码 - 发送成功后同步
void sync(channelId);
setTimeout(() => void sync(channelId), 2000);
```

### 问题 5：回复人类成员时默认触发 Alma

**文件**: `src/pages/TeamPage.tsx`

**问题**：原来的 `ask` 值来自全局开关或默认设置，无论回复对象是人类还是 AI。这导致回复人类成员时，团队 Alma 默认被召唤；同时在回复会话中切换开关还会直接修改长期生效的全局偏好。

```typescript
// 问题代码
const ask = askTeamAlma ?? (settings ? !hasOwnModel : false);

// 问题代码
onToggleAsk={() => setAskTeamAlma(!ask)}
```

**修复**：当回复对象是人类成员时，`ask` 默认关闭，除非用户在本次回复中明确打开；回复结束或取消后恢复到全局设置。切换开关也只在回复人类时影响本次回复，不再污染全局偏好。

```typescript
// 修复代码
const [replyAsk, setReplyAsk] = useState<boolean | null>(null);
const replyingToPerson = replyTo !== null && replyTo.role !== 'assistant';
useEffect(() => setReplyAsk(null), [replyTo]);
const ask = replyingToPerson ? replyAsk === true : (askTeamAlma ?? (settings ? !hasOwnModel : false));

// 修复代码
onToggleAsk={() => (replyingToPerson ? setReplyAsk(!ask) : setAskTeamAlma(!ask))}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `15dc9843` | fix(team): keep the invite block live and let LAN members join without the relay |
| `f9fd0a08` | fix(team): resync the channel after posting and after reconnecting |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **邀请流程卡住** | 高 | Google 登录完成后 Team 页面邀请块不自动更新，用户无法获取邀请链接，必须刷新或重进页面 |
| **LAN 加入失败** | 高 | 同一局域网内的成员无法在无法访问中继时加入团队，看到模糊的 `fetch failed` |
| **代理环境连接失败** | 中 | 配置了代理的机器无法建立中继 WebSocket 连接 |
| **自己发送的消息不显示** | 高 | WebSocket 事件丢失时，发送者自己的消息直到重启后才出现 |
| **Alma 误触发** | 中 | 回复人类成员时默认召唤团队 AI，产生不必要的 AI 干预 |
| **错误信息不可诊断** | 低 | 传输失败仅显示 `fetch failed`，用户无法判断是中继、代理还是 LAN 地址问题 |

## 经验教训

### 1. 事件广播必须明确每个通道的消费者

同一个事件可能被多个前端页面消费，但不同页面监听不同的 WebSocket 通道。服务端广播时不能默认只发一个通道，否则会出现“主进程状态已变化，UI 不更新”的假死问题。

**行动项**: 审查所有 `broadcast*` 方法，建立“事件类型 → 目标通道”对照表，确保 UI 状态变更能到达所有订阅方。

### 2. 网络链路应有可回退路径，且错误需可归因

当主路径不可用时，系统应提供备用路径，而不是直接失败。邀请链接携带 LAN 地址是一种实用回退；同时错误信息必须明确区分“不可达”“拒绝”“超时”等不同成因，否则用户无法自助排查。

**行动项**: 对关键入站/出站链路设计回退策略，并补充错误分类日志与用户可见的 cause 信息。

### 3. 前端不应完全信任增量事件，需有补偿同步机制

WebSocket 事件可能因连接断开或进程重启而丢失。对于需要严格展示的数据，如聊天消息，应该有“全量历史 + 增量事件 + 兜底对账”的同步模式，而不是只依赖增量事件。

**行动项**: 在消息展示页面加入定期或事件触发的对账同步，以服务端数据为准进行增量合并。

### 4. 回复上下文应独立管理 AI 触发策略

全局 AI 开关适用于普通发帖，但回复对象不同时语义也会变化。将回复时的决策与全局偏好混用会导致业务逻辑错误，并可能修改用户长期设置。

**行动项**: 对“回复”“私信”“普通发帖”等不同上下文分别管理 AI 触发状态，并确保临时状态不会回写为全局偏好。

## 预防措施

### 短期

- [ ] 添加 `team_status` 在 `/ws/team` 与 `/ws/threads` 的广播单元测试
- [ ] 添加邀请链接解析/构建测试，覆盖带 1、3、超过 3 个 LAN 地址的情况
- [ ] 在 TeamPage 增加 WebSocket 断开/重连后的消息对账测试
- [ ] 审查所有出站 WebSocket，确认已接入统一代理 agent
- [ ] 增加人类回复场景下 Alma 触发逻辑的 UI 测试

### 长期

- [ ] 统一 `/ws/threads` 与 `/ws/team` 的事件分发层，避免双通道不一致
- [ ] 引入服务端消息序列号或游标，客户端通过增量拉取实现可靠同步
- [ ] 为邀请链接定义版本化格式，未来增加更多回退地址时可平滑迁移
- [ ] 建立回复上下文策略模型，将 AI 介入规则与全局偏好解耦

## 相关文档

- `electron/mobile-relay-client.ts` - 中继客户端状态通知、代理 WebSocket 支持
- `electron/server.ts` - 团队状态广播、`team_status` 双通道发送
- `electron/team/api.ts` - 邀请链接解析/构建、LAN 地址收集与排序
- `electron/team/client.ts` - 团队成员加入时的 LAN 地址回退逻辑
- `src/pages/TeamPage.tsx` - 频道消息补偿同步、回复人类成员时的 Alma 触发策略