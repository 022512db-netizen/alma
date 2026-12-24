# Postmortem: SOUL.md文件路径配置

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-062 |
| **严重级别** | P2 - 中等 (用户体验和配置一致性问题) |
| **影响范围** | 所有使用 SOUL.md 文件功能的用户 |
| **发生时间** | 2026-02-11 |
| **持续时间** | 约 1 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

SOUL.md 文件路径配置存在不一致性和用户体验问题：

1. **文档描述错误**：自管理技能文档中关于 SOUL.md 文件位置的描述不正确，误导用户以为文件存储在工作区目录中
2. **路径配置不直观**：实际的 SOUL.md 文件存储在 `~/Library/Application Support/alma/` 路径中，但该路径对用户来说不够直观
3. **配置目录不一致**：SOUL.md 与已有的技能文件存储在不同的目录中，缺乏配置文件管理的一致性

该问题影响用户对 SOUL.md 文件的理解和使用，可能导致用户无法正确访问或修改其个人身份配置文件。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-02-11 17:54 | 修复文档中的路径描述错误 | `fbf6bd8` |
| 2026-02-11 17:55 | **主要修复**：迁移 SOUL.md 到 ~/.config/alma/ 目录 | `fd685e0` |

## 根因分析

### 问题 1: 文档描述与实际实现不一致

**文件**: `electron/skills/bundled/self-management/SKILL.md`

**问题**：技能文档中错误地描述 SOUL.md 文件位置，与实际代码实现不符

```markdown
// 问题代码
Your `SOUL.md` lives in the workspace directory. It's YOUR self-identity file — you can read and update it anytime.
```

**修复**：更正文档描述，明确指出 SOUL.md 的实际存储位置

```markdown
// 修复代码
Your `SOUL.md` lives at `~/Library/Application Support/alma/SOUL.md` (global, not per-workspace). It's YOUR self-identity file — you can read and update it anytime.
```

### 问题 2: 配置目录路径不直观且不一致

**文件**: `bin/alma`, `electron/server.ts`

**问题**：SOUL.md 存储在 macOS 特有的 Application Support 目录中，对用户不够直观，且与技能文件的存储位置不一致

```typescript
// 问题代码 (bin/alma)
const almaDataDir = process.env.ALMA_DATA_DIR || _path.join(_os.homedir(), 'Library', 'Application Support', 'alma');

// 问题代码 (electron/server.ts)
const userDataPath = app?.getPath ? app.getPath('userData') : path.join(os.homedir(), 'Library', 'Application Support', 'alma');
const soulPath = path.join(userDataPath, 'SOUL.md');
```

**修复**：统一使用 ~/.config/alma/ 目录，与技能文件保持一致

```typescript
// 修复代码 (bin/alma)
const almaDataDir = _path.join(_os.homedir(), '.config', 'alma');

// 修复代码 (electron/server.ts)
const configDir = path.join(os.homedir(), '.config', 'alma');
const soulPath = path.join(configDir, 'SOUL.md');
```

### 问题 3: 文档中的操作示例路径错误

**文件**: `electron/skills/bundled/self-management/SKILL.md`

**问题**：文档中的 bash 操作示例使用了错误的文件路径

```bash
# 问题代码
cat ~/Library/Application\ Support/alma/SOUL.md
echo "\n## New Observation\n- I noticed yetone likes X" >> ~/Library/Application\ Support/alma/SOUL.md
```

**修复**：更新为正确的配置目录路径

```bash
# 修复代码
cat ~/.config/alma/SOUL.md
echo "\n## New Observation\n- I noticed yetone likes X" >> ~/.config/alma/SOUL.md
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `fbf6bd8` | 修复自管理技能文档中的路径描述错误 |
| `fd685e0` | **主要修复**：迁移 SOUL.md 到 ~/.config/alma/ 目录并统一配置 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **文档误导** | 中 | 用户可能根据错误文档在错误位置查找文件 |
| **路径困惑** | 中 | macOS Application Support 路径对用户不够直观 |
| **配置不一致** | 低 | SOUL.md 与技能文件存储位置不统一 |
| **操作体验** | 低 | 需要处理路径中的空格字符 |

## 经验教训

### 1. 保持文档与代码实现的一致性

技能文档中的路径描述必须与实际代码实现保持一致。文档错误会直接误导用户，影响功能使用体验。

**行动项**: 建立代码变更时同步更新相关文档的检查流程。

### 2. 优先选择用户友好的配置路径

使用 `~/.config/` 等标准配置目录比平台特定的 Application Support 目录更加直观和跨平台兼容。

**行动项**: 制定配置文件存储的统一规范，优先使用用户友好的标准路径。

### 3. 维护配置文件管理的一致性

相关的配置文件应该存储在同一个目录中，便于用户管理和系统维护。

**行动项**: 审查所有配置文件的存储位置，确保逻辑分组和路径一致性。

## 预防措施

### 短期

- [ ] 检查所有技能文档中的文件路径描述是否准确
- [ ] 验证 CLI 命令和服务端代码中的路径配置一致性
- [ ] 添加路径配置的单元测试

### 长期

- [ ] 建立配置文件管理的统一规范和最佳实践
- [ ] 实现配置文件路径的集中管理，避免硬编码
- [ ] 添加文档与代码一致性的自动化检查工具

## 架构建议

### 推荐的配置文件管理模式

```
~/.config/alma/
    ├── SOUL.md              # 用户身份配置
    ├── skills/              # 技能文件目录
    │   ├── skill1/
    │   └── skill2/
    └── config.json          # 应用配置
```

所有配置文件统一存储在 `~/.config/alma/` 目录中，提供一致的用户体验和管理便利性。

## 相关文档

- `bin/alma` - CLI 工具的路径配置
- `electron/server.ts` - 服务端的 SOUL.md 加载逻辑
- `electron/skills/bundled/self-management/SKILL.md` - 自管理技能文档和使用说明