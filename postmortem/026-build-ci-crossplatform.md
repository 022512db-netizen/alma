# Build/CI 与跨平台构建故障事后分析

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | INC-026 |
| **严重程度** | P1 - 高 |
| **影响范围** | macOS 双架构构建产物覆盖、原生模块跨架构缓存污染、CI 发布流程失败、生产环境 Sentry 监控失效、devTools 暴露 |
| **事故时间** | 2025-12-01 ~ 2025-12-07 (约 7 天) |
| **修复提交数** | 13 个修复提交 |
| **涉及文件** | .github/workflows/release.yml, electron-builder.yml, electron.vite.config.ts, electron/main.ts, vite.config.ts, package.json |

## 事故描述

本次事故涉及 Alma 应用的 Build/CI 系统和跨平台构建多个层面的问题，主要分为五大类：

1. **macOS 双架构构建产物覆盖**：arm64 和 x64 架构的构建产物在发布流程中互相覆盖，导致用户下载到错误架构的安装包。

2. **原生模块跨架构缓存污染**：pnpm 缓存未按架构隔离，导致 sqlite-vec 等原生模块被错误地跨架构复用。

3. **CI 发布流程配置错误**：包括命令错误、权限不足、git 历史深度不足等多个问题，导致发布流程反复失败。

4. **生产环境配置注入失败**：Sentry DSN 在打包应用中无法读取，导致错误监控完全失效。

5. **安全配置缺失**：生产环境 devTools 未禁用，存在安全隐患。

## 时间线

| 时间 | 事件 |
|------|------|
| 2025-12-01 15:11 | `ac6705b` 发现 Playwright 被打包进主 bundle 导致体积过大，将其外部化 |
| 2025-12-03 12:58 | `50633c1` 发现 `pnpm publish` 命令错误执行了 npm 内置命令而非脚本 |
| 2025-12-03 13:26 | `8285521` 发现 CI 构建 job 缺少 contents write 权限导致无法上传 artifacts |
| 2025-12-04 03:13 | `8bd99f0` 发现浅克隆导致 changelog 生成时 commit 列表为空 |
| 2025-12-04 22:37 | `d78e842` 尝试添加平台特定 sqlite-vec 包作为直接依赖解决跨平台问题 |
| 2025-12-04 22:40 | `9aa45e5` 回滚上述修复，发现方案不可行 |
| 2025-12-04 23:01 | `cda6217` 重新应用修复 |
| 2025-12-05 00:32 | `f18695b` 发现真正根因是 pnpm 缓存跨架构污染，添加架构到缓存 key |
| 2025-12-05 00:33 | `1ad69d5` 再次回滚 sqlite-vec 平台包修复，确认缓存污染是根因 |
| 2025-12-05 00:52 | `2046997` 发现 electron-builder.yml 中硬编码架构列表导致产物覆盖 |
| 2025-12-05 01:41 | `b857260` 实现 macOS 双架构 latest-mac.yml 合并逻辑 |
| 2025-12-07 17:35 | `10e9b5f` 发现生产环境 devTools 未禁用，添加安全配置 |
| 2025-12-07 19:36 | `b40b385` 发现 Sentry DSN 在打包应用中无法读取，改用构建时注入 |

## 根因分析

### 根因 1: macOS 双架构构建产物互相覆盖

**问题描述**：在 GitHub Actions 发布流程中，arm64 和 x64 架构的 macOS 构建产物在下载时互相覆盖，导致最终只有一个架构的安装包可用，且 `latest-mac.yml` 自动更新文件内容不完整。

**根本原因**：存在两个层面的问题：

1. **electron-builder.yml 硬编码架构列表**：配置文件中指定了两个架构，导致每个构建 job 都尝试生成双架构产物：

```yaml
# 错误配置 (2046997 修复前)
mac:
  target:
    - target: dmg
      arch:
        - x64
        - arm64
    - target: zip
      arch:
        - x64
        - arm64
```

2. **产物下载到同一目录**：在 finalize-release job 中，两个架构的产物下载到同一目录导致覆盖：

```yaml
# 错误配置 - 两个架构下载到同一目录
- name: Download macOS arm64 artifacts
  uses: actions/download-artifact@v4
  with:
    name: build-mac-arm64
    path: dist-electron  # 会被 x64 覆盖

- name: Download macOS x64 artifacts
  uses: actions/download-artifact@v4
  with:
    name: build-mac-x64
    path: dist-electron  # 覆盖 arm64 的文件
```

**修复方案**：

```yaml
# electron-builder.yml (2046997)
# 移除硬编码架构，由 CLI --arch 参数控制
mac:
  target:
    - dmg
    - zip
  artifactName: '${name}-${version}-${os}-${arch}.${ext}'
```

```yaml
# release.yml (b857260)
# 分别下载到不同目录
- name: Download macOS arm64 artifacts
  uses: actions/download-artifact@v4
  with:
    name: build-mac-arm64
    path: dist-electron-mac-arm64

- name: Download macOS x64 artifacts
  uses: actions/download-artifact@v4
  with:
    name: build-mac-x64
    path: dist-electron-mac-x64

# 合并产物和 yml 文件
- name: Merge macOS artifacts and yml files
  run: |
    mkdir -p dist-electron
    cp dist-electron-mac-arm64/*.dmg dist-electron/ 2>/dev/null || true
    cp dist-electron-mac-arm64/*.zip dist-electron/ 2>/dev/null || true
    cp dist-electron-mac-x64/*.dmg dist-electron/ 2>/dev/null || true
    cp dist-electron-mac-x64/*.zip dist-electron/ 2>/dev/null || true

    # 合并 latest-mac.yml
    ARM64_YML="dist-electron-mac-arm64/latest-mac.yml"
    X64_YML="dist-electron-mac-x64/latest-mac.yml"
    MERGED_YML="dist-electron/latest-mac.yml"

    # 提取版本和发布日期
    VERSION=$(grep "^version:" "$ARM64_YML" | head -1)
    RELEASE_DATE=$(grep "^releaseDate:" "$ARM64_YML" | head -1)

    # 合并两个 yml 的 files 部分
    ARM64_FILES=$(awk '/^files:/{flag=1; next} /^[a-zA-Z]/ && flag{flag=0} flag' "$ARM64_YML")
    X64_FILES=$(awk '/^files:/{flag=1; next} /^[a-zA-Z]/ && flag{flag=0} flag' "$X64_YML")

    # 创建合并后的 yml
    echo "$VERSION" > "$MERGED_YML"
    echo "files:" >> "$MERGED_YML"
    echo "$ARM64_FILES" >> "$MERGED_YML"
    echo "$X64_FILES" >> "$MERGED_YML"
```

### 根因 2: pnpm 缓存跨架构污染

**问题描述**：不同 macOS 架构 (arm64/x64) 的构建 job 共享同一个 pnpm 缓存，导致 sqlite-vec 等原生模块被错误地复用，arm64 构建使用了 x64 的原生模块。

**根本原因**：缓存 key 未包含架构信息：

```yaml
# 错误配置 - 缓存 key 不区分架构
- name: Setup pnpm cache
  uses: actions/cache@v4
  with:
    path: ${{ env.STORE_PATH }}
    key: ${{ runner.os }}-pnpm-store-${{ hashFiles('**/pnpm-lock.yaml') }}
    restore-keys: |
      ${{ runner.os }}-pnpm-store-
```

**修复方案** (`f18695b`)：

```yaml
# 添加架构到缓存 key
- name: Setup pnpm cache
  uses: actions/cache@v4
  with:
    path: ${{ env.STORE_PATH }}
    key: ${{ runner.os }}-${{ matrix.arch }}-pnpm-store-${{ hashFiles('**/pnpm-lock.yaml') }}
    restore-keys: |
      ${{ runner.os }}-${{ matrix.arch }}-pnpm-store-
```

### 根因 3: CI 命令和权限配置错误

**问题描述**：多个 CI 配置错误导致发布流程无法正常运行。

**根本原因 3.1 - pnpm 命令错误** (`50633c1`)：

```yaml
# 错误 - pnpm publish 执行的是 npm 内置发布命令
run: pnpm publish --${{ matrix.arch }}

# 正确 - pnpm run publish 执行 package.json 中定义的脚本
run: pnpm run publish -- --${{ matrix.arch }}
```

**根本原因 3.2 - 权限不足** (`8285521`)：

```yaml
# 修复前 - 缺少 contents write 权限
jobs:
  build:
    # 无 permissions 配置

# 修复后 - 添加必要权限
jobs:
  build:
    permissions:
      contents: write  # electron-builder 创建 release 和上传 artifacts 所需
```

**根本原因 3.3 - 浅克隆导致 changelog 生成失败** (`8bd99f0`)：

```yaml
# 修复前 - 默认浅克隆
- name: Checkout
  uses: actions/checkout@v4

# 修复后 - 获取完整历史
- name: Checkout
  uses: actions/checkout@v4
  with:
    fetch-depth: 0
    fetch-tags: true
```

```bash
# 添加空 commits 回退处理
COMMITS=$(git log ${{ steps.prev_tag.outputs.prev_tag }}..${{ steps.version.outputs.version }} --pretty=format:"%s" --no-merges 2>/dev/null || git log --pretty=format:"%s" --no-merges -20)

if [ -z "$COMMITS" ]; then
  echo "No commits found, using fallback"
  echo "### Changes" > /tmp/changelog.md
  echo "- Various improvements and bug fixes" >> /tmp/changelog.md
  exit 0
fi
```

### 根因 4: Sentry DSN 运行时环境变量不可用

**问题描述**：打包后的 Electron 应用无法读取 `process.env.SENTRY_DSN`，导致 Sentry 错误监控完全失效。

**根本原因**：打包后的应用运行在用户机器上，无法访问 CI 构建时的环境变量：

```typescript
// 错误 - 运行时读取环境变量
const SENTRY_DSN = process.env.SENTRY_DSN;  // 打包后始终为 undefined
```

**修复方案** (`b40b385`)：

```typescript
// electron.vite.config.ts - 构建时注入
export default defineConfig({
    main: {
        plugins: [externalizeDepsPlugin()],
        define: {
            // 构建时将 SENTRY_DSN 的值内联到代码中
            'process.env.SENTRY_DSN': JSON.stringify(process.env.SENTRY_DSN || ''),
        },
        // ...
    },
});
```

### 根因 5: 生产环境 devTools 未禁用

**问题描述**：打包后的生产应用仍可打开开发者工具，存在安全隐患和用户体验问题。

**根本原因**：BrowserWindow 配置未根据运行环境禁用 devTools：

```typescript
// 修复前 - 所有环境都可打开 devTools
const mainWindow = new BrowserWindow({
    webPreferences: {
        preload: path.join(__dirname, '../preload/index.js'),
        nodeIntegration: false,
        contextIsolation: true,
        // 未配置 devTools
    },
});
```

**修复方案** (`10e9b5f`)：

```typescript
// 修复后 - 生产环境禁用 devTools
const mainWindow = new BrowserWindow({
    webPreferences: {
        preload: path.join(__dirname, '../preload/index.js'),
        nodeIntegration: false,
        contextIsolation: true,
        devTools: !app.isPackaged,  // 仅开发环境启用
    },
});

// 同样应用于 settings window 和 quick chat window
```

### 根因 6: Playwright 被打包进主 bundle

**问题描述**：Playwright 及其依赖被打包进主进程 bundle，导致包体积异常膨胀。

**根本原因**：vite.config.ts 的 external 配置未包含 Playwright：

```typescript
// 修复前
build: {
    rollupOptions: {
        external: ['electron-liquid-glass'],
    },
},
```

**修复方案** (`ac6705b`)：

```typescript
// 修复后 - 将 Playwright 外部化
build: {
    rollupOptions: {
        // Keep native modules and large Node-only deps external
        external: ['electron-liquid-glass', 'playwright', 'playwright-core'],
    },
},
```

## 用户影响

1. **安装包架构错误**：macOS 用户可能下载到错误架构的安装包，arm64 Mac 用户运行 x64 版本会导致性能下降（需 Rosetta 转译）或原生模块加载失败。

2. **自动更新失效**：`latest-mac.yml` 不完整导致某些架构的用户无法收到自动更新。

3. **错误监控盲区**：Sentry DSN 注入失败导致生产环境的崩溃和错误无法被捕获，影响问题排查。

4. **安全风险**：生产环境 devTools 可用允许用户查看应用内部状态、执行任意 JavaScript，存在潜在安全隐患。

5. **发布延迟**：CI 配置错误导致多次发布失败，新版本交付延迟。

6. **Changelog 缺失**：浅克隆导致 changelog 生成失败，用户无法了解版本更新内容。

## 经验教训

### 应该做的 (What Went Well)

1. **快速迭代定位问题**：通过多次 revert 和重新应用，快速缩小问题范围，最终定位到缓存污染是根因。

2. **完善的回退机制**：sqlite-vec 平台包修复的快速回滚避免了错误方案造成更大影响。

3. **详细的 commit message**：每个修复 commit 都详细描述了问题原因和解决方案，便于后续追溯。

### 需要改进 (What Went Wrong)

1. **缓存策略考虑不周**：未意识到原生模块需要架构隔离的缓存，导致难以复现的跨架构问题。

2. **配置分散难以维护**：架构配置分散在 electron-builder.yml 和 CI workflow 中，互相冲突时难以发现。

3. **环境变量注入方式不当**：未理解打包后应用与构建环境的隔离，导致运行时配置失效。

4. **安全配置遗漏**：生产环境配置未经安全审查清单验证。

5. **CI 测试覆盖不足**：缺少对 CI 配置变更的验证机制，配置错误只能在实际发布时发现。

## 预防措施

### 短期措施

1. **[已完成]** 添加架构信息到所有缓存 key，确保原生模块隔离。

2. **[已完成]** 统一架构控制到 CI workflow 的 `--arch` 参数，移除 electron-builder.yml 中的硬编码。

3. **[已完成]** 使用 Vite define 注入需要在打包后使用的环境变量。

4. **[已完成]** 在所有 BrowserWindow 配置中添加 `devTools: !app.isPackaged`。

### 长期措施

1. **建立 CI 配置变更验证流程**：对 workflow 文件的修改增加 dry-run 或 matrix 子集测试。

2. **跨平台构建矩阵可视化**：建立构建产物矩阵检查工具，确保所有目标平台/架构都有对应产物。

3. **安全配置清单**：建立生产环境安全配置清单，在发布前自动检查：
   - devTools 禁用状态
   - 环境变量注入完整性
   - 代码签名状态

4. **构建缓存策略文档化**：明确记录哪些依赖需要架构隔离、哪些可以共享，作为 CI 配置指南。

5. **端到端发布流程测试**：建立发布流程的 staging 测试环境，在正式发布前验证完整流程。

6. **产物验证自动化**：在发布前自动验证：
   - 各架构安装包的文件完整性
   - 原生模块架构匹配性
   - latest-*.yml 文件内容正确性

---

**文档版本**: 1.0
**最后更新**: 2025-12-07
**作者**: 系统自动生成
