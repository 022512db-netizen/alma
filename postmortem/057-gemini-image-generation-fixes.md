# Postmortem: Gemini图像生成功能修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-057 |
| **严重级别** | P2 - 中等 (核心功能不可用) |
| **影响范围** | 所有使用 Gemini 图像生成功能的用户 |
| **发生时间** | 2026-02-11 16:18 ~ 2026-02-11 17:00 |
| **持续时间** | 约 42 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

Gemini 图像生成功能在多个层面存在缺陷，导致用户完全无法使用该功能：

1. **错误的 API 模型名称**：使用了不存在的模型 `gemini-2.0-flash-preview-image-generation`，导致所有图像生成请求返回 API 错误
2. **手动 API 密钥管理**：用户需要手动查找和配置 API 密钥，增加了使用障碍和出错概率
3. **超时情况下的数据丢失**：当生成请求超时时，即使图像已在数据库中生成，系统也不会尝试恢复，导致用户看到超时错误而非生成结果

这些问题共同导致 Gemini 图像生成功能基本不可用，严重影响用户体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-11 16:18 | 修复超时恢复和图像生成健壮性 | `4f529d5` |
| 02-11 16:52 | 自动提取 Gemini API 密钥 | `24b3416` |
| 02-11 17:00 | **关键修复**：更正 Gemini 图像模型名称 | `fb19614` |

## 根因分析

### 问题 1: 错误的 API 模型名称

**文件**: `electron/skills/bundled/image-gen/SKILL.md`

**问题**：使用了不存在的模型名称 `gemini-2.0-flash-preview-image-generation`，导致 API 调用失败。

```bash
# 问题代码
curl -s "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.0-flash-preview-image-generation:generateContent?key=$GEMINI_KEY"
```

**修复**：更新为正确的模型名称 `gemini-2.5-flash-image` (Nano Banana)。

```bash
# 修复代码
curl -s "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash-image:generateContent?key=$GEMINI_KEY"
```

### 问题 2: 手动 API 密钥管理

**文件**: `electron/skills/bundled/image-gen/SKILL.md`

**问题**：用户需要手动执行 `alma providers` 命令查找 Google provider 的 API 密钥，增加了使用复杂度。

```bash
# 问题代码 - 需要手动查找
alma providers
# 用户需要在输出中查找 type: google 的 provider
```

**修复**：实现自动 API 密钥提取，通过 localhost API 和 Python 脚本自动获取。

```bash
# 修复代码 - 自动提取
GEMINI_KEY=$(curl -s http://localhost:23001/api/providers | python3 -c "import sys,json; ps=[p for p in json.load(sys.stdin) if p['type']=='google' and p.get('apiKey')]; print(ps[0]['apiKey'] if ps else '')")
```

### 问题 3: 超时情况下的数据丢失

**文件**: `electron/channels/message-bridge.ts`

**问题**：当图像生成请求超时时，系统直接发送超时消息，未检查数据库中可能已生成的图像。

```typescript
// 问题代码 - 直接发送超时消息
await this.bot?.sendMessage(chatId, '⏰ 响应超时，请重试。').catch(() => {});
```

**修复**：在发送超时消息前，先检查数据库中是否有已生成的图像文件。

```typescript
// 修复代码 - 先尝试恢复生成的图像
try {
    const sentImages = await this.sendGeneratedImages(chatId, threadId);
    if (sentImages) {
        debugLog('[MessageBridge] Timeout recovery: sent generated images from DB');
        return;
    }
} catch {
    /* ignore */
}
// If recovery failed or no text/images, send timeout message
await this.bot?.sendMessage(chatId, '⏰ 响应超时，请重试。').catch(() => {});
```

### 问题 4: 错误处理和用户体验改进

**文件**: `electron/skills/bundled/image-gen/SKILL.md`

**问题**：Python 脚本缺少错误处理和时间戳，导致调试困难和文件覆盖问题。

```python
# 问题代码 - 缺少错误处理
import sys, json, base64
data = json.load(sys.stdin)
path = f'/tmp/alma-gen-{i}.png'
```

**修复**：添加 API 错误检查和时间戳文件命名。

```python
# 修复代码 - 增强的错误处理
import sys, json, base64, time
data = json.load(sys.stdin)
if 'error' in data:
    print(f'ERROR: {data["error"].get("message", str(data["error"]))}')
    sys.exit(1)
ts = int(time.time())
path = f'/tmp/alma-gen-{ts}-{i}.png'
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `4f529d5` | 修复超时恢复机制，增强图像生成健壮性 |
| `24b3416` | 实现自动 API 密钥提取，简化用户操作 |
| `fb19614` | **关键修复**：更正 API 模型名称为有效模型 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全不可用** | 严重 | 所有图像生成请求因错误模型名称失败 |
| **操作复杂度高** | 中等 | 用户需要手动查找和配置 API 密钥 |
| **数据丢失** | 中等 | 超时情况下已生成的图像无法恢复 |
| **错误信息不清晰** | 低 | API 错误信息未正确传递给用户 |
| **文件管理混乱** | 低 | 生成的图像文件可能被覆盖 |

## 经验教训

### 1. API 集成需要版本管理和监控

使用第三方 API 时，模型名称和端点可能发生变化。错误的模型名称导致整个功能不可用。

**行动项**: 建立 API 端点健康检查机制，定期验证模型可用性。

### 2. 自动化配置管理

手动配置增加了用户负担和出错概率，应该尽可能自动化配置管理。

**行动项**: 审查所有需要手动配置的功能，优先实现自动化配置。

### 3. 超时处理需要考虑数据恢复

网络超时不意味着操作失败，特别是对于长时间运行的任务，需要实现智能恢复机制。

**行动项**: 为所有长时间运行的任务实现状态检查和恢复机制。

### 4. 错误处理和用户反馈

良好的错误处理不仅要捕获错误，还要给用户提供清晰的反馈和解决方案。

**行动项**: 建立统一的错误处理框架，包含错误分类和用户友好的错误消息。

## 预防措施

### 短期

- [ ] 为所有外部 API 添加健康检查端点
- [ ] 审查其他技能文档中的硬编码配置
- [ ] 实现图像生成的端到端测试

### 长期

- [ ] 建立 API 版本管理和迁移策略
- [ ] 实现统一的配置管理系统
- [ ] 开发超时任务的通用恢复框架
- [ ] 建立用户操作流程的自动化测试

## 架构建议

### 推荐的 API 集成模式

```
配置管理
    │
    ├─ 自动密钥提取
    │       │
    │       ├─ localhost API 查询
    │       │
    │       └─ 缓存和验证
    │
    ├─ API 调用
    │       │
    │       ├─ 模型版本检查
    │       │
    │       └─ 错误处理和重试
    │
    └─ 超时恢复
            │
            ├─ 状态检查
            │
            └─ 数据恢复
```

## 相关文档

- `electron/skills/bundled/image-gen/SKILL.md` - 图像生成技能文档和 API 调用脚本
- `electron/channels/message-bridge.ts` - 消息桥接和超时处理逻辑