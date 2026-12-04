# Postmortem: Skills 自动选择问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-015 |
| **严重级别** | P1 - 高 (含 P0 级 OOM 崩溃) |
| **影响范围** | 使用 Skills 自动选择功能的用户 |
| **发生时间** | 2025-12-31 ~ 2026-01-03 |
| **持续时间** | 约 4 天 |
| **修复 Commits** | 7 个 |

## 事故描述

Skills 自动选择功能存在一系列从初始化到 OOM 崩溃的问题：

1. **Skills 未初始化就尝试自动选择**：静默失败
2. **null skillIds 未处理**：新线程无法触发自动模式
3. **AI 返回的 skill ID 不匹配**：有效选择被过滤掉
4. **自动选择的 skills 未持久化/显示**：用户看不到选择了什么
5. **内置工具未在 skill 注入后解析**：skill 的工具不可用
6. **OOM 崩溃**：加载完整消息内容导致内存耗尽
7. **Windows CRLF 行尾**：Windows 用户的 skills 不被识别

## 时间线

| 日期 | 时间 | 问题 | Commit |
|------|------|------|--------|
| 12-31 | 11:25 | Skills 未初始化 | `03bb3b4` |
| 12-31 | 11:51 | null skillIds 未处理 | `28080f7` |
| 12-31 | 11:57 | Skill ID 模糊匹配 | `2e439ad` |
| 12-31 | 13:36 | 持久化和显示 | `12cddf3` |
| 12-31 | 14:08 | 重新解析工具 | `a683dfd` |
| 01-03 | 03:33 | **OOM 崩溃修复** | `a1f9d29` |
| 01-03 | 03:58 | CRLF 行尾 | `600df1a` |

## 根因分析

### 问题 1: Skills 未初始化 (`03bb3b4`)

**问题**：自动选择尝试从 `skillsManager.getEnabledSkills()` 获取 skills，但未验证 skills 是否已加载。

**修复**：

```typescript
if (!skillsManager.isInitialized()) {
    await skillsManager.loadSkills();
}
```

同时扩展触发条件：

```typescript
// 修复前
const useAutoSkillSelection = threadSkillIds === AUTO_SKILL_SELECTION;

// 修复后
const useAutoSkillSelection = threadSkillIds === AUTO_SKILL_SELECTION ||
    (threadSkillIds === undefined && defaultSkillSelection === 'auto');
```

### 问题 2: null skillIds 未处理 (`28080f7`)

**问题**：数据库对新线程存储 `skillIds` 为 `null`，但条件检查只检查 `undefined`。

```typescript
// JavaScript: null !== undefined
// 所以 threadSkillIds === undefined 对 null 值返回 false
```

**修复**（1 行）：

```typescript
const useAutoSkillSelection = threadSkillIds === AUTO_SKILL_SELECTION ||
    ((threadSkillIds === undefined || threadSkillIds === null) && defaultSkillSelection === 'auto');
```

### 问题 3: Skill ID 模糊匹配 (`2e439ad`)

**问题**：AI 模型返回的 skill ID 可能与内部格式不完全匹配。例如 AI 返回 `"algorithmic-art"` 而实际 ID 是 `"document-skills:algorithmic-art"`。

**修复**：三层模糊匹配系统：

```typescript
// 1. 精确匹配
if (skillIdSet.has(aiReturnedId)) return aiReturnedId;

// 2. 后缀匹配（冒号后的部分）
for (const fullId of skillIdSet) {
    if (fullId.endsWith(':' + aiReturnedId)) return fullId;
}

// 3. 名称匹配（不区分大小写）
for (const skill of skills) {
    if (skill.name.toLowerCase() === aiReturnedId.toLowerCase()) return skill.id;
}
```

### 问题 4: 未持久化/显示 (`12cddf3`)

**问题**：
1. Skills 只在 `useAutoSkillSelection` 为 true 时保存到消息元数据
2. 前端 `message_updated` 处理器不认为 `autoSelectedSkills` 是重要元数据

**修复**：

```typescript
// 总是保存 skills 到元数据（移除多余的条件检查）

// 添加 autoSelectedSkills 到重要元数据检查
const importantMetadata = ['autoSelectedSkills', ...];
if (importantMetadata.some(key => message.metadata?.[key])) {
    // 触发 UI 刷新
}
```

### 问题 5: 内置工具未解析 (`a683dfd`)

**问题**：当 skills 被自动选择时，系统注入内置工具到 `effectiveToolKeys`。但 `selectedTools` 在此注入之前就已经解析了，导致 LLM 无法访问这些工具。

**修复**（3 行）：

```typescript
// 注入内置工具后重新解析
selectedTools = this.resolveToolSelection(effectiveToolKeys, threadId);
console.log('[Skills] Re-resolved selectedTools after injecting built-in tools:',
    Object.keys(selectedTools || {}));
```

### 问题 6: OOM 崩溃 (`a1f9d29`) - **严重**

**问题**：Skill 累积逻辑需要读取消息元数据中的 `autoSelectedSkills`。为此调用 `getMessagesByThreadId()` 加载**完整消息内容**，包括 base64 编码的图片。对于包含多个图片消息的线程，这可能轻易消耗数 GB 内存。

**修复**：添加只查询必要字段的轻量级方法：

```typescript
// 新方法 - 只查询 id 和 metadata
getMessageMetadataByThreadId(threadId: string): Array<{ id: string; metadata: any }> {
    return this.db
        .select({
            id: chatMessages.id,
            metadata: chatMessages.metadata,
        })
        .from(chatMessages)
        .where(eq(chatMessages.threadId, threadId))
        .orderBy(asc(chatMessages.timestamp))
        .all();
}
```

### 问题 7: CRLF 行尾 (`600df1a`)

**问题**：SKILL.md 解析器使用 `\n` 行尾的正则匹配 YAML frontmatter。Windows Git 默认将 LF 转换为 CRLF（`autocrlf = true`），导致从 GitHub 克隆的 skills 在 Windows 上无法识别。

**修复**：

```typescript
private parseSkillMd(content: string) {
    // 标准化 CRLF 为 LF 以实现跨平台兼容
    const normalizedContent = content.replace(/\r\n/g, '\n');

    const frontmatterMatch = normalizedContent.match(/^---\n([\s\S]*?)\n---\n?([\s\S]*)$/);
    // ...
}
```

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **自动选择静默失败** | 高 | Skills 未初始化或 null 检查失败 |
| **有效选择被丢弃** | 中 | AI 返回的 ID 不精确匹配 |
| **无用户反馈** | 中 | 看不到选择了哪些 skills |
| **Skill 工具不工作** | 高 | 工具未重新解析 |
| **OOM 崩溃** | **严重** | 含图片的线程崩溃应用 |
| **Windows 用户受阻** | 中 | 克隆的 skills 不被识别 |

## 经验教训

### 1. 初始化守卫是必要的

所有管理器类在使用前应该检查初始化状态。

**行动项**: 为所有管理器添加初始化检查。

### 2. null vs undefined 需要显式处理

JavaScript 的 `null` 和 `undefined` 是不同的。数据库值通常是 `null`。

**行动项**: 使用 `== null` 同时捕获两者。

### 3. AI 输出需要宽松验证

AI 生成的标识符可能与预期格式不完全匹配。使用模糊匹配和标准化。

**行动项**: 为 AI 输出建立验证最佳实践。

### 4. 状态变化后重新运行依赖计算

当状态变化时（如注入工具），所有依赖的计算都应该重新运行。

**行动项**: 建立状态依赖图，确保正确的更新顺序。

### 5. 只查询需要的数据

当只需要元数据时，不要加载完整内容。这是性能和稳定性的关键。

**行动项**: 审查所有数据库查询，添加轻量级变体。

### 6. 早期标准化平台差异

行尾差异应该在文件读取时处理，而非在解析时发现问题。

**行动项**: 建立跨平台文件处理规范。

## 预防措施

### 短期

- [ ] 添加 skills 自动选择的端到端测试
- [ ] 添加 OOM 场景的压力测试
- [ ] 添加 Windows CI 测试

### 长期

- [ ] 实现数据库查询的列选择最佳实践
- [ ] 建立 AI 输出验证框架
- [ ] 添加内存使用监控

## 数据库查询最佳实践

```typescript
// 错误 - 加载所有字段
const messages = getMessagesByThreadId(threadId);
const metadata = messages.map(m => m.metadata);

// 正确 - 只加载需要的字段
const metadata = getMessageMetadataByThreadId(threadId);

// 模式
interface LightweightQuery<T> {
    // 只返回需要的字段
    getMetadataOnly(): Pick<T, 'id' | 'metadata'>[];
    getIdsOnly(): string[];
    getCountOnly(): number;
}
```

## 相关文档

- `electron/skills/skillsManager.ts` - Skills 管理器
- `electron/server.ts` - 自动选择逻辑
- `electron/database-sqlite.ts` - 数据库查询
