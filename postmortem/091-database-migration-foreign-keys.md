# Postmortem: 数据库迁移和外键修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-091 |
| **严重级别** | P0 - 严重 (应用完全无法启动) |
| **影响范围** | 所有用户，API 服务器启动失败 |
| **发生时间** | 2026-03-08 16:07 ~ 2026-03-08 16:54 |
| **持续时间** | 约 47 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

数据库架构迁移过程中出现严重问题，导致应用完全无法启动。核心问题是 SQLite 表重建迁移在 HMR (Hot Module Reload) 环境下被中断，导致：

1. **外键引用损坏**：`gallery_images` 和 `usage_records` 表的外键仍指向已删除的 `chat_messages_old` 表
2. **启动失败**：每次启动时出现 "no such table: main.chat_messages_old" 错误，API 服务器无法启动
3. **主键丢失**：`chat_messages` 表的 `id` 列丢失 PRIMARY KEY 约束
4. **事务状态不一致**：迁移过程被中断，留下临时表和不一致的外键引用

这是一个阻塞性故障，完全阻止了应用的正常运行。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 03-08 16:07 | **初始问题**：添加 NOT NULL 约束移除迁移 | `8b2ff724` |
| 03-08 16:48 | 移除危险的表重建迁移，添加安全清理 | `9a15666b` |
| 03-08 16:54 | **最终修复**：修复损坏的外键引用 | `b7dbce78` |

## 根因分析

### 问题 1: 危险的表重建迁移设计

**文件**: `electron/database-sqlite.ts`

**问题**：使用表重建方式来移除 NOT NULL 约束，在开发环境 HMR 重启时被中断

```typescript
// 问题代码
this.sqlite.exec('BEGIN TRANSACTION');
this.sqlite.exec("UPDATE chat_messages SET metadata = '{}' WHERE metadata IS NULL");
this.sqlite.exec(newSql);
this.sqlite.exec(`INSERT INTO chat_messages_new (${colNames}) SELECT ${colNames} FROM chat_messages`);
this.sqlite.exec('DROP TABLE chat_messages');
this.sqlite.exec('ALTER TABLE chat_messages_new RENAME TO chat_messages');
this.sqlite.exec('COMMIT');
```

**修复**：使用更安全的方法，避免表重建

```typescript
// 修复代码
try {
    this.sqlite.exec("UPDATE chat_messages SET metadata = '{}' WHERE metadata IS NULL");
} catch {}
// Clean up any leftover temp table from a previous failed migration attempt
try {
    this.sqlite.exec('DROP TABLE IF EXISTS chat_messages_new');
} catch {}
```

### 问题 2: 外键引用指向错误的表名

**文件**: `electron/database-sqlite.ts`

**问题**：表重建过程将 `chat_messages` 重命名为 `chat_messages_old`，但其他表的外键约束仍指向旧表名

```sql
-- 问题：其他表的外键仍然引用已删除的表
FOREIGN KEY (message_id) REFERENCES chat_messages_old(id)
```

**修复**：自动检测并重建包含错误外键引用的表

```typescript
// 修复代码
const brokenFk = this.sqlite.prepare("SELECT name FROM sqlite_master WHERE type='table' AND sql LIKE '%chat_messages_old%'").all();
if (brokenFk.length > 0) {
    this.sqlite.exec('PRAGMA foreign_keys=OFF');
    this.sqlite.exec('BEGIN TRANSACTION');
    for (const { name } of brokenFk) {
        const orig = this.sqlite.prepare("SELECT sql FROM sqlite_master WHERE type='table' AND name=?").get(name);
        const fixedSql = orig.sql.replace(/["']?chat_messages_old["']?/g, 'chat_messages').replace(name, `${name}_fk_fix`);
        // 重建表并修复外键引用
    }
}
```

### 问题 3: NOT NULL 约束导致插入失败

**文件**: `electron/database-schema.ts`, `electron/database-sqlite.ts`

**问题**：`metadata` 字段设置为 NOT NULL，但某些代码路径（如定时任务系统事件）忘记提供该字段

```typescript
// 问题代码
metadata: text('metadata', { mode: 'json' }).$type<ChatMessageMetadata>().notNull().default('{}'),
```

```sql
-- 问题 SQL
metadata TEXT NOT NULL DEFAULT '{}'
```

**修复**：移除 NOT NULL 约束，使字段可为空并提供默认值

```typescript
// 修复代码
metadata: text('metadata', { mode: 'json' }).$type<ChatMessageMetadata>().default('{}'),
```

```sql
-- 修复 SQL
metadata TEXT DEFAULT '{}'
```

### 问题 4: 主键约束丢失

**文件**: `electron/database-sqlite.ts`

**问题**：表重建过程中丢失了 `id` 列的 PRIMARY KEY 约束

**修复**：添加唯一索引作为补救措施

```typescript
// 修复代码
try {
    this.sqlite.exec('CREATE UNIQUE INDEX IF NOT EXISTS idx_chat_messages_id ON chat_messages(id)');
} catch {}
```

## 复现步骤

1. 启动开发环境，触发数据库迁移
2. 在表重建迁移过程中，HMR 触发应用重启
3. 迁移被中断，留下 `chat_messages_old` 临时表和错误的外键引用
4. 应用重启时尝试访问不存在的 `chat_messages_old` 表
5. 观察到 "no such table: main.chat_messages_old" 错误，API 服务器启动失败

## 修复方案

### 1. 自动检测和修复外键引用

使用 SQLite 系统表检测包含错误外键引用的表，并自动重建：

```typescript
const brokenFk = this.sqlite.prepare("SELECT name FROM sqlite_master WHERE type='table' AND sql LIKE '%chat_messages_old%'").all();
```

### 2. 安全的架构变更方法

避免复杂的表重建，采用更安全的方法：
- 直接 UPDATE 数据修复 NULL 值
- 在新版本中使用正确的架构
- 清理遗留的临时表

### 3. 事务安全和回滚机制

```typescript
try {
    this.sqlite.exec('PRAGMA foreign_keys=OFF');
    this.sqlite.exec('BEGIN TRANSACTION');
    // 执行迁移操作
    this.sqlite.exec('COMMIT');
    this.sqlite.exec('PRAGMA foreign_keys=ON');
} catch (err) {
    try { this.sqlite.exec('ROLLBACK'); } catch {}
    try { this.sqlite.exec('PRAGMA foreign_keys=ON'); } catch {}
}
```

### 4. 渐进式架构变更

```typescript
// 新安装使用正确的架构
metadata TEXT DEFAULT '{}'

// 现有数据库通过数据修复而非表重建
this.sqlite.exec("UPDATE chat_messages SET metadata = '{}' WHERE metadata IS NULL");
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8b2ff724` | 移除 metadata 字段的 NOT NULL 约束，初始迁移实现 |
| `9a15666b` | 移除危险的表重建迁移，使用安全的数据修复方法 |
| `b7dbce78` | 自动检测并修复损坏的外键引用，完全解决启动问题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **服务不可用** | 严重 | API 服务器完全无法启动 |
| **应用崩溃** | 严重 | 所有功能均不可用 |
| **数据一致性** | 高 | 外键约束损坏，数据关系错误 |
| **开发环境** | 高 | HMR 触发时出现迁移中断 |

## 经验教训

### 1. 避免在生产环境使用复杂的表重建迁移

SQLite 的表重建迁移（CREATE、INSERT、DROP、RENAME）在多步骤事务中很容易被中断，特别是在开发环境的 HMR 场景下。应该优先考虑：
- 数据修复而非架构变更
- 渐进式迁移策略
- 向后兼容的架构设计

**行动项**: 制定数据库迁移安全准则，禁止复杂的表重建操作。

### 2. 外键约束需要全局一致性检查

在进行涉及外键的表操作时，必须检查所有相关表的约束状态，确保引用完整性。

**行动项**: 添加数据库完整性检查工具，在迁移后验证外键约束。

### 3. 迁移操作需要原子性和可恢复性

所有数据库迁移必须具备：
- 完整的事务包装
- 错误时的自动回滚
- 幂等性设计（可重复执行）
- 失败状态的自动检测和修复

**行动项**: 实现数据库迁移框架，提供标准的安全迁移模式。

### 4. 开发环境的 HMR 对迁移的影响

HMR 重启可能在任何时刻中断长时间运行的迁移操作，需要考虑：
- 迁移的可中断性设计
- 启动时的状态检查和修复
- 开发环境特殊处理

**行动项**: 在开发环境禁用复杂迁移，或添加迁移锁机制。

## 预防措施

### 短期

- [ ] 添加数据库完整性检查，启动时验证外键约束
- [ ] 实现迁移状态检测，自动修复半完成的迁移
- [ ] 添加数据库备份机制，迁移前自动备份

### 长期

- [ ] 重构为基于版本号的渐进式迁移系统
- [ ] 实现数据库架构测试，覆盖迁移场景
- [ ] 建立数据库变更审查流程
- [ ] 开发数据库迁移可视化工具

## 架构建议

### 推荐的数据库迁移模式

```
迁移检查
    │
    ├─ 检测当前版本
    │       │
    │       ├─ 版本兼容性验证
    │       └─ 失败状态检测
    │
    ├─ 原子性迁移执行
    │       │
    │       ├─ 事务开始
    │       ├─ 幂等操作
    │       ├─ 验证结果
    │       └─ 提交/回滚
    │
    └─ 完整性验证
            │
            ├─ 外键约束检查
            └─ 数据一致性验证
```

## 相关文档

- `electron/database-sqlite.ts` - 主要数据库服务实现和迁移逻辑
- `electron/database-schema.ts` - Drizzle ORM 架构定义
- SQLite 系统表 `sqlite_master` - 架构元数据查询
- SQLite PRAGMA 命令 - 外键约束控制