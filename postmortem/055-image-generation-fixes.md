# Postmortem: 图片生成功能修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-055 |
| **严重级别** | P1 - 高 (核心功能不可用) |
| **影响范围** | 所有使用图片生成功能的用户 |
| **发生时间** | 2026-02-11 |
| **持续时间** | 约 1 小时 42 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

图片生成功能出现多个严重问题，导致该功能完全不可用：

1. **API 模型名称错误**：使用了不存在的 Gemini 模型名称 `gemini-2.0-flash-preview-image-generation`，导致 API 调用失败
2. **API 密钥获取流程复杂**：用户需要手动查询和配置 API 密钥，增加使用门槛和出错概率
3. **超时处理不完善**：当图片生成超时时，系统无法恢复已生成的图片，导致用户体验差

这些问题导致图片生成功能无法正常工作，用户无法通过 AI 助手生成或编辑图片。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-11 16:18 | 修复超时恢复机制和图片生成鲁棒性 | `2b65344` |
| 02-11 16:52 | 自动提取 Gemini API 密钥 | `5051b76` |
| 02-11 17:00 | **主要修复**：纠正 Gemini 图片模型名称 | `a9d000b` |

## 根因分析

### 问题 1: 错误的 Gemini 模型名称

**文件**: `electron/skills/bundled/image-gen/SKILL.md`

**问题**：使用了不存在的模型名称 `gemini-2.0-flash-preview-image-generation`，导致所有 API 调用返回模型不存在错误。

```bash
# 问题代码
curl -s "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.0-flash-preview-image-generation:generateContent?key=$GEMINI_KEY"
```

**修复**：更正为实际可用的模型名称 `gemini-2.5-flash-image` (Nano Banana)。

```bash
# 修复代码
curl -s "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash-image:generateContent?key=$GEMINI_KEY"
```

### 问题 2: API 密钥获取流程复杂且易出错

**文件**: `electron/skills/bundled/image-gen/SKILL.md`

**问题**：要求用户手动运行 `alma providers` 命令查找 Google 提供商的 API 密钥，然后手动替换模板中的 `YOUR_API_KEY`。

```bash
# 问题代码
# Before generating, find the Google/Gemini provider's API key:
alma providers
# Look for a provider with type `google` or `gemini`. Note the API key.
curl -s "https://generativelanguage.googleapis.com/v1beta/models/...:generateContent?key=YOUR_API_KEY"
```

**修复**：通过 API 调用自动提取配置的 API 密钥，简化用户操作。

```bash
# 修复代码
GEMINI_KEY=$(curl -s http://localhost:23001/api/providers | python3 -c "import sys,json; ps=[p for p in json.load(sys.stdin) if p['type']=='google' and p.get('apiKey')]; print(ps[0]['apiKey'] if ps else '')")
curl -s "https://generativelanguage.googleapis.com/v1beta/models/...:generateContent?key=$GEMINI_KEY"
```

### 问题 3: 缺少错误处理和超时恢复机制

**文件**: `electron/skills/bundled/image-gen/SKILL.md`, `electron/channels/message-bridge.ts`

**问题**：Python 脚本没有检查 API 错误响应，生成的图片文件名可能冲突，且系统在超时时无法恢复已生成的图片。

```python
# 问题代码
data = json.load(sys.stdin)
parts = data.get('candidates', [{}])[0].get('content', {}).get('parts', [])
for i, part in enumerate(parts):
    if 'inlineData' in part:
        path = f'/tmp/alma-gen-{i}.png'  # 可能文件名冲突
```

**修复**：添加错误检查、时间戳防冲突，以及超时时的图片恢复机制。

```python
# 修复代码
data = json.load(sys.stdin)
if 'error' in data:
    print(f'ERROR: {data["error"].get("message", str(data["error"]))}')
    sys.exit(1)
ts = int(time.time())
path = f'/tmp/alma-gen-{ts}-{i}.png'  # 加入时间戳防冲突
```

```typescript
// 超时恢复机制
try {
    const sentImages = await this.sendGeneratedImages(chatId, threadId);
    if (sentImages) {
        debugLog('[MessageBridge] Timeout recovery: sent generated images from DB');
        return;
    }
} catch {
    /* ignore */
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `a9d000b` | 纠正 Gemini 图片模型名称为 `gemini-2.5-flash-image` |
| `5051b76` | 实现 API 密钥自动提取，简化用户操作流程 |
| `2b65344` | 增强超时处理，支持从数据库恢复已生成图片 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全不可用** | 严重 | 图片生成 API 调用失败，无法生成图片 |
| **用户体验差** | 高 | 需要手动配置 API 密钥，操作复杂 |
| **数据丢失** | 中 | 超时时无法恢复部分生成的图片 |
| **文件冲突** | 低 | 并发生成时可能出现文件名冲突 |

## 经验教训

### 1. API 集成需要验证模型可用性

使用第三方 API 时，必须确保模型名称、端点和参数的正确性。模型名称变更是常见问题，应建立验证机制。

**行动项**: 建立 API 模型可用性的自动化测试，定期验证第三方服务集成。

### 2. 用户体验优于技术实现复杂度

手动配置 API 密钥增加了用户负担和出错概率。应优先考虑自动化配置和用户友好的界面。

**行动项**: 审查所有需要用户手动配置的功能，评估自动化改进的可能性。

### 3. 错误处理和恢复机制的重要性

生成类任务通常耗时较长，必须考虑超时、中断等异常情况的处理，避免用户工作成果丢失。

**行动项**: 为所有长时间运行的任务添加进度保存和恢复机制。

## 预防措施

### 短期

- [ ] 为图片生成功能添加端到端自动化测试
- [ ] 建立第三方 API 模型可用性监控
- [ ] 审查其他技能中的 API 密钥获取流程

### 长期

- [ ] 实现统一的 API 密钥管理和自动注入机制
- [ ] 建立长时间任务的通用进度保存框架
- [ ] 添加 API 变更的自动检测和告警系统

## 相关文档

- `electron/skills/bundled/image-gen/SKILL.md` - 图片生成技能文档和 API 调用示例
- `electron/channels/message-bridge.ts` - 消息桥接和超时处理逻辑