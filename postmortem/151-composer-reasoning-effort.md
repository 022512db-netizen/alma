# Postmortem: 推理工作量显示问题修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-151 |
| **严重级别** | P3 - 轻微 (用户体验 / 本地化不一致) |
| **影响范围** | 使用非英语界面并访问推理工作量（Reasoning Effort）选项的用户 |
| **发生时间** | 2026-07-12 ~ 2026-07-13 |
| **持续时间** | 约 4 小时（自用户报告到最终修复部署） |
| **修复 Commits** | 2 个 |

## 事故描述

推理工作量（Reasoning Effort）是用于调整模型扩展思考深度的控制功能，其选项名称（如 `low`, `medium`, `high` 等）为模型原生参数标识符，需在 UI 中以英文原文呈现，以保证与文档、API 及跨语言讨论的一致性。该功能在上线初期将全部 UI 文本（包括按钮标题、功能描述、选项名称、选项描述）都纳入了本地化系统，导致在中文、日文等非英语界面中，选项名称被翻译为“低/中/高”等词，标题也显示为“推理”而非“Reasoning”。

该现象给用户带来了以下困扰：

- 用户难以将界面选项与官方模型能力说明中的英文术语对应
- 翻译后的级别名称在跨语言沟通或查阅英文文档时产生歧义
- 部分翻译的精准度不足，可能导致用户对功能含义的理解偏差
- 选项名称作为技术参数直接暴露，本地化后与模型实际支持的参数名视觉脱钩

首次紧急修复（`aab4ea91`）将所有推理工作量相关文本整体回退为英文硬编码，虽消除了术语混淆，却导致非英语用户完全丧失了功能说明的本地化支持。随后在评估影响后，通过第二次修复（`1fe8b196`）重新启用了按钮标题、功能描述以及各选项描述的本地化，仅**永久保留选项名称（Effort Names）为英文**。最终实现了“技术标识符英文，辅助说明本地化”的正确国际化策略。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-12 晚 | 用户反馈推理工作量选项翻译造成困惑，功能入口难以识别 | - |
| 2026-07-12 23:57 | **紧急修复**：将所有推理工作量文本回退为硬编码英文，移除 i18n 调用 | `aab4ea91` |
| 2026-07-13 00:02 | **最终修复**：恢复标题和描述的本地化，仅保留选项名称为英文 | `1fe8b196` |

## 根因分析

### 核心问题：本地化范围划分不当

推理工作量级别（`off`, `low`, `medium`, `high`, `xhigh`, `max`, `ultra`）属于**技术性参数标识符**，其值直接映射到模型后端参数，应当作为“常量/术语”处理，保持英文原样。而功能的**标题、描述、选项说明**属于用户辅助信息，适合进行本地化。最初的设计未区分这两类文本，将其全部放入 i18n 词典，导致级别名称跟随语言切换而改变，背离了术语一致性的要求。

### 具体问题分解

#### 问题 1：推理工作量选项名称被本地化

**文件**: `src/components/ReasoningEffortAction.tsx`

**问题**：组件通过 i18n 函数获取选项显示名称与简短名称，例如：

```typescript
// 问题代码（来自紧急回滚前版本，aab4ea91 的删除部分）
const label = t(`reasoning.effort.${option.value}`);
const description = t(`reasoning.effortDesc.${option.value}`);
// 在按钮上显示简短名称
{isActive && <span>{t(`reasoning.effortShort.${value}`)}</span>}
// 并依赖 i18n 词典中的 effort 和 effortShort 字段
```

这使得非英语环境中选项实际渲染为“低”、“中”、“高”等文字，而不是 `Low`、`Medium`、`High`，导致：

- 用户无法将选项与 `low`, `medium` 等参数名映射
- 与产品帮助文档、API 参考中的英文关键词脱节
- 翻译版本在日文等语言下可能不够贴切，引起误解

**修复**：将选项名称（`EFFORT_LABEL` 和 `EFFORT_SHORT_LABEL`）定义为固定英文常量，不再从 i18n 获取，同时移除语言文件中的 `effort` 和 `effortShort` 条目。

```typescript
// 修复代码（1fe8b196 最终版本）
// 定义英文常量，始终显示英文选项名
const EFFORT_LABEL: Record<ReasoningEffort, string> = {
    off: 'Off',
    low: 'Low',
    medium: 'Medium',
    high: 'High',
    xhigh: 'Extra High',
    max: 'Max',
    ultra: 'Ultra',
};

const EFFORT_SHORT_LABEL: Record<ReasoningEffort, string> = {
    off: 'Off',
    low: 'Low',
    medium: 'Med',
    high: 'High',
    xhigh: 'XHigh',
    max: 'Max',
    ultra: 'Ultra',
};

// 在渲染时直接使用英文常量
const label = EFFORT_LABEL[option.value];
const description = t(`reasoning.effortDesc.${option.value}`); // 描述仍然本地化
```

#### 问题 2：紧急修复过度回滚，移除了有益的本地化文本

**文件**: `src/components/ReasoningEffortAction.tsx` 及 `src/locales/*.json`

**问题**：第一次修复 (`aab4ea91`) 意在快速消除混淆，但将其它不应移除的本地化文本也一并硬编码为英文。它移除了 `useI18n` 的导入，删除了语言文件中 `reasoning.button`, `reasoning.description`, `reasoning.effortDesc` 等全部条目，导致非英语用户无法阅读任何功能说明。

```typescript
// 第一次修复后的代码（aab4ea91 添加部分，存在过度回滚）
// 完全回到英文硬编码
const REASONING_TITLE = 'Reasoning';
const REASONING_DESCRIPTION = 'Adjust the reasoning effort for models that support extended thinking.';
// 在渲染中直接使用常量，不再调用 t()
<Action label={REASONING_TITLE} ... >
...
<div>
  <p>{REASONING_TITLE}</p>
  <p>{REASONING_DESCRIPTION}</p>
</div>
...
const description = EFFORT_DESCRIPTION[option.value]; // 也是英文硬编码
```

这虽然解决了级别名称的混淆，但使得功能完全对非英语用户不友好，甚至可能让他们无法理解该功能的存在意义。

**修复**：第二次修复 (`1fe8b196`) 重新引入 `useI18n`，恢复语言文件中的 `button`、`description` 和 `effortDesc` 条目，并在组件中重新使用 `t()` 进行这些文本的本地化。级别名称则保留英文。

```typescript
// 最终修复代码（1fe8b196 添加部分）
import { useI18n } from '@/hooks';

// ...

export const ReasoningEffortAction = memo(function ...({ ... }) {
    const { t } = useI18n();

    // 标题和描述走本地化
    <Action label={t('reasoning.button')} ...>
    ...
    <p>{t('reasoning.button')}</p>
    <p>{t('reasoning.description')}</p>

    // 选项描述本地化
    const description = t(`reasoning.effortDesc.${option.value}`);

    // 选项名称保持英文
    const label = EFFORT_LABEL[option.value];
```

语言文件中也相应补回了本地化文本（缺少 `effort` 和 `effortShort`，且无需再添加）。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `aab4ea91` | 紧急将所有推理工作量 UI 文本更改为英文硬编码，移除 i18n 支持，以快速终止用户混淆 |
| `1fe8b196` | 恢复功能标题、总描述及各选项描述的本地化，保持选项名称（Effort Names）为英文，形成正确的国际化方案 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **术语混淆** | 低 | 原始版本中选项名称翻译成非英文，用户无法直接关联标准术语，影响信心 |
| **功能可发现性下降** | 低 | 紧急修复后标题和描述变为全英文，非英语用户可能忽略或误解该功能 |
| **短暂不可用** | 无 | 两次提交间隔极短，且第二次修复迅速恢复了帮助文本的本地化，实际中断感极低 |
| **多语言体验不一致** | 低 | 修复后，英文 UI 与本地化 UI 中选项名称一致（均为英文），达到了预期一致性，无负面残留 |

## 经验教训

### 1. 严格区分技术标识符与面向用户的文本

在 UI 开发中，映射到后端参数或具有标准名称的字段（如 API 参数值、模型配置选项名称）应视为**通用术语**，不应进行本地化。本地化应仅适用于面向最终用户的说明性文本。

**行动项**: 建立 i18n 评审检查表，明确禁止将参数枚举名称、状态码、错误代码等技术字符串放入语言文件；如有必要，应通过注释或 Code Review 强调。

### 2. 紧急修复需评估最小改动范围

本次紧急修复直接删除了所有相关本地化条目，虽然快速消除了主要混淆，但也引入了额外的非本地化界面。修复应针对最小影响范围，例如仅替换选项名称的获取方式，而保留其他已正常工作的文本。

**行动项**: 在紧急修复流程中强制进行影响范围分析，优先使用“精确替换”而非“整体回滚”，并在修复后立即安排后续优化。

### 3. 本地化内容上线前应进行多语言预览验收

原始本地化版本在未经严格多语言预览的情况下上线，导致问题未被及时发现。如果具备完善的本地化验收流程，翻译后的术语混淆问题可以在开发阶段暴露。

**行动项**: 将多语言 UI 截图（特别是包含技术术语的区域）纳入 CI/CD 或 PR 检查项，确保每种语言下的页面呈现都经过人工或自动化核对。

## 预防措施

### 短期
- [ ] 审查所有 i18n 翻译键，识别是否存在其他技术术语被不当本地化的情况
- [ ] 在 `ReasoningEffortAction` 组件中添加单元测试，验证渲染的选项名称均为英文，不受当前语言环境影响
- [ ] 更新 i18n 贡献指南，明确技术标识符禁止翻译的原则

### 长期
- [ ] 在 UI 组件库中建立“术语常量（Vocabulary）”模块，集中管理所有不应本地化的标准术语，并将其与 i18n 系统解耦
- [ ] 引入多语言自动化截图对比工具，在 PR 阶段自动检测 UI 中英文术语是否在非英语语言中发生了意外翻译
- [ ] 增加 i18n 字典的 Code Review 必须项，任何新增翻译键需要标注其是否属于“用户文本”或“技术参数”，防止混淆

## 相关文档

- `src/components/ReasoningEffortAction.tsx` - 推理工作量选择器组件，涉及本地化逻辑重构
- `src/locales/en.json` - 英文语言包，移除了不必要的选项名称翻译，保留说明文本
- `src/locales/ja.json` - 日文语言包，同上调整
- `src/locales/zh.json` - 中文语言包，同上调整