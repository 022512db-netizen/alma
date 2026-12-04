# Postmortem: 数据导出功能问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-014 |
| **严重级别** | P1 - 高 (数据备份功能失效) |
| **影响范围** | 尝试导出数据的所有用户 |
| **发生时间** | 2026-01-03 |
| **持续时间** | 约 40 分钟的密集修复 |
| **修复 Commits** | 6 个 |

## 事故描述

数据导出功能存在多个层面的问题：

1. **防御性编码缺失**：数据库查询返回空值导致崩溃
2. **API Key 被脱敏**：导出的 provider 没有 API key，备份无法恢复
3. **查询参数解析错误**：选择性导出不工作
4. **archiver 库字符编码问题**：非 ASCII 字符导致 ZIP 损坏
5. **archiver 流式不可靠**：Electron 环境下 ZIP 生成失败
6. **base64 图片导致内存爆炸**：含图片的线程导致 OOM

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01:11 | 添加防御性编码和日志 | `76e5ef5` |
| 01:12 | 包含 API key 在导出中 | `4542b98` |
| 01:14 | 修复查询参数解析 | `a47abde` |
| 01:15 | 使用 Buffer.from 修复编码 | `574208e` |
| 01:19 | 从 archiver 切换到 JSZip | `c1a9091` |
| 01:48 | 剥离 base64 图片 | `91870f3` |

## 根因分析

### 问题 1: 防御性编码缺失 (`76e5ef5`)

**问题**：数据库服务方法可能返回 `undefined` 或 `null`，但导出代码假设总是返回数组。无日志可供调试。

**修复**：

```typescript
// 修复前
const providers = databaseService.getAllProviders();

// 修复后
const providers = databaseService.getAllProviders() || [];
const jsonStr = JSON.stringify(data, null, 2);
console.log(`[Export] providers: ${data.length} items, ${jsonStr.length} bytes`);
```

### 问题 2: API Key 被脱敏 (`4542b98`)

**问题**：API key 出于"安全"考虑被替换为 `'***REDACTED***'`，但这使备份完全无法恢复。

**修复**：移除 API key 脱敏，允许完整导出。

```typescript
// 修复前
const data = providers.map(p => ({
    ...p,
    apiKey: p.apiKey ? '***REDACTED***' : null,
}));

// 修复后
const data = providers.map(p => ({ ...p }));
```

### 问题 3: 查询参数解析 (`a47abde`)

**问题**：前端发送多个 `include` 查询参数，后端解析存在问题。

**修复**：改用逗号分隔格式：

```typescript
// 前端
?include=providers,threads,settings

// 后端
if (typeof includeParams === 'string') {
    includeParams.split(',').forEach(p => p.trim() && includeSet.add(p.trim()));
}
```

### 问题 4: archiver 字符编码 (`574208e`)

**问题**：archiver 库接收原始 JSON 字符串，对非 ASCII 字符可能产生编码问题。

**修复**：使用 `Buffer.from()` 包装：

```typescript
// 修复前
archive.append(jsonStr, { name: 'providers.json' });

// 修复后
archive.on('error', err => {
    console.error('[Export] Archive error:', err);
    throw err;
});
archive.append(Buffer.from(jsonStr, 'utf8'), { name: 'providers.json' });
```

### 问题 5: archiver 流式不可靠 (`c1a9091`)

**问题**：即使修复了 Buffer.from，archiver 的流式特性在 Electron 环境中仍然不可靠，导出仍然失败。

**修复**：完全替换为 JSZip（内存中生成 ZIP）：

```typescript
// 修复前 (archiver - 流式)
const archive = archiver('zip', { zlib: { level: 9 } });
archive.pipe(res);
archive.append(Buffer.from(jsonStr, 'utf8'), { name: 'file.json' });
await archive.finalize();

// 修复后 (JSZip - 内存中)
const zip = new JSZip();
zip.file('file.json', jsonStr);
const zipBuffer = await zip.generateAsync({
    type: 'nodebuffer',
    compression: 'DEFLATE',
    compressionOptions: { level: 9 }
});
res.setHeader('Content-Length', zipBuffer.length);
res.send(zipBuffer);
```

### 问题 6: base64 图片内存爆炸 (`91870f3`)

**问题**：聊天线程可能包含内联的 base64 图片数据。序列化为 JSON 时可能导致：
- 巨大的 JSON 字符串（数百 MB）
- 导出时内存耗尽
- 极慢的导出
- 因内存限制导出失败

**修复**：添加 `stripLargeData()` 帮助函数：

```typescript
const stripLargeData = (message: any): any => {
    try {
        const msg = { ...message };
        if (msg.parts && Array.isArray(msg.parts)) {
            msg.parts = msg.parts.map((part: any) => {
                if (part.type === 'image' && part.image) {
                    if (typeof part.image === 'string' && part.image.startsWith('data:')) {
                        return { ...part, image: '[BASE64_IMAGE_STRIPPED]' };
                    }
                }
                // 类似处理文件部分 (>10KB)
                return part;
            });
        }
        return msg;
    } catch (e) {
        return { error: 'Failed to export message', role: message?.role };
    }
};
```

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **导出崩溃** | 数据库空值导致导出失败 |
| **备份无法恢复** | API key 丢失 |
| **选择性导出失效** | 参数解析错误 |
| **ZIP 损坏** | archiver 编码/流式问题 |
| **OOM 崩溃** | 含图片的线程导致内存耗尽 |

## 经验教训

### 1. 防御性编码是基础

所有数据库查询结果都应该有空值处理。导出功能应该有详细日志便于调试。

**行动项**: 建立数据库访问的防御性编码规范。

### 2. 备份应该完整

为了"安全"而脱敏导出数据是错误的设计。备份必须能完整恢复。

**行动项**: 明确备份 vs 分享的不同需求，分别实现。

### 3. 流式库在 Electron 中可能不可靠

archiver 的流式特性与 Electron 环境不完全兼容。内存中生成更可预测。

**行动项**: 对 Electron 环境的库兼容性进行评估。

### 4. 大数据需要特殊处理

用户数据可能包含意外的大型内容（如图片）。导出功能需要考虑数据大小。

**行动项**: 为大数据导出实现分块或流式处理。

### 5. 导出前应该验证

导出完成前应该验证文件是否有效，而非假设成功。

**行动项**: 添加导出后验证步骤。

## 预防措施

### 短期

- [ ] 添加导出/导入的端到端测试
- [ ] 为大数据导出添加进度指示
- [ ] 添加导出文件大小估算

### 长期

- [ ] 实现流式导出支持大型数据集
- [ ] 添加导出文件完整性验证
- [ ] 考虑增量备份方案

## 数据大小处理策略

```
小数据 (<10MB):
  - 内存中生成 ZIP
  - 单次响应返回

中等数据 (10-100MB):
  - 内存中生成 ZIP
  - 添加进度指示
  - 警告用户可能需要等待

大数据 (>100MB):
  - 流式生成 ZIP
  - 分块传输
  - 或拆分为多个文件
```

## 相关文档

- `electron/server.ts` - 导出 API 端点
- `src/components/settings/ExportDialog.tsx` - 导出 UI
- [JSZip 文档](https://stuk.github.io/jszip/)
