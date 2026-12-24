# Postmortem: SOUL.md 文件路径配置问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-058 |
| **严重级别** | P2 - 中等 (配置不一致导致功能混淆) |
| **影响范围** | 所有使用 SOUL.md 自我管理功能的用户 |
| **发生时间** | 2026-02-11 17:54:12 ~ 2026-02-11 17:55:20 |
| **持续时间** | 约 1 分钟 8 秒 |
| **修复 Commits** | 2 个 |

## 事故描述

SOUL.md 文件的实际存储路径与文档描述不一致，导致用户对功能的理解和使用产生混淆。系统实际将 SOUL.md 存储在 `~/Library/Application Support/alma/` 目录中，但技能文档中错误地描述为存储在工作区目录中。随后的修复将路径统一更改为更直观的 `~/.config/alma/` 目录，该目录已经是技能文件的存储位置。这种路径配置不一致会导致用户无法正确找到和编辑 SOUL.md 文件，影响 AI 自我管理功能的正常使用。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-11 17:54:12 | 修正文档中的路径描述错误 | `6b79eed` |
| 02-11 17:55:20 | **主要修复**：统一 SOUL.md 路径到 ~/.config/alma/ | `615bcb2` |

## 根因分析

### 问题 1: 文档与实际实现路径不一致

**文件**: `electron/skills/bundled/self-management/SKILL.md`

**问题**：技能文档中错误地描述 SOUL.md 文件存储在工作区目录中，但实际实现将其存储在全局应用数据目录中。

```markdown
// 问题代码
Your `SOUL.md` lives in the workspace directory. It's YOUR self-identity file — you can read and update it anytime.
```

**修复**：更正文档描述，说明文件实际存储位置为全局目录。

```markdown
// 修复代码
Your `SOUL.md` lives at `~/Library/Application Support/alma/SOUL.md` (global, not per-workspace). It's YOUR self-identity file — you can read and update it anytime.
```

### 问题 2: 使用非标准配置目录

**文件**: `bin/alma`, `electron/server.ts`

**问题**：系统使用 `~/Library/Application Support/alma/` 作为配置目录，这是 macOS 特定路径，不够通用且与已有的技能存储路径 `~/.config/alma/` 不一致。

```javascript
// 问题代码 - bin/alma
const almaDataDir = process.env.ALMA_DATA_DIR || _path.join(_os.homedir(), 'Library', 'Application Support', 'alma');

// 问题代码 - electron/server.ts
const userDataPath = app?.getPath ? app.getPath('userData') : path.join(os.homedir(), 'Library', 'Application Support', 'alma');
const soulPath = path.join(userDataPath, 'SOUL.md');
```

**修复**：统一使用 `~/.config/alma/` 作为配置目录，与技能文件存储位置保持一致。

```javascript
// 修复代码 - bin/alma
const almaDataDir = _path.join(_os.homedir(), '.config', 'alma');

// 修复代码 - electron/server.ts
const configDir = path.join(os.homedir(), '.config', 'alma');
const soulPath = path.join(configDir, 'SOUL.md');
```

### 问题 3: 文档示例路径错误

**文件**: `electron/skills/bundled/self-management/SKILL.md`

**问题**：文档中的 bash 命令示例使用了错误的文件路径，用户按照示例无法正确访问 SOUL.md 文件。

```bash
# 问题代码
cat ~/Library/Application\ Support/alma/SOUL.md
echo "\n## New Observation\n- I noticed yetone likes X" >> ~/Library/Application\ Support/alma/SOUL.md
```

**修复**：更新示例命令使用正确的配置目录路径。

```bash
# 修复代码
cat ~/.config/alma/SOUL.md
echo "\n## New Observation\n- I noticed yetone likes X" >> ~/.config/alma/SOUL.md
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `6b79eed` | 修正自我管理技能文档中的 SOUL.md 路径描述 |
| `615bcb2` | **主要修复**：将 SOUL.md 移动到 ~/.config/alma/ 目录 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能混淆** | 中 | 用户无法根据文档找到正确的 SOUL.md 文件位置 |
| **操作失败** | 中 | 按照文档示例执行 bash 命令会失败 |
| **开发体验** | 低 | 配置文件分散在不同目录影响管理 |
| **跨平台兼容性** | 低 | macOS 特定路径在其他平台不适用 |

## 经验教训

### 1. 保持配置路径的一致性

在设计文件存储策略时，应该统一使用相同的配置目录，避免将相关文件分散在不同位置。SOUL.md 和技能文件都属于用户配置，应该存储在同一个目录下。

**行动项**: 建立配置文件存储规范，要求所有用户配置使用统一的目录结构。

### 2. 文档与实现同步维护

代码实现变更时，必须同步更新相关文档，特别是涉及文件路径、API 接口等关键信息的文档。建立代码审查检查清单确保文档一致性。

**行动项**: 在代码审查流程中添加文档一致性检查项。

### 3. 使用跨平台兼容的路径

避免使用平台特定的路径（如 macOS 的 `~/Library/Application Support/`），优先使用标准的跨平台配置目录（如 `~/.config/`），提高系统的兼容性。

**行动项**: 审查所有硬编码路径，确保跨平台兼容性。

## 预防措施

### 短期

- [ ] 建立配置文件路径的统一规范文档
- [ ] 添加文档与代码一致性的自动化检查
- [ ] 创建配置目录路径的常量定义，避免硬编码

### 长期

- [ ] 实现配置管理模块，统一处理所有配置文件的存储和访问
- [ ] 建立跨平台兼容性测试，验证不同操作系统下的路径处理
- [ ] 添加配置迁移机制，支持用户配置目录的平滑迁移

## 架构建议

### 推荐的配置管理模式

```
~/.config/alma/
    │
    ├─ SOUL.md              # AI 自我身份文件
    ├─ skills/              # 技能目录
    │   ├─ bundled/         # 内置技能
    │   └─ custom/          # 用户自定义技能
    └─ config.json          # 应用配置文件
```

## 相关文档

- `bin/alma` - 命令行工具中的 SOUL.md 路径处理
- `electron/server.ts` - 服务端 SOUL.md 加载逻辑
- `electron/skills/bundled/self-management/SKILL.md` - 自我管理技能文档和使用说明