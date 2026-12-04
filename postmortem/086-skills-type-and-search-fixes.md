# Postmortem: 技能系统类型和搜索功能修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-086 |
| **严重级别** | P2 - 中等 (功能缺陷和用户体验问题) |
| **影响范围** | 使用 Codex CLI 技能和技能搜索功能的所有用户 |
| **发生时间** | 2026-02-28 22:59:14 ~ 2026-02-28 23:05:37 |
| **持续时间** | 约 6 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

技能系统存在两个关键问题：

1. **技能类型分类错误**：Codex CLI 技能被错误地归类为 'claude-code' 类型，导致在技能选择器界面中显示在错误的分组下，用户无法正确识别和管理不同来源的技能。

2. **技能搜索策略不合理**：内置的技能搜索功能直接搜索远程仓库，没有优先检查已安装的本地技能，导致用户可能重复安装已有技能，或错过已安装但未启用的技能。

这些问题影响了用户对技能系统的理解和使用效率，特别是在多源技能管理和技能发现方面造成了混淆。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-28 22:59 | 修复技能搜索策略，优先搜索本地技能 | `818ec12e` |
| 02-28 23:05 | 修复 Codex CLI 技能类型分类问题 | `0fb73fd0` |

## 根因分析

### 问题 1: Codex CLI 技能类型分类错误

**文件**: `electron/skills/skillsManager.ts`, `src/types/skill.ts`, `src/components/SkillSelectorAction.tsx`

**问题**：Codex CLI 技能被错误地使用 'claude-code' 源类型进行扫描和分类，导致类型系统不一致。

```typescript
// 问题代码 - skillsManager.ts
export type SkillSource = 'personal' | 'project' | 'claude-code' | 'marketplace';

// 扫描时使用错误的类型
const codexSkills = await this.scanSkillsDirectory(this.codexSkillsPath, 'claude-code');
```

```typescript
// 问题代码 - SkillSelectorAction.tsx
const groupedSkills = useMemo(() => {
    const personal = enabledSkills.filter(s => s.source === 'personal');
    const claudeCode = enabledSkills.filter(s => s.source === 'claude-code');
    const marketplace = enabledSkills.filter(s => s.source === 'marketplace');
    const project = enabledSkills.filter(s => s.source === 'project');
    return { personal, claudeCode, marketplace, project };
}, [enabledSkills]);
```

**修复**：添加专门的 'codex' 源类型，并更新相关的类型定义、过滤逻辑和 UI 显示。

```typescript
// 修复代码 - skillsManager.ts
export type SkillSource = 'personal' | 'project' | 'claude-code' | 'codex' | 'marketplace';

// 使用正确的类型扫描
const codexSkills = await this.scanSkillsDirectory(this.codexSkillsPath, 'codex');
```

```typescript
// 修复代码 - SkillSelectorAction.tsx
const groupedSkills = useMemo(() => {
    const personal = enabledSkills.filter(s => s.source === 'personal');
    const claudeCode = enabledSkills.filter(s => s.source === 'claude-code');
    const codex = enabledSkills.filter(s => s.source === 'codex');
    const marketplace = enabledSkills.filter(s => s.source === 'marketplace');
    const project = enabledSkills.filter(s => s.source === 'project');
    return { personal, claudeCode, codex, marketplace, project };
}, [enabledSkills]);
```

### 问题 2: 技能搜索策略缺乏优先级

**文件**: `electron/skills/bundled/skill-search/SKILL.md`

**问题**：技能搜索文档只提供了远程搜索的指导，缺少本地技能检查的优先级策略。

```markdown
<!-- 问题代码 -->
## Search for Skills

```bash
alma skill search <query>
```
```

**修复**：重构搜索策略，明确规定优先搜索本地已安装技能，然后再搜索远程仓库。

```markdown
<!-- 修复代码 -->
## Search Priority

Always search in this order:

1. **Local first** — check already-installed skills:
   ```bash
   alma skill list
   ```
   A skill you need may already be installed but not selected for this conversation.

2. **Remote** — search the skills.sh ecosystem:
   ```bash
   alma skill search <query>
   ```
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `818ec12e` | 修复技能搜索策略，优先搜索本地技能 |
| `0fb73fd0` | 修复 Codex CLI 技能使用正确的 'codex' 源类型 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **分类混淆** | 中 | Codex CLI 技能显示在 Claude Code 分组下，用户难以区分技能来源 |
| **重复安装** | 中 | 搜索时可能忽略已安装技能，导致重复安装相同功能的技能 |
| **管理困难** | 低 | 技能管理界面分组不准确，影响用户对技能生态的理解 |
| **搜索效率** | 低 | 直接搜索远程仓库，忽略本地资源，降低搜索效率 |

## 经验教训

### 1. 类型系统的一致性至关重要

在多模块系统中，类型定义必须在所有相关文件中保持同步。Codex CLI 技能使用错误的源类型，导致了分类混乱和 UI 显示错误。

**行动项**: 建立类型定义的单一来源原则，确保所有模块引用同一套类型定义。

### 2. 用户体验设计需要考虑资源优先级

技能搜索功能应该优先利用本地资源，减少不必要的远程请求和重复安装。这不仅提高效率，也符合用户的心理预期。

**行动项**: 制定资源搜索的最佳实践规范，优先本地后远程。

### 3. 文档驱动的功能需要完整的使用指导

内置技能通过文档定义行为，文档的完整性直接影响功能的可用性。不完整的搜索指导会导致次优的用户体验。

**行动项**: 建立技能文档的审查机制，确保使用指导的完整性。

## 预防措施

### 短期

- [ ] 审查所有技能源类型的使用，确保类型一致性
- [ ] 检查其他内置技能的文档完整性
- [ ] 添加技能分类的单元测试覆盖

### 长期

- [ ] 实现技能类型定义的自动同步检查
- [ ] 建立技能搜索的集成测试，验证本地优先策略
- [ ] 开发技能文档的自动化验证工具

## 相关文档

- `electron/skills/skillsManager.ts` - 技能管理器核心逻辑和类型定义
- `src/types/skill.ts` - 前端技能类型定义
- `src/components/SkillSelectorAction.tsx` - 技能选择器 UI 组件
- `src/hooks/useSkills.ts` - 技能数据获取钩子
- `electron/skills/bundled/skill-search/SKILL.md` - 技能搜索功能文档