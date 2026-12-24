# Postmortem: Crystal 结晶功能开发

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-202 |
| **严重级别** | P2 - 一般 (功能缺陷 / 资源治理风险) |
| **影响范围** | 所有使用 Crystal / 结晶功能的用户；依赖被动提取与语义扫描的线程；需要将正式晶体固定到项目或查看晶体间关系的用户 |
| **发生时间** | 2026-08-24 00:49 ~ 2026-08-24 01:21 |
| **持续时间** | 约 32 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

Crystal 结晶功能首版提交 `20b85e75` 实现了从用户反复称呼到正式 @-object 的基础管线，包括被动 LLM 提取、确定性分散门控、匿名轮廓、晶核候选、六类清单校验、用户确认路径，以及新增的 `crystal` 引用类型。该提交完成了功能闭环，但在验证与后续使用中暴露出四个关键缺陷：

1. **被动提取与语义扫描无开关**：每个用户轮次都会触发一次小模型调用，语义扫描也无法关闭，导致长期使用中的模型成本与延迟不可控。
2. **成熟门槛与休眠窗口硬编码**：轮廓、晶核的 count/turns/spread 以及休眠天数全部固定，用户无法根据工作节奏调整；同时配置缺乏服务端归一化，存在阶段定义被非法值破坏的风险。
3. **晶体间关系不可见**：由同一批材料凝聚成的多个晶体无法被用户发现，可能造成重复对象和认知负担。
4. **正式晶体缺少项目固定入口**：虽然底层引用 URI 支持固定，但正式晶体尚未被端到端验证为可常驻注入项目上下文的实体。

提交 `70d54cc0` 作为第二阶段修复，新增预算旋钮、服务端配置归一化与不变量保护、晶体关系推导，以及正式晶体 pinning 的端到端验证。本次事故未造成数据丢失或安全泄漏，但影响了资源治理和 Crystal 工作流的完整性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-24 00:49 | feat(crystal): 结晶 — the pre-object stage of @-objects | `20b85e75` |
| 2026-08-24 01:21 | feat(crystal): pinning, budget dials, derived relations | `70d54cc0` |

## 根因分析

### 核心问题：资源型自动化功能缺少用户治理，服务端硬编码关键阈值，衍生对象缺乏可观测性

初版 Crystal 管线将大量运行策略写死为常量，并把小模型调用作为默认行为。这在功能验证阶段可行，但进入真实用户工作流后会迅速暴露成本、灵活性与可维护性问题。

### 问题 1: 被动提取与语义扫描无条件执行，资源消耗不可控

**文件**: `electron/crystal/extractor.ts`

**问题**: 初版在 `extractForThread` 中无条件调用 `scanSeedsSemantically`，并且在 `generateSmallText` 存在时无条件启动 passive path。没有任何用户可配置的开关。这意味着只要存在小模型生成函数，每个用户轮次都会产生一次小模型调用；语义扫描即使没有错过词也会承担计算开销。

```typescript
// 问题代码
import { recordTermOccurrences, scanSeedsForTurn, scanSeedsSemantically, sweepIdleNuclei, type Broadcast } from './service';
...
async function extractForThread(threadId: string, broadcast: Broadcast): Promise<void> {
    const thread = databaseService.getThreadWithMessages(threadId);
    if (!thread) return;
    for (const row of thread.messages) {
        ...
        const missed = scanSeedsForTurn(rawText, occ, broadcast);
        await scanSeedsSemantically(missed, rawText, occ, broadcast);

        // Passive path — needs the clerk.
        if (!generateSmallText) continue;
```

**修复**: 引入 `getCrystalConfig()`，在提取函数开始时读取配置；语义扫描和被动路径分别由 `config.semanticScanEnabled` 与 `config.passiveEnabled` 控制。

```typescript
// 修复代码
import { getCrystalConfig, recordTermOccurrences, ... } from './service';
...
    const thread = databaseService.getThreadWithMessages(threadId);
    if (!thread) return;
    const config = getCrystalConfig();
    for (const row of thread.messages) {
        ...
        const missed = scanSeedsForTurn(rawText, occ, broadcast);
        if (config.semanticScanEnabled) await scanSeedsSemantically(missed, rawText, occ, broadcast);

        // Passive path — needs the clerk, and the user may have switched off
        // its per-turn small-model spend entirely.
        if (!config.passiveEnabled || !generateSmallText) continue;
```

### 问题 2: 成熟门槛与休眠窗口硬编码，且缺少服务端归一化与业务不变量

**文件**: `electron/crystal/service.ts`

**问题**: `recordTermOccurrences` 和 `sweepIdleNuclei` 直接使用 `THRESHOLDS.contour`、`THRESHOLDS.nucleus`、`THRESHOLDS.dormantAfterMs`。用户无法调整这些值以适应不同会话密度。同时，如果后续加入配置 UI 但不做服务端约束，非法输入（例如 `count: -5`，或 `nucleus` 比 `contour` 更容易达成）会让“轮廓—晶核”阶段定义崩塌。

```typescript
// 问题代码
export function recordTermOccurrences(terms: string[], occ: TermOccurrence, broadcast: Broadcast): TurnRecordResult {
    ...
        } else if (row.status === 'latent' && meets(sets, row.count, THRESHOLDS.contour)) {
...
        if (row.status === 'contour' && meets(sets, row.count, THRESHOLDS.nucleus)) {
...
export function sweepIdleNuclei(): void {
    const cutoff = Date.now() - THRESHOLDS.dormantAfterMs;
```

**修复**: 新增 `CrystalConfig`、`DEFAULT_CONFIG`、`getCrystalConfig()` 与 `normalizeConfig()`。`recordTermOccurrences` 和 idle sweep 读取配置。`normalizeConfig` 对所有数值做 `clampInt`，并强制执行“晶核不能比轮廓更容易达成”的不变量；休眠窗口也从毫秒常量改为可配置的 `dormantDays`。

```typescript
// 修复代码
    const config = getCrystalConfig();
...
        } else if (row.status === 'latent' && meets(sets, row.count, config.contour)) {
...
        if (row.status === 'contour' && meets(sets, row.count, config.nucleus)) {
...
export function sweepIdleNuclei(): void {
    const cutoff = Date.now() - getCrystalConfig().dormantDays * 24 * 3600_000;
```

```typescript
// normalizeConfig 关键不变量
export function normalizeConfig(input: Record<string, unknown>): CrystalConfig {
    const gate = (v: unknown, d: { count: number; turns: number; spread: number }) => {
        const o = (v ?? {}) as Record<string, unknown>;
        return {
            count: clampInt(o.count, 2, 200, d.count),
            turns: clampInt(o.turns, 2, 200, d.turns),
            spread: clampInt(o.spread, 1, 50, d.spread),
        };
    };
    const contour = gate(input.contour, DEFAULT_CONFIG.contour);
    const nucleus = gate(input.nucleus, DEFAULT_CONFIG.nucleus);
    // A nucleus can never be easier to reach than a contour — the stages
    // would collapse into each other and "轮廓" would stop meaning anything.
    nucleus.count = Math.max(nucleus.count, contour.count);
    nucleus.turns = Math.max(nucleus.turns, contour.turns);
    nucleus.spread = Math.max(nucleus.spread, contour.spread);
    return {
        passiveEnabled: input.passiveEnabled !== false,
        semanticScanEnabled: input.semanticScanEnabled !== false,
        contour,
        nucleus,
        dormantDays: clampInt(input.dormantDays, 1, 3650, DEFAULT_CONFIG.dormantDays),
    };
}
```

### 问题 3: 晶体详情缺少关系推导，重叠材料无法被发现

**文件**: `electron/crystal/api.ts`, `electron/crystal/service.ts`

**问题**: `GET /api/crystal/:id` 只返回晶体自身的材料、清单和校验结果，没有返回与它共享形成材料的其他晶体。当多个晶核/正式晶体由同一批 message、turn 或 bundle 凝聚而成时，用户无法识别它们可能是同一事物的多个侧面，也无法决定是否合并。

```typescript
// 问题代码 - GET /api/crystal/:id 返回
res.json({
    ...crystal,
    checklist: JSON.parse(crystal.checklist || '{}'),
    materials,
    validation,
    checklistSpec: crystal.type ? CHECKLIST_SPECS[crystal.type as CrystalType] : null,
    termStats: term
        ? {
              count: term.count,
              turns: JSON.parse(term.turn_ids).length,
              threads: JSON.parse(term.thread_ids).length,
              days: JSON.parse(term.days).length,
          }
        : null,
});
```

**修复**: 在 `service.ts` 中新增 `relatedCrystals(id, limit)`，计算两个晶体的共享材料数量；`GET /api/crystal/:id` 返回 `related` 字段。关系是可验证的事实，不包含 AI 对语义的判断。

```typescript
// 修复代码 - service
export interface CrystalRelation {
    id: string;
    name: string;
    stage: string;
    origin: string;
    /** How many formation materials the two crystals literally share. */
    shared: number;
}

export function relatedCrystals(id: string, limit = 8): CrystalRelation[] {
    const mine = new Set(databaseService.crystalListMaterials(id).map(m => `${m.kind}:${m.ref}`));
    if (!mine.size) return [];
    const out: CrystalRelation[] = [];
    for (const other of databaseService.crystalList()) {
        if (other.id === id) continue;
        let shared = 0;
        for (const m
        ...
    }
    return out.sort((a, b) => b.shared - a.shared).slice(0, limit);
}

// 修复代码 - api
res.json({
    ...crystal,
    checklist: JSON.parse(crystal.checklist || '{}'),
    materials,
    validation,
    checklistSpec: crystal.type ? CHECKLIST_SPECS[crystal.type as CrystalType] : null,
    related: relatedCrystals(crystal.id),
    termStats: term
        ? { count: term.count, turns: ..., threads: ..., days: ... }
        : null,
});
```

### 问题 4: 缺少配置读写 API 与设置 UI，用户无法控制 Crystal 运行策略

**文件**: `electron/crystal/api.ts`, `src/components/settings/DataSettings.tsx`, `src/services/crystalApiClient.ts`

**问题**: 初版没有提供 Crystal 配置的读写端点，前端设置页也没有预算旋钮。即使用户希望关闭被动路径、关闭语义扫描或降低轮廓门槛，也没有可操作入口。后端没有一个持久化到 `settings.crystal` 的规范配置对象。

**修复**: 新增 `GET /api/crystal/config` 与 `PUT /api/crystal/config`。GET 返回当前配置、默认值和固定槽位容量；PUT 通过 `normalizeConfig` 归一化后保存到数据库设置，并通过 `crystal_config_changed` 广播。前端设置页新增预算旋钮与说明文案。

```typescript
// 修复代码
app.get('/api/crystal/config', (_req: Request, res: Response) => {
    res.json({ config: getCrystalConfig(), defaults: DEFAULT_CONFIG, seedSlots: THRESHOLDS.seedSlots });
});

app.put('/api/crystal/config', (req: Request, res: Response) => {
    try {
        const next = normalizeConfig((req.body ?? {}) as Record<string, unknown>);
        const raw = databaseService.getSettings();
        const parsed = raw ? JSON.parse(raw.settingsData) : {};
        parsed.crystal = next;
        databaseService.saveSettings(JSON.stringify(parsed));
        deps.broadcast('crystal_config_changed', next);
        res.json({ config: next });
    } catch (err) {
        fail(res, err);
    }
});
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `20b85e75` | feat(crystal): 结晶 — the pre-object stage of @-objects：实现被动提取、确定性门控、清单校验、用户确认路径与 `crystal` 引用类型 |
| `70d54cc0` | feat(crystal): pinning, budget dials, derived relations：新增预算旋钮、配置归一化、关系推导与正式晶体项目固定验证 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **资源消耗失控** | 高 | 被动路径每个用户轮次触发一次小模型调用，且语义扫描无条件执行；长会话/多线程会持续累积成本与延迟 |
| **配置不可控** | 中 | 轮廓/晶核门槛和休眠窗口硬编码，用户无法根据工作负载调整 |
| **晶体关系不可见** | 中 | 由同一批材料形成的重叠晶体无任何展示，用户可能重复维护或遗漏合并 |
| **上下文集成缺失** | 中 | 正式晶体无法被当作项目级常驻对象固定，不能自动进入每个线程的 system prompt |
| **配置破坏风险** | 低 | 若 UI 后续接入但没有服务端归一化，非法值可能让 `nucleus <= contour`，导致阶段定义失效 |

## 经验教训

### 1. 资源型 AI 功能必须有显式开关和预算控制

被动路径每轮消耗小模型调用，不可能对所有用户默认长期开启。提供关闭开关不是可选项，而是资源治理基线。设置文案还应明确说明“关闭后不会追溯挖掘关闭期间的轮次”。

**行动项**: 审查所有后台/被动 AI 提取功能，确保每个消耗模型调用的路径都有显式开关，并在关闭时零调用。

### 2. 用户可调参数必须在服务端做归一化与业务不变量校验

不能信任 UI 传入合法值。数值要 clamp，阶段关系要保护，尤其是 `nucleus` 不能比 `contour` 更容易达成。否则阶段会崩塌，业务含义失效。

**行动项**: 制定服务端配置校验规范，要求所有用户可调参数在持久化前经过 `normalize*` 类函数，并覆盖非法输入测试。

### 3. 衍生对象必须提供可核查的关系推导

由同一批材料形成的晶体不应依赖 AI 来判断“它们是否有关”。直接用材料指针计算共享数量是确定的、可点击验证的事实。这既避免 AI 幻觉，又把合并/拆分决定留给用户。

**行动项**: 为所有衍生对象提供基于底层材料或指针对撞的 `related*` 函数，并确保 UI 可