# Postmortem: ALMA工具环境配置问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-056 |
| **严重级别** | P2 - 中等 (功能不可用) |
| **影响范围** | 所有使用 Bash 工具执行 ALMA CLI 命令的用户 |
| **发生时间** | 2026-02-11 |
| **持续时间** | 约 36 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

ALMA CLI 工具在 Bash 环境中无法正常工作，主要表现为两个问题：

1. **命令未找到错误**：在开发模式和某些环境下，系统无法找到 `alma` 命令，因为 CLI 工具的安装路径未正确添加到 PATH 环境变量中
2. **API 连接失败**：在打包模式下，ALMA CLI 无法连接到动态端口的 API 服务器，因为缺少 `ALMA_API_URL` 环境变量

这导致用户在使用 Bash 工具执行任何 ALMA 相关命令时都会失败，严重影响了自动化工作流的可用性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-11 17:33 | 修复 PATH 环境变量配置 | `193d809` |
| 02-11 17:34 | 修复 API URL 传递 | `90a5f4f` |

## 根因分析

### 问题 1: PATH 环境变量配置不完整

**文件**: `electron/tools/shellManager.ts`

**问题**：原有的 PATH 配置逻辑只考虑了单一的 ALMA CLI 安装路径，且在开发模式下无法找到应用自带的 CLI 工具。

```typescript
// 问题代码
// Ensure ~/.local/bin is in PATH (where alma CLI wrapper lives)
function getEnhancedEnv(): NodeJS.ProcessEnv {
    const isWin = process.platform === 'win32';
    const sep = isWin ? ';' : ':';

    // Where alma CLI wrapper lives per platform
    const almaBinDir = isWin
        ? path.join(process.env.LOCALAPPDATA || path.join(os.homedir(), 'AppData', 'Local'), 'Alma', 'bin')
        : path.join(os.homedir(), '.local', 'bin');

    const envPath = process.env.PATH || '';
    const enhancedPath = envPath.includes(almaBinDir) ? envPath : `${almaBinDir}${sep}${envPath}`;
    return { ...process.env, PATH: enhancedPath };
}
```

**修复**：扩展为支持多个可能的 CLI 安装路径，包括系统路径和应用内置路径。

```typescript
// 修复代码
// Ensure alma CLI is in PATH
function getEnhancedEnv(): NodeJS.ProcessEnv {
    const isWin = process.platform === 'win32';
    const sep = isWin ? ';' : ':';

    // Directories where alma CLI might live
    const almaDirs = isWin
        ? [path.join(process.env.LOCALAPPDATA || path.join(os.homedir(), 'AppData', 'Local'), 'Alma', 'bin')]
        : [
              path.join(os.homedir(), '.local', 'bin'), // installed wrapper
              '/usr/local/bin', // symlink (common on macOS)
          ];

    // Also add the alma bin dir from the running app (dev mode or packaged)
    // __dirname in packaged app points to app.asar/electron/tools, go up to find bin/
    const appBinDir = path.resolve(__dirname, '..', '..', 'bin');

    const envPath = process.env.PATH || '';
    const dirsToAdd = [...almaDirs, appBinDir].filter(d => !envPath.includes(d));
    const enhancedPath = dirsToAdd.length > 0 ? `${dirsToAdd.join(sep)}${sep}${envPath}` : envPath;
    return { ...process.env, PATH: enhancedPath };
}
```

### 问题 2: 缺少 API 服务器地址配置

**文件**: `electron/tools/shellManager.ts`

**问题**：ALMA CLI 需要知道 API 服务器的地址才能与应用后端通信，但在打包模式下端口是动态分配的，CLI 无法自动发现正确的端口。

```typescript
// 问题代码
return { ...process.env, PATH: enhancedPath };
```

**修复**：将动态的 API 服务器端口通过 `ALMA_API_URL` 环境变量传递给 CLI 工具。

```typescript
// 修复代码
return {
    ...process.env,
    PATH: enhancedPath,
    // Pass API port to alma CLI so it can find the server
    ...(process.env.API_SERVER_PORT ? { ALMA_API_URL: `http://localhost:${process.env.API_SERVER_PORT}` } : {}),
};
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `193d809` | 扩展 PATH 配置支持多个 CLI 安装路径 |
| `90a5f4f` | 通过环境变量传递 API 服务器地址 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 高 | Bash 工具中无法执行 ALMA CLI 命令 |
| **工作流中断** | 高 | 自动化脚本和任务执行失败 |
| **开发体验** | 中 | 开发模式下工具链不完整 |
| **错误提示不明确** | 中 | "command not found" 错误缺乏上下文 |

## 经验教训

### 1. 环境变量配置需要考虑多种部署场景

在设计工具链时，必须考虑开发模式、打包模式、不同操作系统等多种环境的差异。单一路径配置往往在某些场景下会失效。

**行动项**: 建立环境配置测试矩阵，覆盖所有部署场景。

### 2. 动态配置需要运行时传递

对于动态分配的资源（如端口号），不能依赖静态配置或自动发现，应该通过环境变量或配置文件显式传递。

**行动项**: 审查所有动态资源的配置传递机制。

### 3. 工具链集成需要完整的环境隔离测试

CLI 工具的环境依赖往往复杂，需要在干净的环境中测试工具链的完整性。

**行动项**: 添加 Docker 容器化的集成测试。

## 预防措施

### 短期

- [ ] 添加 ALMA CLI 可用性的启动检查
- [ ] 在 Shell 工具执行前验证必要的环境变量
- [ ] 添加更清晰的错误提示和诊断信息

### 长期

- [ ] 实现工具链健康检查机制
- [ ] 建立多环境的自动化测试流水线
- [ ] 考虑将 CLI 工具完全内置到应用中，避免外部依赖

## 相关文档

- `electron/tools/shellManager.ts` - Shell 环境管理和命令执行
- `electron/shellDetector.ts` - Shell 环境检测
- `electron/tools/utils.ts` - 工具链工具函数