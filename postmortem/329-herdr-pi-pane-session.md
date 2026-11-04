# Postmortem: Herdr Pi 窗格会话处理异常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-329 |
| **严重级别** | P2 - 一般（功能异常 / 用户体验问题） |
| **影响范围** | 使用 Herdr Pi 智能体窗格且尚未安装 herdr 扩展，或 Pi 在首次消息前被扫描到的用户 |
| **发生时间** | 2026-11-04 |
| **持续时间** | 约 1 天（问题于 2026-11-04 集中发现并修复，实际存在时间未记录） |
| **修复 Commits** | 2 个 |

## 事故描述

在 Herdr 环境中，Pi 智能体窗格的会话关联存在两类异常，均导致聊天窗格无法正确显示 Pi 的实际工作内容：

1. **会话标签粘滞在旧会话上**：Pi 在收到第一条消息之前不会写入任何会话文件。如果 Alma 在 Pi 尚未写入自己的会话文件时扫描到该窗格，并且该工作目录下只有一个属于更早 Pi 实例的会话文件，Alma 会错误地将该旧会话分配给当前 Pi 窗格。更严重的是，这个标签一旦写入，之前不会被重新检查，因此即使当前 Pi 后来写入了自己的会话文件，聊天界面仍然显示旧会话内容或空白。

2. **会话报告缺少必要字段导致被静默丢弃**：Alma 通过 `pane.report_agent_session` 向 herdr 报告 Pi 会话。但 herdr 对来自 `herdr:pi` 源的会话报告有严格要求：必须携带 `session_start_source` 字段，且仅接受 `new`、`resume` 或 `fork` 三种原因。旧代码在构造报告时遗漏了该字段，herdr 收到后虽然返回 `ok`，但内部直接丢弃了命名请求，导致窗格一直未被命名，聊天停留在“agent 尚未写任何内容”，而 composer 中却显示 Pi 正在正常工作。

这两类问题相互独立但都会造成“聊天窗格与 Pi 实际会话脱节”的用户体验，属于功能性缺陷。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 16:51:09 | 修复 Pi 无扩展时聊天不显示：补齐 `session_start_source` | `eb64ed3e` |
| 2026-11-04 16:51:10 | 修复 Pi 窗格会话标签粘滞旧会话：重新扫描并限制移动条件 | `a17fc259` |

## 根因分析

### 问题 1：已标记 Pi 窗格被过滤导致会话标签永远不更新

**文件**: `electron/herdr/core-source.ts`

**问题**：  
`HerdrCoreSource.snapshot()` 在扫描 Pi 窗格时，原本使用 `!p.agent_session` 条件过滤，只处理尚未拥有会话标签的窗格。然而 Pi 在第一条消息之前不会写会话文件，因此在文件夹中只有旧会话文件时，`alone` 条件为真，`piSessionIn` 会错误地返回旧会话 ID 并写入标签。由于该窗格此后已经拥有 `agent_session`，下一轮扫描会被过滤掉，导致标签永远不会被更新为 Pi 后来真正写入的会话。

```typescript
// 问题代码
const piPanes = panes.filter(p => p.agent === 'pi' && !p.agent_session && p.cwd);
for (const p of piPanes) {
    if (!this.pi.has(p.pane_id)) this.pi.set(p.pane_id, now);
    if (p.pid && !this.piStarts.has(p.pid)) this.askStart(p.pid);

    const began = (p.pid && this.piStarts.get(p.pid)) || this.pi.get(p.pane_id)!;
    const alone = piPanes.filter(q => q.cwd === p.cwd).length === 1;
    const id = piSessionIn(this.home, p.cwd!, began - 60_000, claimed, alone);
    if (id) {
        claimed.add(id);
        found.push({ address: p.pane_id, value: `pi:id:${id}` });
    }
}
```

**修复**：  
移除 `!p.agent_session` 过滤，让所有 Pi 窗格每次都参与扫描。同时在计算 `alone` 条件时增加 `!had` 约束，确保已经拥有标签的 Pi 不会被 `alone` 路径再次绑定到文件夹中“最后写入”的会话文件，只允许其迁移到自 Pi 启动以来新建的会话。这样既能纠正早期错误猜测，又能保护已恢复（resumed）的 Pi 不被误迁移到旧文件。

```typescript
// 修复代码
const piPanes = panes.filter(p => p.agent === 'pi' && p.cwd);
for (const p of piPanes) {
    const had = p.agent_session?.value;
    if (!this.pi.has(p.pane_id)) this.pi.set(p.pane_id, now);
    if (p.pid && !this.piStarts.has(p.pid)) this.askStart(p.pid);

    const began = (p.pid && this.piStarts.get(p.pid)) || this.pi.get(p.pane_id)!;
    const alone = piPanes.filter(q => q.cwd === p.cwd).length === 1;
    const id = piSessionIn(this.home, p.cwd!, began - 60_000, claimed, alone && !had);
    if (id) {
        claimed.add(id);
        found.push({ address: p.pane_id, value: `pi:id:${id}` });
    }
}
```

### 问题 2：`pane.report_agent_session` 缺少 `session_start_source` 字段

**文件**: `electron/herdr/index.ts`、`electron/herdr/pi-session.ts`

**问题**：  
herdr 服务端对 `source: 'herdr:pi'` 的会话报告有验证逻辑：只接受带有 `session_start_source` 字段且值为 `new`、`resume` 或 `fork` 的报告。旧代码在调用 `pane.report_agent_session` 时手动构造参数，完全没有包含该字段。服务端没有拒绝请求，而是返回 `ok` 后静默丢弃，导致会话命名失败。

```typescript
// 问题代码
const params = {
    pane_id: paneId,
    source: 'herdr:pi',
    agent: 'pi',
    seq: Date.now() * 1_000_000,
    agent_session_id: sessionId,
};
this.client.call('pane.report_agent_session', params, 2_000)
    .catch(err => console.warn(`[herdr] naming ${paneId}'s pi session failed: ${err}`));
```

**修复**：  
引入 `piSessionReport` 工具函数，统一生成符合 herdr 接口契约的报告参数。该函数显式添加 `session_start_source: 'resume'`，因为 Alma 命名的会话是“已经开始、由窗格接管”的语义，恰好属于 `resume`，既可用于首次命名，也可用于后续迁移。

```typescript
// 修复代码
export function piSessionReport(paneId: string, sessionId: string, now = Date.now()) {
    return {
        pane_id: paneId,
        source: 'herdr:pi',
        agent: 'pi',
        seq: now * 1_000_000,
        agent_session_id: sessionId,
        session_start_source: 'resume',
    };
}
```

```typescript
// 调用侧
this.client
    .call('pane.report_agent_session', piSessionReport(paneId, sessionId), 2_000)
    .catch(err => console.warn(`[herdr] naming ${paneId}'s pi session failed: ${err}`));
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `a17fc259` | 修复 Herdr Pi 窗格在首次扫描时粘滞旧会话的问题；每次扫描重新检查标签，且已标记 Pi 只迁移到自其启动以来新建的会话 |
| `eb64ed3e` | 修复 Pi 无扩展时聊天窗格不显示会话内容的问题；为 `pane.report_agent_session` 补齐 `session_start_source: 'resume'` |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **会话显示错误** | 中 | Pi 窗格可能显示旧 Pi 实例的会话内容，而非当前 Pi 的实际对话 |
| **会话内容缺失** | 中 | Pi 已在 composer 中正常工作，但聊天窗格一直显示“agent 尚未写任何内容” |
| **用户困惑** | 中 | 用户无法将 composer 中的执行过程与聊天记录对应，可能误认为 Pi 未工作或会话丢失 |
| **恢复会话被误迁移** | 低 | 已恢复的 Pi 会话可能被错误迁移到文件夹中最后写入的旧会话文件 |

## 经验教训

### 1. 一次性会话标签不可信，必须持续重验证

当会话身份来源于文件系统且文件可能延迟写入时，一旦写入标签就不再看，会导致状态失真。Pi 会话文件在第一条消息后才出现，早期推断可能是临时的，必须允许后续扫描纠正。

**行动项**：审查所有基于文件推断会话的模块，确保推断结果在条件变化时可被重新评估。

### 2. “ok” 响应不等于请求被接受

后端可能出于兼容或宽松处理返回 `ok` 但实际忽略请求。缺少必填字段时，客户端必须自行校验请求负载是否符合契约，而不能仅依赖响应状态。

**行动项**：为所有 RPC 调用建立类型化参数定义和单元测试，确保不会遗漏必填字段；服务端在丢弃请求时应记录警告日志。

### 3. 状态迁移必须区分“首次猜测”和“已确认标签”

已明确标记的实体与尚未标记的实体在选择策略上应有区别。`alone` 等启发式只适用于未标记场景，否则会错误覆盖已恢复的会话。

**行动项**：在会话关联逻辑中引入明确的状态机（未标记 → 猜测 → 已确认），并禁止启发式规则覆盖已确认状态。

## 预防措施

### 短期

- [ ] 添加单元测试覆盖 Pi 在首次扫描后才写入会话文件的场景（已在 `core.test.ts` 中实现）
- [ ] 添加测试确保 `piSessionReport` 包含 `session_start_source` 且值属于 `new / resume / fork`（已在 `pi-session.test.ts` 中实现）
- [ ] 审查 `pane.report_agent_session` 的调用点，确保所有 `herdr:pi` 报告均使用 `piSessionReport`

### 长期

- [ ] 将 `pane.report_agent_session` 的参数类型化为 TypeScript interface，编译期检查必填字段
- [ ] 为服务端会话报告处理增加结构化日志，记录被丢弃的报告及原因
- [ ] 设计 Pi 窗格会话状态的显式状态机，避免临时猜测永久化
- [ ] 增加端到端测试覆盖“Pi 第一条消息后才写会话文件”的真实时序

## 相关文档

- `electron/herdr/core-source.ts` - Herdr 核心源，负责扫描 Pi 窗格并关联会话文件
- `electron/herdr/core.test.ts` - 核心源单元测试，新增“Pi 先被猜测、后写会话文件”的回归用例
- `electron/herdr/index.ts` - Herdr 服务入口，调用 `pane.report_agent_session` 报告 Pi 会话
- `electron/herdr/pi-session.ts` - Pi 会话查找与报告工具，新增 `piSessionReport`
- `electron/herdr/pi-session.test.ts` - Pi 会话工具单元测试，新增报告格式校验用例