# Postmortem: 事后分析工作流

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-033 |
| **严重级别** | P3 - 中等 (功能开发问题) |
| **影响范围** | 自动化 postmortem 工作流系统的开发和部署 |
| **发生时间** | 2026-01-12 15:21 ~ 2026-01-12 15:44 |
| **持续时间** | 约 23 分钟 |
| **修复 Commits** | 4 个 |

## 事故描述

在开发自动化事后分析工作流系统时，遇到了多个关键功能缺失和配置错误问题。系统设计为在发布前检查潜在回归问题，并在发布后自动生成事后分析报告，但初始实现存在以下问题：

1. **API 密钥验证缺失**：脚本未验证 ANTHROPIC_API_KEY 环境变量，导致运行时失败
2. **权限配置不足**：GitHub Actions 工作流缺少必要的写入权限，无法创建 PR
3. **临时文件污染**：生成的临时文件未被清理，可能影响 Git 状态检查
4. **自动修复功能缺失**：初始版本只能检测问题但不能自动修复
5. **调试模式缺失**：没有 dry-run 模式进行测试验证

这是一个典型的功能开发阶段的迭代问题，涉及系统集成、权限管理和用户体验优化。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-12 15:21 | 初始实现：添加基础自动化工作流 | `133910a` |
| 01-12 15:31 | 添加 dry-run 模式和 API 密钥检查 | `e50b766` |
| 01-12 15:37 | 集成 Claude Code CLI 自动修复功能 | `f74cfdd` |
| 01-12 15:44 | **最终修复**：权限配置和文件清理 | `917c335` |

## 根因分析

### 问题 1: API 密钥验证缺失

**文件**: `scripts/postmortem-check.ts`, `scripts/postmortem-generate.ts`

**问题**：脚本直接使用 Anthropic API 而未预先验证环境变量，导致运行时才发现配置错误。

```typescript
// 问题代码
const client = new Anthropic();
// 直接调用 API，无错误处理
```

**修复**：添加 API 密钥检查和 dry-run 模式。

```typescript
// 修复代码
if (!process.env.ANTHROPIC_API_KEY) {
    console.error('❌ ANTHROPIC_API_KEY is required');
    process.exit(1);
}

if (process.argv.includes('--dry-run')) {
    console.log('🧪 Dry-run mode: skipping API calls');
    return;
}
```

### 问题 2: GitHub Actions 权限不足

**文件**: `.github/workflows/postmortem-check.yml`

**问题**：工作流需要创建 Pull Request 但缺少必要权限配置。

```yaml
# 问题代码 - 缺少权限配置
jobs:
  postmortem-check:
    runs-on: ubuntu-latest
```

**修复**：添加明确的权限声明。

```yaml
# 修复代码
permissions:
  contents: write
  pull-requests: write

jobs:
  postmortem-check:
    runs-on: ubuntu-latest
```

### 问题 3: 临时文件清理缺失

**文件**: `.github/workflows/postmortem-check.yml`

**问题**：生成的临时文件 `.postmortem-issues.json` 和 `claude-output.log` 未被清理，可能影响 Git 状态检查。

```bash
# 问题代码 - 检查包含临时文件
if [[ -n $(git status --porcelain) ]]; then
  echo "has_fixes=true" >> $GITHUB_OUTPUT
```

**修复**：排除临时文件并添加清理步骤。

```bash
# 修复代码
MODIFIED=$(git status --porcelain | grep -v '.postmortem-issues.json' | grep -v 'claude-output.log' || true)
if [[ -n "$MODIFIED" ]]; then
  echo "has_fixes=true" >> $GITHUB_OUTPUT
```

```yaml
# 修复代码 - 添加清理步骤
- name: Clean up temp files before PR
  if: steps.autofix.outputs.has_fixes == 'true'
  run: |
    rm -f .postmortem-issues.json claude-output.log
```

### 问题 4: 自动修复功能缺失

**文件**: `scripts/postmortem-check.ts`

**问题**：初始版本只能检测问题但无法自动修复，用户体验不佳。

```typescript
// 问题代码 - 只输出检测结果
console.log(`\n❌ Found ${result.issues.length} potential issue(s). Please review before release.`);
process.exit(1);
```

**修复**：添加问题输出到 JSON 文件，供 Claude Code CLI 使用。

```typescript
// 修复代码
const issuesForFix = result.issues.map(issue => {
    const pm = postmortems.find(p => p.id === issue.postmortemId);
    return {
        ...issue,
        postmortemFile: pm ? `postmortem/${issue.postmortemId.replace('PM-', '').padStart(3, '0')}-*.md` : null,
        lessonsLearned: pm?.lessonsLearned || [],
    };
});

const outputPath = path.join(process.cwd(), '.postmortem-issues.json');
fs.writeFileSync(outputPath, JSON.stringify(issuesForFix, null, 2));
```

### 问题 5: Claude Code CLI 集成缺失

**文件**: `.github/workflows/postmortem-check.yml`

**问题**：无法自动修复检测到的问题，需要手动干预。

**修复**：集成 Claude Code CLI 自动修复功能。

```yaml
# 修复代码
- name: Install Claude Code CLI
  if: steps.check.outcome == 'failure' && steps.refs.outputs.auto_fix == 'true'
  run: |
    npm install -g @anthropic-ai/claude-code

- name: Auto-fix with Claude Code CLI
  run: |
    claude -p "$PROMPT" --allowedTools "Edit,Read,Glob,Grep,Bash" --max-turns 20
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `133910a` | 初始实现：基础工作流和脚本框架 |
| `e50b766` | 添加 API 密钥验证、dry-run 模式和依赖安装 |
| `f74cfdd` | 集成 Claude Code CLI 自动修复功能 |
| `917c335` | **最终修复**：权限配置和临时文件清理 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 中 | 工作流执行失败，无法完成预期功能 |
| **权限错误** | 中 | 无法创建 PR，自动化流程中断 |
| **文件污染** | 低 | 临时文件残留，可能影响后续构建 |
| **用户体验** | 低 | 需要手动修复问题，自动化程度不足 |

## 经验教训

### 1. 环境依赖验证的重要性

在依赖外部 API 的自动化工具中，应该在启动时就验证所有必需的环境变量和依赖项，而不是等到运行时才发现问题。

**行动项**: 建立标准的环境验证模块，在所有自动化脚本中使用。

### 2. GitHub Actions 权限最小化原则

工作流权限应该明确声明，遵循最小权限原则，但要确保包含所有必需的操作权限。

**行动项**: 创建 GitHub Actions 权限配置模板和检查清单。

### 3. 临时文件的生命周期管理

自动化流程中的临时文件应该有明确的清理策略，避免影响后续操作或污染工作区。

**行动项**: 建立临时文件命名规范和自动清理机制。

### 4. 渐进式功能开发

复杂的自动化系统应该分阶段开发，先确保基础功能稳定，再逐步增加高级功能。

**行动项**: 制定功能开发里程碑，每个阶段都要有完整的测试验证。

## 预防措施

### 短期

- [ ] 为所有自动化脚本添加 dry-run 模式
- [ ] 建立 GitHub Actions 工作流的本地测试环境
- [ ] 添加环境变量检查的通用工具函数
- [ ] 完善临时文件的 .gitignore 配置

### 长期

- [ ] 建立自动化工具的开发和测试规范
- [ ] 实现工作流状态监控和告警系统
- [ ] 开发更智能的问题检测和修复算法
- [ ] 建立完整的 CI/CD 流水线测试框架

## 相关文档

- `.github/workflows/postmortem-check.yml` - Pre-release 检查工作流
- `.github/workflows/postmortem-generate.yml` - Post-release 生成工作流
- `scripts/postmortem-check.ts` - 回归问题检测脚本
- `scripts/postmortem-generate.ts` - 报告生成脚本
- `postmortem/README.md` - 工作流使用文档
- `.gitignore` - 临时文件排除配置
- `package.json` - 依赖配置更新
- `pnpm-lock.yaml` - 锁定文件更新