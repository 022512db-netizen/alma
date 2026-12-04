# Postmortem: TTS模型下载功能故障

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-080 |
| **严重级别** | P1 - 高 (核心功能不可用) |
| **影响范围** | 所有尝试下载TTS模型的用户，特别是中国大陆用户 |
| **发生时间** | 2026-02-22 03:57:29 ~ 2026-02-22 04:09:32 |
| **持续时间** | 约 12 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

TTS（文本转语音）模型下载功能出现多个严重问题，导致用户无法正常下载和使用语音合成功能：

1. **网络连接问题**：在网络环境受限的地区（如中国大陆），无法连接到HuggingFace官方服务器下载模型
2. **进度显示错误**：下载进度条显示为0，用户无法了解下载状态和剩余时间
3. **模型状态误报**：系统错误地将部分下载或空目录识别为"模型已准备就绪"，导致TTS功能实际不可用

这些问题组合在一起，使得TTS功能对大部分用户完全不可用，严重影响了产品的语音交互体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-22 03:57 | 修复模型状态检测逻辑 | `1bc179fd` |
| 02-22 04:02 | 修复下载进度条显示 | `d77b331c` |
| 02-22 04:09 | 修复网络连接问题 | `2aef4d1d` |

## 根因分析

### 问题1: 模型状态检测不准确

**文件**: `electron/server.ts`

**问题**：系统只检查模型目录是否存在，而不验证是否包含实际的模型权重文件。部分下载或空目录也会被误判为"模型已准备就绪"。

```typescript
// 问题代码
const hasModel = fs.existsSync(path.join(ttsDir, 'models', 'CustomVoice-1.7B'));
```

**修复**：实现递归检查，查找实际的权重文件（.safetensors、.npz、.bin格式）。

```typescript
// 修复代码
const hasModel = (() => {
    const modelDir = path.join(ttsDir, 'models', 'CustomVoice-1.7B');
    if (!fs.existsSync(modelDir)) return false;
    // Check for actual weight files, not just directory existence
    const findWeights = (dir: string): boolean => {
        try {
            for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
                if (entry.isFile() && /\.(safetensors|npz|bin)$/.test(entry.name)) return true;
                if (entry.isDirectory() && !entry.name.startsWith('.')) {
                    if (findWeights(path.join(dir, entry.name))) return true;
                }
            }
        } catch {
            // ignore
        }
        return false;
    };
    return findWeights(modelDir);
})();
```

### 问题2: 下载进度条显示异常

**文件**: `electron/tts/download_model.py`

**问题**：当HuggingFace API无法返回文件大小信息时（常见于使用xet/LFS的仓库），总大小显示为0，导致进度条无法正常显示。

```python
# 问题代码
try:
    info = api.repo_info(repo_id)
    total_size = sum(s.size for s in info.siblings if s.size)
except Exception:
    total_size = int(2.2 * 1024 * 1024 * 1024)  # fallback ~2.2GB
```

**修复**：改进fallback逻辑，确保在API无法提供大小信息时使用合理的估计值，并优化目录大小计算方法。

```python
# 修复代码
try:
    info = api.repo_info(repo_id)
    total_size = sum(s.size for s in info.siblings if s.size)
except Exception:
    pass
# Fallback when API doesn't report sizes (common with xet/LFS files)
if total_size <= 0:
    total_size = int(2.2 * 1024 * 1024 * 1024)  # ~2.2GB

def get_dir_size(dirpath):
    total = 0
    if not os.path.exists(dirpath):
        return 0
    for root, dirs, files in os.walk(dirpath):
        # Skip hidden dirs like .cache to avoid counting temp download files
        dirs[:] = [d for d in dirs if not d.startswith('.')]
        for f in files:
            if f.startswith('.'):
                continue
            try:
                total += os.path.getsize(os.path.join(root, f))
            except OSError:
                pass
    return total
```

### 问题3: 网络连接和代理兼容性问题

**文件**: `electron/server.ts`, `electron/tts/download_model.py`

**问题**：在网络访问受限的环境中无法连接HuggingFace官方服务器，且使用hf-xet传输协议时与HTTP代理不兼容。

```python
# 问题代码 - 缺少网络检测和镜像站fallback机制
# 直接使用官方HuggingFace端点，在中国大陆等地区无法访问
```

**修复**：实现自动网络检测和镜像站fallback机制，禁用hf-xet协议以确保代理兼容性。

```python
# 修复代码
# Use HF mirror if HF_ENDPOINT is set (e.g. for China), or auto-detect
hf_endpoint = os.environ.get("HF_ENDPOINT", "")
if not hf_endpoint:
    # Auto-detect: try the official endpoint first with a short timeout
    try:
        import urllib.request
        req = urllib.request.Request("https://huggingface.co", method="HEAD")
        urllib.request.urlopen(req, timeout=5)
    except Exception:
        # Official endpoint unreachable, use mirror
        hf_endpoint = "https://hf-mirror.com"
        os.environ["HF_ENDPOINT"] = hf_endpoint
        report({"status": "progress",
                "message": "Using HuggingFace mirror (hf-mirror.com)..."})

# Disable hf-xet transfer to use standard HTTPS (works better with proxies)
os.environ["HF_HUB_ENABLE_HF_TRANSFER"] = "0"
```

```typescript
// 修复代码 - 服务器端环境变量传递
// Disable hf-xet protocol so downloads use standard HTTPS (works with proxies)
proxyEnv.HF_HUB_ENABLE_HF_TRANSFER = '0';
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `1bc179fd` | 修复TTS本地状态检测，验证实际权重文件存在 |
| `d77b331c` | 修复TTS模型下载进度条显示问题 |
| `2aef4d1d` | 修复TTS模型下载网络连接问题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 严重 | 中国大陆用户无法下载TTS模型 |
| **用户体验差** | 高 | 下载进度显示为0，用户不知道下载状态 |
| **误导性状态** | 中 | 部分下载被显示为"准备就绪"，实际无法使用 |
| **代理兼容性** | 中 | 企业用户通过HTTP代理无法正常下载 |

## 经验教训

### 1. 国际化部署需要考虑网络环境差异

不同地区的网络访问策略和可用性存在显著差异，系统应该具备自动检测和fallback机制。

**行动项**: 为所有外部服务建立镜像站或CDN fallback机制，特别是面向全球用户的关键资源。

### 2. 状态检测应该验证功能完整性，而非仅检查存在性

检查目录存在并不等于功能可用，应该验证关键文件的完整性。

**行动项**: 建立完整性检查标准，对所有下载资源实施深度验证。

### 3. 进度反馈对用户体验至关重要

大文件下载时，准确的进度信息是用户体验的关键组成部分。

**行动项**: 实现robust的进度追踪机制，包括fallback估算和异常处理。

### 4. 网络协议兼容性测试不足

新的传输协议（如hf-xet）虽然可能提供更好的性能，但可能与现有网络基础设施不兼容。

**行动项**: 在引入新的网络协议前，进行充分的兼容性测试，特别是代理环境。

## 预防措施

### 短期

- [ ] 为所有HuggingFace模型下载添加镜像站支持
- [ ] 实现模型下载的完整性验证机制
- [ ] 添加网络环境检测和自动fallback逻辑
- [ ] 改进下载进度追踪的健壮性

### 长期

- [ ] 建立全球CDN分发网络，减少对单一服务提供商的依赖
- [ ] 实现断点续传和重试机制
- [ ] 开发网络诊断工具，帮助用户排查下载问题
- [ ] 建立模型资源的本地缓存和共享机制

## 架构建议

### 推荐的模型下载架构

```
下载请求
    │
    ├─ 网络环境检测
    │       │
    │       ├─ 官方源测试
    │       └─ 镜像站fallback
    │
    ├─ 协议选择
    │       │
    │       ├─ 代理兼容性检查
    │       └─ 传输协议选择
    │
    ├─ 进度追踪
    │       │
    │       ├─ 实时大小计算
    │       └─ fallback估算
    │
    └─ 完整性验证
            │
            ├─ 权重文件检查
            └─ 功能可用性测试
```

## 相关文档

- `electron/server.ts` - TTS服务器端逻辑和环境配置
- `electron/tts/download_model.py` - 模型下载脚本和进度追踪
- `electron/tts/` - TTS模块整体架构