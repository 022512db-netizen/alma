# Memory 系统与 sqlite-vec 原生模块加载故障事后分析

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | INC-024 |
| **严重程度** | P1 - 高 |
| **影响范围** | Memory 功能完全不可用（打包后应用）、嵌入模型切换失效、首条消息记忆提取失败 |
| **事故时间** | 2025-12-04 06:19 ~ 2025-12-06 00:57 (约 42 小时) |
| **修复提交数** | 11 个修复提交 |
| **涉及文件** | electron/memory-service.ts, electron/server.ts, electron/database-sqlite.ts, electron-builder.yml, src/components/settings/MemorySettings.tsx, src/components/ChatMessageCard.tsx |

## 事故描述

本次事故涉及 Alma 应用的 Memory（记忆）系统多个层面的问题，主要分为三大类：

1. **sqlite-vec 原生模块加载失败**：在打包后的 Electron 应用中，sqlite-vec 向量数据库扩展无法正确加载，导致整个 Memory 功能不可用。

2. **嵌入模型管理缺陷**：用户切换嵌入模型时，系统无法正确处理向量维度变化，也无法正确触发重建流程，且状态无法跨设置窗口重开保持。

3. **记忆提取逻辑缺陷**：首条消息无法触发记忆提取、记忆提取 prompt 过于宽松导致提取大量无用信息、去重逻辑不够智能。

## 时间线

| 时间 | 事件 |
|------|------|
| 2025-12-04 06:19 | `8581662` 发现首条消息无法触发记忆提取的问题并修复 |
| 2025-12-04 06:39 | `c25a965` 引入 LLM 驱动的去重机制，替换基于阈值的简单去重 |
| 2025-12-04 14:10 | `e9f5ffe` 发现打包应用中 sqlite-vec 无法加载，实现自定义路径解析器 |
| 2025-12-04 17:42 | `c2ca9ce` 发现 sqlite-vec 包名格式错误（使用了 `macos/aarch64` 而非 `darwin/arm64`） |
| 2025-12-04 18:19 | `cb1f295` 优化记忆提取 prompt，避免提取无关信息 |
| 2025-12-04 22:11 | `ac3f3d0` 增强 sqlite-vec 错误处理和诊断，添加 macOS entitlements |
| 2025-12-05 23:37 | `27af947` 修复从 null 切换嵌入模型时无法触发重建的问题 |
| 2025-12-05 23:40 | `d6b5fa7` 修复切换不同维度嵌入模型时向量表维度不匹配问题 |
| 2025-12-06 00:29 | `96e4524` 改进搜索错误信息展示 |
| 2025-12-06 00:39 | `6dfec65` 修复重建 UI 状态管理问题 |
| 2025-12-06 00:57 | `9e5b9f9` 修复重建状态无法跨设置窗口保持的问题 |

## 根因分析

### 根因 1: sqlite-vec 原生模块路径解析失败

**问题描述**：sqlite-vec 是一个 SQLite 扩展，提供向量存储和相似度搜索能力。在开发环境中通过 npm 包的默认加载器可以正常工作，但在打包后的 Electron 应用中完全无法加载。

**根本原因**：

1. **原生模块未被正确解包**：Electron 打包时将 node_modules 压缩到 asar 归档中，但 SQLite 扩展（.dylib/.so/.dll）是原生二进制文件，必须解包到文件系统才能被 SQLite 加载。

2. **包名格式错误**：代码中使用了错误的平台/架构命名：

```typescript
// 错误的命名 (e9f5ffe 中的代码)
const os = platform === 'win32' ? 'windows' : platform === 'darwin' ? 'macos' : 'linux';
const cpuArch = arch === 'arm64' ? 'aarch64' : 'x86_64';
// 生成的包名: sqlite-vec-macos-aarch64 (不存在)

// 正确的命名 (c2ca9ce 修复后)
const os = platform === 'win32' ? 'windows' : platform;  // darwin, not macos
const cpuArch = arch;  // arm64, not aarch64
// 生成的包名: sqlite-vec-darwin-arm64 (正确)
```

3. **缺少 macOS 代码签名 entitlements**：在 macOS hardened runtime 环境下，加载未签名的动态库需要特定的 entitlements：

```xml
<!-- build/entitlements.mac.plist (ac3f3d0 添加) -->
<key>com.apple.security.cs.disable-library-validation</key>
<true/>
<key>com.apple.security.cs.allow-dyld-environment-variables</key>
<true/>
```

**修复方案**：

```yaml
# electron-builder.yml - 确保原生模块被解包
asarUnpack:
  - '**/*.node'
  - '**/*.dylib'
  - '**/*.so'
  - '**/*.dll'
  - '**/better-sqlite3/**'
  - '**/sqlite-vec/**'
  - '**/sqlite-vec-darwin-*/**'
  - '**/sqlite-vec-linux-*/**'
  - '**/sqlite-vec-windows-*/**'
```

```typescript
// electron/memory-service.ts - 自定义路径解析器
function getSqliteVecLoadablePath(): string {
    const extensionSuffix = platform === 'win32' ? 'dll' : platform === 'darwin' ? 'dylib' : 'so';
    const os = platform === 'win32' ? 'windows' : platform;
    const cpuArch = arch;
    const packageName = `sqlite-vec-${os}-${cpuArch}`;
    const fileName = `vec0.${extensionSuffix}`;

    if (app?.isPackaged) {
        const resourcesPath = process.resourcesPath;
        // 在 app.asar.unpacked 中查找
        return path.join(resourcesPath, 'app.asar.unpacked', 'node_modules', packageName, fileName);
    }
    // 开发环境使用默认加载器
    // ...
}
```

### 根因 2: 嵌入模型切换时向量维度不兼容

**问题描述**：用户从一个嵌入模型（如 text-embedding-3-small，1536 维）切换到另一个模型（如 text-embedding-3-large，3072 维）时，重建功能失败或生成错误的向量。

**根本原因**：向量表在创建时指定了固定维度，切换模型后没有重建表结构：

```typescript
// 原始代码只是清空数据，不重建表
async rebuildAllEmbeddings(provider, onProgress) {
    // 错误：只清空数据，表结构维度不变
    this.sqlite.exec('DELETE FROM memory_embeddings');
    // ...
}
```

**修复方案** (`d6b5fa7`)：

```typescript
async rebuildAllEmbeddings(provider, onProgress) {
    // 1. 先生成一个嵌入来检测新维度
    const firstEmbedding = await this.generateEmbedding(allMemories[0].content, provider);
    const newDimensions = firstEmbedding.length;

    console.log(`[MemoryService] New embedding model dimensions: ${newDimensions}`);

    // 2. 删除旧表，用新维度重建
    this.sqlite.exec('DROP TABLE IF EXISTS memory_embeddings');
    this.sqlite.exec(`
        CREATE VIRTUAL TABLE memory_embeddings USING vec0(
            memory_id TEXT PRIMARY KEY,
            embedding FLOAT[${newDimensions}]
        )
    `);

    // 3. 重新插入所有嵌入
    // ...
}
```

### 根因 3: 嵌入模型变更检测逻辑缺陷

**问题描述**：首次设置嵌入模型时（storedEmbeddingModel 为 null），系统不会提示需要重建。

**根本原因**：条件判断逻辑错误：

```typescript
// 错误的逻辑 - 只在 storedEmbeddingModel 不为 null 时才检查
const needsRebuild = storedEmbeddingModel !== null &&
    settings.memory.embeddingModel &&
    storedEmbeddingModel !== settings.memory.embeddingModel;
```

**修复方案** (`27af947`)：

```typescript
// 正确的逻辑 - 当 storedModel 为 null 且有 memories 时也需要重建
const needsRebuild =
    storedModelLoaded &&           // 确保已加载存储的模型
    stats && stats.total > 0 &&    // 有记忆需要重建
    currentModelId &&              // 用户已选择模型
    storedEmbeddingModel !== currentModelId;  // null !== 'model' 也为 true
```

### 根因 4: 首条消息无法触发记忆提取

**问题描述**：对话的第一条消息无法触发记忆提取功能。

**根本原因**：记忆提取函数接收的是原始 messages 参数，在首条消息时只包含用户消息，长度 < 2 导致被跳过：

```typescript
// 原始代码 - messages 不包含刚保存的助手回复
this.summarizeAndStoreMemories(threadId, messages, model, provider, messageStorageId)
```

**修复方案** (`8581662`)：

```typescript
// 从数据库获取最新消息，包含刚保存的助手回复
const freshMessages = databaseService.getMessagesByThreadId(threadId).map(m => m.message);
this.summarizeAndStoreMemories(threadId, freshMessages, model, provider, messageStorageId)
```

### 根因 5: 记忆去重策略不够智能

**问题描述**：基于向量相似度阈值的去重无法准确判断语义重复。

**根本原因**：简单的阈值比较无法处理措辞不同但语义相同的记忆：

```typescript
// 原始代码 - 简单阈值去重
const DEDUP_THRESHOLD = 0.85;
const existingMatches = await memoryService.searchMemories(embedding, {
    limit: 1,
    threshold: DEDUP_THRESHOLD,
});
if (existingMatches.length > 0) {
    // 认为是重复，跳过
    continue;
}
```

**修复方案** (`c25a965`)：两阶段 LLM 验证：

```typescript
// Stage 1: 向量搜索找候选
const candidates = await memoryService.searchMemories(embedding, {
    limit: 5,
    threshold: 0.3,  // 较低阈值，宁多勿漏
});

if (candidates.length > 0) {
    // Stage 2: LLM 判断是否真的重复
    const dedupPrompt = `New memory to add: "${op.content}"
Existing memories:
${candidateList}

Is the new memory essentially a duplicate of any existing memory?
Respond with ONLY a JSON object:
- If duplicate: {"isDuplicate": true, "reason": "...", "duplicateOf": <number>}
- If not duplicate: {"isDuplicate": false}`;

    const dedupResult = await generateText({
        model: aiModel,
        messages: [{ role: 'user', content: dedupPrompt }],
    });
    // 解析 LLM 响应决定是否添加
}
```

### 根因 6: 记忆提取 Prompt 过于宽松

**问题描述**：LLM 提取了大量无用的临时信息，如"用户正在生成一张猫的图片"、"当前请求涉及眨眼表情"等。

**根本原因**：原始 prompt 没有明确指导 LLM 区分重要信息和临时信息：

```typescript
// 原始 prompt 过于简单，没有明确的排除规则
export const MEMORY_SUMMARIZATION_PROMPT = `You are a memory management assistant. Your task is to:
1. Extract important information from the conversation...`;
```

**修复方案** (`cb1f295`)：重写 prompt，添加明确的 DO/DON'T 示例：

```typescript
export const MEMORY_SUMMARIZATION_PROMPT = `You are a memory management assistant...

## Core Principle: Quality Over Quantity

**Ask yourself before adding any memory:**
- Will this information be useful in future conversations?
- Is this a stable fact about the user, not a fleeting detail?

**DO NOT extract:**
- Trivial details from the current task (e.g., "User is generating an image of a cat")
- One-time requests or transient context
- Information only relevant to the current conversation
- Temporary states that will be irrelevant in minutes

**Default to NO_MEMORY** - most conversations don't contain memorable information

Example of GOOD memories:
[
  {"operation": "add", "content": "User is a backend developer who prefers Go over Python", "durability": "permanent"}
]

Example of BAD memories (DO NOT create these):
- "User is asking about image generation" (transient task)
- "Current request involves a character with a winking smile" (trivial detail)`;
```

## 用户影响

1. **Memory 功能完全失效**：打包后的应用无法加载 sqlite-vec，导致 Memory 功能完全不可用，用户无法使用个性化记忆功能。

2. **嵌入模型切换失败**：用户尝试切换到更高质量的嵌入模型时，系统无法正确处理，可能导致搜索结果异常或完全无法搜索。

3. **记忆数据质量差**：由于 prompt 过于宽松，系统存储了大量无用的临时信息，既浪费存储空间，也降低了记忆检索的准确性。

4. **首次对话无记忆**：新对话的第一条消息无法被记忆，导致用户感觉记忆功能"有时工作有时不工作"。

5. **设置状态丢失**：重建提示在设置窗口关闭后消失，用户可能忘记完成重建操作，导致记忆搜索异常。

## 经验教训

### 应该做的 (What Went Well)

1. **非阻塞初始化设计**：将 Memory 服务初始化设为非阻塞，即使 sqlite-vec 加载失败也不影响主数据库功能。

2. **详细的诊断日志**：添加了详尽的路径解析和加载过程日志，大大加速了问题定位。

3. **LLM 辅助去重**：使用 LLM 进行语义去重比简单阈值更准确，是正确的架构决策。

### 需要改进 (What Went Wrong)

1. **原生模块打包测试不足**：在开发环境中测试通过不代表打包后也能工作，应建立完整的打包后测试流程。

2. **跨平台命名假设错误**：错误假设了 npm 包的命名规范（macos vs darwin），应查阅文档或检查实际包结构。

3. **状态管理设计不完善**：设置窗口的状态没有持久化考虑，重要状态应存储在后端或使用全局状态管理。

4. **Prompt 工程重视不够**：记忆提取 prompt 过于简单，没有充分考虑 LLM 的行为模式和边界情况。

## 预防措施

### 短期措施

1. **[已完成]** 添加 sqlite-vec 服务状态 API (`/api/memories/status`)，便于前端检测和提示用户。

2. **[已完成]** 在 CI 流程中添加调试步骤，检查打包后的 sqlite-vec 文件位置和签名状态。

3. **[已完成]** 改进错误信息展示，在 UI 中显示详细的错误原因而非通用错误。

### 长期措施

1. **建立打包后自动化测试**：在 CI 中添加打包后应用的冒烟测试，至少验证核心功能模块能正常加载。

2. **原生模块加载统一抽象**：创建统一的原生模块加载层，处理开发/打包环境差异，包含完整的错误恢复逻辑。

3. **Prompt 版本管理**：将重要的 LLM prompts 视为代码资产，建立版本控制和 A/B 测试机制。

4. **状态持久化策略**：建立前端状态分类标准，明确哪些状态需要持久化到后端，哪些可以是临时的。

5. **跨窗口状态同步**：实现完整的 WebSocket 状态同步机制，确保多窗口场景下状态一致性。

---

**文档版本**: 1.0
**最后更新**: 2025-12-06
**作者**: 系统自动生成
