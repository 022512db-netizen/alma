# Postmortem: API错误处理与异常信息修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-109 |
| **严重级别** | P1 - 高优先级（核心功能异常、影响错误诊断与恢复） |
| **影响范围** | 所有通过 `electron/server.ts` 提供的 API 接口用户；尤其是消息生成失败、模型/线程/消息/Provider 相关接口报错时的用户与开发排障流程 |
| **发生时间** | 2026-04-12 ~ 2026-04-13 |
| **持续时间** | 约 20 小时 17 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个彼此相关的服务端错误处理问题，均位于 `electron/server.ts`：

1. **生成流程异常处理二次失败**：在消息生成逻辑中，`messageStorageId` 使用 `let` 声明在 `try` 代码块内部，但在对应的 `catch` 中又被用于清理卡住的工具状态。由于 JavaScript/TypeScript 的块级作用域限制，一旦生成流程在 `messageStorageId` 完成赋值之前抛错，`catch` 中访问该变量会触发新的 `ReferenceError`。这会导致原始异常被遮蔽，且工具状态清理逻辑无法执行，用户侧可能看到生成失败后工具仍长期处于 “Pending” 状态。

2. **API 错误响应长期返回泛化信息**：`server.ts` 中 160+ 个 `catch`/错误处理分支统一采用硬编码文案，例如 `"Failed to get models"`、`"Failed to get thread"`。真实异常仅输出到控制台，未返回给调用方。这使得前端、调用方和用户在发生故障时无法获知具体失败原因，造成“看得到失败，看不到原因”的排障盲区，显著增加故障定位成本，也放大了第一类问题的影响。

这不是数据泄漏或数据损坏类事故，但属于**错误处理链路失效**与**诊断信息缺失**叠加的高优先级可用性问题。其影响覆盖面广，涉及生成、线程、消息、模型、Provider、Timeline 等大量 API 端点。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-12 17:08 | 修复生成异常处理中的 `ReferenceError`，避免 `catch` 块访问未定义的 `messageStorageId` | `4f15bbe2` |
| 2026-04-13 13:25 | 批量修复 `server.ts` 中 API 错误响应，向客户端返回真实错误详情而非泛化文案 | `fca4e3d2` |

## 根因分析

### 问题 1: `catch` 块访问 `try` 内部块级变量，导致异常处理再次抛错

**文件**: `electron/server.ts`

**问题**：  
在生成流程的 `executeGeneration` 异步函数中，`messageStorageId` 在 `try` 内部声明：

- 该变量用于标识消息存储记录，供后续“卡住工具状态修复”逻辑使用。
- 但清理逻辑写在 `catch` 中。
- 当 `try` 中更早的步骤抛出异常时，`catch` 会访问一个作用域外变量，触发新的 `ReferenceError`。
- 结果是：真正的生成错误被二次异常覆盖，`fixMessageStuckToolStates(...)` 无法可靠执行，工具 UI 可能永久停留在“Pending”。

这是一个典型的**异常处理路径未经过完整验证**的问题：主流程代码假定变量一定已完成初始化，但异常路径恰恰发生在初始化未完成时。

```typescript
// 问题代码
let uiMessageId = databaseService.generateId();
let messageStorageId = `${threadId}--${uiMessageId}`;
```

```typescript
// 问题代码
this.fixMessageStuckToolStates(messageStorageId, stuckToolErrorText);
```

**修复**：  
修复分为两步：

1. 将 `messageStorageId` 的声明提升到 `try` 之前，确保 `catch` 块始终可见该变量；
2. 在 `catch` 中增加空值保护，仅在 `messageStorageId` 已成功赋值时执行清理逻辑。

这样可以保证：
- 不会再因为异常处理逻辑本身导致新的 `ReferenceError`；
- 若错误发生在消息 ID 建立之前，系统也能安全跳过该清理步骤；
- 原始异常可以按预期继续向外层重试/处理逻辑传递。

```typescript
// 修复代码
// Declare messageStorageId before try so it's accessible in catch for stuck tool cleanup
let messageStorageId: string | undefined;
```

```typescript
// 修复代码
let uiMessageId = databaseService.generateId();
messageStorageId = `${threadId}--${uiMessageId}`;
```

```typescript
// 修复代码
if (messageStorageId) {
    this.fixMessageStuckToolStates(messageStorageId, stuckToolErrorText);
}
```

**深层原因**：

- **对块级作用域理解不充分**：`let` 在 `try` 内声明后，不会暴露给 sibling `catch`。
- **异常路径设计不足**：清理逻辑依赖于“主流程中途一定成功初始化”的前提，但这与异常处理的目的相冲突。
- **缺少故障注入测试**：未覆盖“在 `messageStorageId` 赋值之前抛错”的场景，因此问题长期未被自动化测试发现。

---

### 问题 2: API 层统一返回泛化错误文案，真实错误仅存在于控制台日志

**文件**: `electron/server.ts`

**问题**：  
`server.ts` 中大量 API 接口在 `catch` 中采用如下模式：

- 记录 `console.error(...)`
- 返回固定的 500 JSON 文案，例如：
  - `Failed to get models`
  - `Failed to get thread`
  - `Failed to update provider`
  - `Failed to get messages`

这种实现方式在“对外暴露错误”上过于保守，导致：

1. 前端无法根据错误详情做针对性提示；
2. 用户无法判断是配置问题、网络问题、权限问题，还是数据损坏；
3. 自动化排障、客服支持、开发调试均需要额外读取本地/服务端日志；
4. 当异常在客户端现场复现、但开发无法实时获取日志时，定位成本极高。

从提交说明可知，这种模式存在于 `server.ts` 中 **160+** 个 `catch`/错误处理分支，影响面非常广。

```typescript
// 问题代码
res.status(500).json({ error: 'Failed to get system fonts' });
```

```typescript
// 问题代码
res.status(500).json({ error: 'Failed to get models' });
```

```typescript
// 问题代码
res.status(500).json({ error: 'Failed to get thread' });
```

```typescript
// 问题代码
res.status(500).json({ error: 'Failed to delete message' });
```

**修复**：  
将错误响应统一改为“原有上下文文案 + 真实异常信息”的形式：

- 若 `error instanceof Error`，返回其 `message`
- 否则使用 `String(error)` 做兜底转换

这样既保留接口语义上下文，又向调用方暴露可诊断的具体错误信息。

```typescript
// 修复代码
res.status(500).json({ error: `Failed to get system fonts: ${error instanceof Error ? error.message : String(error)}` });
```

```typescript
// 修复代码
res.status(500).json({ error: `Failed to get models: ${error instanceof Error ? error.message : String(error)}` });
```

```typescript
// 修复代码
res.status(500).json({ error: `Failed to get thread: ${error instanceof Error ? error.message : String(error)}` });
```

```typescript
// 修复代码
res.status(500).json({ error: `Failed to delete message: ${error instanceof Error ? error.message : String(error)}` });
```

**受影响接口示例**：  
从 diff 可见，至少包括以下类别：

- 系统能力类：`get system fonts`
- 搜索/线程类：`search threads`、`get threads`、`get thread`、`create thread`、`update thread`、`delete thread`、`branch thread`、`activate thread`、`switch thread`
- Provider 类：`load providers`、`authenticate provider`、`logout`、`get provider accounts`、`remove provider account`、`refresh quotas`、`create/update/delete/test provider`
- 模型类：`get models`、`get provider models`、`fetch provider models`、`update provider models`
- 消息类：`get messages`、`get subagent messages`、`delete message`、`rollback to message`
- 时间线/统计类：`get agent crew timeline`、`get mission harness timeline`、`get thread diff stats`、`get context usage`

**深层原因**：

- **错误处理策略偏“隐藏细节”**：系统更关注“接口统一返回失败”，而不是“接口返回可操作的失败原因”。
- **历史代码模式复制扩散**：固定文案写法被广泛复制到 160+ 处，形成系统性问题。
- **缺少统一错误响应抽象**：如果存在统一的 `sendApiError(res, context, error)` 工具函数，这类问题不会在全文件大规模重复出现。
- **缺少面向用户诊断的产品视角**：日志对开发者可见，但对用户与前端不可见，造成信息不对称。

---

### 问题 3: 错误可见性不足放大了主故障的排障成本

**文件**: `electron/server.ts`

**问题**：  
从两个修复提交的关系看，本次事故不是两个孤立 bug，而是一个**错误处理体系问题**：

- 第一类 bug 让异常处理链路本身出错；
- 第二类 bug 又让客户端无法看到真实错误。

结果是，当生成流程失败时：

1. 内部可能先发生真实业务错误；
2. `catch` 中再发生 `ReferenceError` 或清理失败；
3. 前端最终只收到泛化文案；
4. 用户无法判断失败点；
5. 开发者需要依赖控制台逐层还原。

这说明系统在“错误传播、错误清理、错误暴露”三个层次上缺少一致性设计。

**问题代码模式**：

```typescript
// 问题代码
console.error('Error getting models:', error);
res.status(500).json({ error: 'Failed to get models' });
```

**修复方向**：

```typescript
// 修复代码
console.error('Error getting models:', error);
res.status(500).json({ error: `Failed to get models: ${error instanceof Error ? error.message : String(error)}` });
```

**深层原因**：

- 没有建立“异常处理代码必须比主流程更稳健”的工程规范；
- 没有建立“错误响应必须可诊断”的 API 设计规范；
- 没有通过统一封装和测试来约束错误处理质量。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `4f15bbe2` | fix: hoist messageStorageId declaration to fix ReferenceError in catch block |
| `fca4e3d2` | fix: expose real error details in all API error responses instead of generic messages |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **消息生成失败后的状态异常** | 高 | 生成过程中发生错误时，工具状态清理可能失败，导致工具长期显示为 Pending |
| **原始错误被遮蔽** | 高 | `catch` 路径中的 `ReferenceError` 可能覆盖真实生成异常，增加定位难度 |
| **API 错误信息不可诊断** | 高 | 大量接口仅返回泛化错误文案，用户无法知道真实失败原因 |
| **前端错误提示能力不足** | 中 | 前端无法基于具体异常内容给出针对性引导或恢复建议 |
| **支持与开发排障成本增加** | 中 | 需要依赖控制台/日志而非接口响应进行分析，现场问题难以远程诊断 |
| **整体可用性感知下降** | 中 | 用户看到“失败”但不知道“为什么失败”，对系统稳定性与透明度产生负面感知 |

## 经验教训

### 1. 异常处理代码必须独立于主流程初始化顺序

清理、回滚、补偿逻辑经常运行在“部分初始化完成”甚至“尚未初始化完成”的状态下。因此，异常路径不能依赖只在 `try` 中局部声明的变量，也不能假定前置步骤一定执行成功。

**行动项**: 为所有 `try/catch` 中的补偿逻辑建立检查清单，重点审查 `catch/finally` 对局部变量、外部资源和半初始化对象的依赖。

### 2. API 错误响应必须具备可诊断性

“统一返回失败”并不等于“良好错误处理”。如果真实错误只存在于日志中，用户、前端和支持团队都无法有效行动。错误响应至少应包含上下文和真实异常摘要，并在必要时做敏感信息脱敏。

**行动项**: 抽象统一的 API 错误响应函数，规范返回格式、错误码、用户可见消息与内部日志字段。

### 3. 避免在大型文件中复制粘贴错误处理模式

`server.ts` 中 160+ 处相似 `catch` 说明问题不是单点疏漏，而是模式化扩散。只要基础模式错误，就会在全局复制。大型入口文件尤其需要统一封装与自动化约束。

**行动项**: 将重复的 `catch + res.status(500).json(...)` 重构为共享工具函数，并增加 lint/静态检查，阻止新增硬编码泛化错误响应。

## 预防措施

### 短期
- [ ] 为消息生成流程增加异常注入测试，覆盖“在 `messageStorageId` 赋值前抛错”的场景
- [ ] 扫描 `electron/server.ts` 中所有 `catch/finally`，检查是否存在块级作用域、未初始化变量、空值补偿缺失问题
- [ ] 为 API 错误响应建立统一格式校验，确保不再返回无诊断价值的纯泛化文案
- [ ] 在前端增加对返回错误详情的展示与上报，提升现场问题可观测性

### 长期
- [ ] 将 `server.ts` 的错误处理重构为统一中间件/辅助函数，例如 `formatApiError()` 或 `sendApiError()`
- [ ] 建立错误分类体系（用户错误、配置错误、依赖错误、系统错误），配套标准错误码
- [ ] 推动 `server.ts` 拆分模块，降低单文件中错误处理模式复制扩散的风险
- [ ] 建立覆盖“错误路径”的自动化测试规范，而不仅仅验证成功路径

## 相关文档

- `electron/server.ts` - 本次事故的唯一涉及文件；包含生成流程异常处理与大量 API 路由错误响应逻辑