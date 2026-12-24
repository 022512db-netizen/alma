# Postmortem: 输出净化与诊断地址采集修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-211 |
| **严重级别** | P2 - 中等（输出污染 / 资源控制缺陷） |
| **影响范围** | 使用 Bash / run_script 工具的用户；尤其输出中包含 URL、监听地址或超大 stdout/stderr 的线程 |
| **发生时间** | 2026-08-30 01:26:02 +0800 ~ 2026-08-30 01:28:31 +0800 |
| **持续时间** | 修复提交间隔约 3 分钟；相关缺陷自 v0.4.7 引入 run_script 清洗策略以来可能一直存在 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个相互独立的输出处理缺陷，均在 2026-08-30 被修复。

第一，线程资源聚合器 `aggregateThreadResources` 在采集 Bash / run_script 工具输出中的服务器 URL 时，没有结合命令语义判断。它会将任何符合 URL 模式的字符串都当作“线程产出”推送到 Outputs 面板。用户反复执行 `ssh vps 'sudo ss -lntp'` 后，产出面板被远程主机的 `0.0.0.0`、`127.0.0.1` 等监听地址填满。这些地址并非本机可达资源，且一旦脱离宿主、端口和命令上下文，就无法区分和复用。网络诊断命令（`ss`、`netstat`、`lsof`、`nmap`）输出的地址清单也会被误判为开发服务器公告。

第二，PTC 的 `run_script` 工具虽然早在 v0.4.7 就定义了清洗 profile，但该工具在装配时被注入到已经完成 hook 包装的 tool map 中，导致 `run_script` 执行器完全绕过了 `cleanToolResult`、溢出落盘和脱敏链路。结果是：用户脚本产生的超大 stdout/stderr 以原始形态直接进入 provider 请求。实际案例中，116M 字符的 stderr 触发 OpenAI 单字段 10MB 限制被拒绝；2.6M 字符的 stdout 转换为约 815k context tokens，直接导致上下文窗口溢出。存储层虽然展示了 50k 的回退截断，但 provider 请求仍携带原始负载，二者不一致给排障带来误导。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-30 01:26:02 | 修复 PTC run_script 结果未经过工具清洗管线的问题 | `f4a3c609` |
| 2026-08-30 01:28:31 | 修复 Bash/run_script 输出采集诊断监听地址的问题 | `eada0ae8` |

## 根因分析

### 问题 1：Bash/run_script 输出采集缺少命令上下文过滤

**文件**: `src/lib/aggregateThreadResources.ts`

**问题**：

`collectMessageResources` 在处理 Bash / run_script 输出时，只依据 `SERVER_URL_RE` 匹配 URL，不检查命令本身。它默认所有 URL 都是本地开发服务器公告。远程 SSH 命令输出中的地址属于远程主机；`ss` / `netstat` 等网络诊断输出是清单而非交付物；一个输出中出现多个不同地址时，通常是列表而不是服务器启动公告。此外，`0.0.0.0` 是绑定通配地址，用户无法直接打开，但原来的逻辑会原样推送。

```typescript
// 问题代码
if (toolName === 'Bash' || toolName === 'run_script') {
    const out = (toolPart as { output?: unknown }).output;
    if (out == null) continue;
    const text = outputToText(out);
    if (!text) continue;
    const matches = text.match(SERVER_URL_RE);
    if (!matches) continue;
    for (const m of matches) {
        const url = normalizeServerUrl(m);
        pushOutput({ type: 'website', target: url });
    }
}
```

**修复**：

在采集前先提取命令文本，对远程 SSH 命令和网络诊断命令直接跳过；对输出中的多个不同匹配去重，并将 4 个以上不同地址视为“列表”而非服务器公告；对幸存地址中的 `0.0.0.0` 归一化为 `localhost`，保证推送的地址实际可达。

```typescript
// 修复代码
if (toolName === 'Bash' || toolName === 'run_script') {
    const input = (toolPart as { input?: { command?: unknown; code?: unknown } }).input;
    const commandText = [input?.command, input?.code].filter(v => typeof v === 'string').join('\n');
    // 远程命令输出中的 127.0.0.1 / 0.0.0.0 属于远程主机
    if (/\bssh\s/.test(commandText)) continue;
    // 网络诊断列表是清单，不是交付物
    if (/\b(ss|netstat|lsof|nmap)\b/.test(commandText)) continue;

    const out = (toolPart as { output?: unknown }).output;
    if (out == null) continue;
    const text = outputToText(out);
    if (!text) continue;
    const matches = text.match(SERVER_URL_RE);
    if (!matches) continue;

    const distinct = new Set(matches.map(m => normalizeServerUrl(m)));
    if (distinct.size >= 4) continue;
    for (const url of distinct) {
        // 0.0.0.0 是绑定通配地址，不是可打开的地址
        pushOutput({ type: 'website', target: url.replace('//0.0.0.0', '//localhost') });
    }
}
```

---

### 问题 2a：工具注入顺序错误导致 `run_script` 绕过 toolHooks 清洗管线

**文件**: `electron/tools/ptcExecutorTool.ts`

**问题**：

`injectPtcExecutor` 被调用时，外部工具 map 已经先完成了 `wrapToolsWithHooks` 包装，而 `run_script` 是在包装之后直接注入的。原实现把未经 hooks 包装的 `createPtcExecutorTool` 结果直接赋值给 `tools.run_script`，导致该工具执行器不会经过 `cleanToolResult`、`spillOverflow` 或脱敏处理。v0.4.7 为 `run_script` 添加的清洗 profile 从未真正生效。

```typescript
// 问题代码
try {
    tools.run_script = createPtcExecutorTool(
        { ...tools },
        { apiBaseUrl: apiBaseUrl || getPtcApiBaseUrl() }
    );
} catch (err) {
    console.error('[PTC] Failed to create run_script executor:', err);
}
```

**修复**：

先创建执行器，再显式用 `wrapToolsWithHooks` 包装它，然后赋回 `tools.run_script`，确保 `run_script` 与主会话、子代理中的其他工具一样经过完整清洗管线。

```typescript
// 修复代码
const created = createPtcExecutorTool(
    { ...tools },
    { apiBaseUrl: apiBaseUrl || getPtcApiBaseUrl() }
);
// run_script 在每个装配点都是在 tool map 完成 hook 包装之后才注入；
// 如果不在这里也包装，它会完全绕过 toolHooks：无 cleanToolResult、溢出落盘、脱敏。
const wrapped = wrapToolsWithHooks({ run_script: created });
tools.run_script = wrapped.run_script;
```

同时导入新增：

```typescript
import { toolHooksContext, wrapToolsWithHooks } from './toolHooks';
import { spillOverflow } from './overflowStore';
```

---

### 问题 2b：`run_script` 源头缺少硬限制，超大输出仍可能进入消息流

**文件**: `electron/tools/ptcExecutorTool.ts`

**问题**：

即便 `run_script` 已经经过 toolHooks 清洗，原返回结构仍直接使用 `result.stdout` 和 `result.stderr`。如果未来某个装配路径再次忘记包装该工具，超大字符串仍可能直接进入消息流。此前用户案例中，116M 字符 stderr 和 2.6M 字符 stdout 正是因为缺少源头硬限制才最终到达 provider。

```typescript
// 问题代码
return {
    success: result.success,
    stdout: result.stdout,
    stderr: result.stderr || undefined,
    exitCode: result.exitCode,
    error: result.error,
    // ...
};
```

**修复**：

在 `createPtcExecutorTool` 的返回逻辑中加入 `hardCap`，对 stdout / stderr 进行 256,000 字符的硬上限截断；截断前先通过 `spillOverflow` 落盘保存完整内容，并在截断结果后附加溢出文件路径标记，保证内容不丢失且不会无限占用消息流。

```typescript
// 修复代码
const hardCap = (value: string | undefined, fieldKey: string): string | undefined => {
    const MAX = 256_000;
    if (!value || value.length <= MAX) return value;
    const spill = spillOverflow({ toolName: 'run_script', fieldKey, content: value });
    const pointer = spill
        ? `; full output saved to ${spill.path} — read it with Read offset/limit or grep`
        : '';
    return `${value.slice(0, MAX)}\n...[run_script ${fieldKey} hard-capped: ${value.length} chars${pointer}]`;
};

return {
    success: result.success,
    stdout: hardCap(result.stdout, 'stdout'),
    stderr: hardCap(result.stderr || undefined, 'stderr'),
    exitCode: result.exitCode,
    error: result.error,
    // ...
};
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 线程资源聚合器设计 | 输出采集只看文本模式，未结合命令类型和命令来源（本地/远程） |
| PTC 工具装配顺序 | tool map 先包 hooks，后注入 run_script，导致清洗管线被绕过 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `f4a3c609` | 修复 PTC run_script 结果未经过工具清洗管线的问题 |
| `eada0ae8` | 修复 Bash/run_script 输出采集诊断监听地址的问题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **输出污染** | 中 | Outputs 面板被远程主机 `0.0.0.0` / `127.0.0.1` 监听地址填满，误导用户点击不可达地址 |
| **大型输出绕过清洗** | 高 | 未脱敏的脚本 stdout/stderr 被直接发送给模型供应商，可能包含敏感信息 |
| **请求字段超限** | 高 | 116M 字符 stderr 触发 OpenAI 10MB 单字段限制，导致工具调用失败 |
| **上下文窗口溢出** | 高 | 2.6M 字符 stdout 转换为约 815k context tokens，造成对话/代理中断 |
| **存储与线上请求不一致** | 中 | 本地存储显示 50k 回退截断，但 provider 请求仍携带原始结果，排障被误导 |
| **资源浪费** | 中 | 超大输出可能造成内存、网络和 token 消耗异常 |

## 经验教训

### 1. 输出采集必须与命令语义绑定

仅凭文本模式判断是否为可交付资源是不可靠的。远程命令中的 `127.0.0.1` / `0.0.0.0` 并不属于本机；网络诊断命令输出的是清单而非服务器地址。资源聚合器必须结合命令类型、命令来源和匹配数量等上下文信息来过滤。

**行动项**: 在 Bash / run_script 输出解析逻辑中建立命令语义白名单/黑名单；覆盖 SSH 远程命令、网络诊断命令和多地址列表场景，并补充对应单元测试。

### 2. 工具装配顺序是清洗管线的隐性契约

`run_script` 是在工具 map 已经被 hooks 包装之后注入的。直接给工具 map 新增执行器会导致它绕过清洗、溢出和脱敏。任何工具注入都必须遵守与现有工具一致的包装流程，不能直接赋值。

**行动项**: 建立统一的工具装配入口或装配器，禁止在调用点手动直接新增执行器；增加静态检测或集成测试，确保所有 executor 都经过 `wrapToolsWithHooks` 和 `cleanToolResult`。

### 3. 清洗层之外仍需源头硬限制

只依赖外层清洗管线无法防止未来装配路径再次出现遗漏。应在高风险工具执行器内部设置硬上限，并在截断前溢出落盘，避免超大字符串进入消息流。

**行动项**: 对 stdout / stderr 等高风险输出字段增加源端上限和溢出文件路径标记；在 provider 请求发送前增加字段大小检查与告警。

## 预防措施

### 短期

- [ ] 审计 `injectPtcExecutor` 所有调用点，确认 `run_script` 均经过 hooks 包装，并增加断言或日志
- [ ] 在 provider 请求发送前增加消息字段大小检查，防止超大字段再次到达 API
- [ ] 补充 `aggregateThreadResources` 的单元测试，覆盖 `ssh`、`ss`、`netstat`、`lsof`、`nmap` 以及多地址列表
- [ ] 增加一个 mock provider 集成测试，使用真实 `run_script` 工具调用打印 3,000,000 字符，断言后续 provider 请求携带的是清洗后的结果

### 长期

- [ ] 设计统一工具装配器，确保任意注入工具都无法绕过 `wrapToolsWithHooks` / `cleanToolResult` / `spillOverflow`
- [ ] 将资源聚合器的输出采集与命令上下文元数据（本地/远程、命令类型）绑定，避免依赖启发式 URL 匹配
- [ ] 把工具结果清洗抽象为所有工具执行的强制中间件，与工具注册和装配顺序解耦
- [ ] 增加 E2E 测试覆盖超长输出、远程 SSH 命令和诊断命令场景，并监控 provider 请求字段大小

## 相关文档

- `src/lib/aggregateThreadResources.ts` - 线程资源聚合逻辑，包含 Bash/run_script URL 采集修复
- `src/lib/aggregateThreadResources.test.ts` - 新增 URL 采集单元测试，覆盖 ssh、ss 和列表场景
- `electron/tools/ptcExecutorTool.ts` - PTC 执行器注入修复与输出硬限制
- `electron/tools/toolHooks.ts` - 工具清洗管线，提供 `wrapToolsWithHooks` 和相关上下文
- `electron/tools/overflowStore.ts` - 溢出落盘存储，`spillOverflow` 的来源