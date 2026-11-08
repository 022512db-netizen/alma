# Postmortem: macOS 12 兼容性修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-349 |
| **严重级别** | P1 - 高 (兼容性导致部分用户无法启动 / 功能不可用) |
| **影响范围** | 被 updater 从 Electron 版本迁移到 desktop-native 原生应用的 macOS 12 用户 |
| **发生时间** | 2026-11-09 07:13:15 ~ 2026-11-09 07:13:16 +0800 |
| **持续时间** | 约 1 秒（两次修复 Commit 同日连续合入） |
| **修复 Commits** | 2 个 |

## 事故描述

desktop-native 版本将 Electron 用户在 macOS 12 上迁移到原生应用时，没有任何 macOS 版本提示或保护。由于构建链中的多个组件默认提升了最低 macOS 版本要求，原生应用在 macOS 12 Monterey 上无法启动。

具体表现包括：

1. **应用可执行文件无法启动**：Go 1.27 的链接器在 darwin 可执行文件中写入 `minos 13.0`，而应用声明支持 macOS 12。
2. **捆绑的 Node 24 无法加载**：Node 24 官方 darwin 构建要求 macOS 13.5，打包时直接使用了宿主环境或 `-node` 传入的 Node，没有固定到支持 macOS 12 的 Node 22。
3. **可选功能二进制在不支持的 macOS 上产生 `dyld` 错误**：Bun、onnxruntime、whisper、sqlite-vec、font-list helpers、Computer Use helper 等二进制要求 macOS 13+，但它们在功能被使用时才加载，导致用户在 macOS 12 上触发功能时会遇到难以理解的动态链接错误。
4. **部分 macOS 12 用户看不到清晰的能力限制说明**：本地嵌入模型、Computer Use、Bun 相关功能直接失败，而不是给出“需要 macOS 13+”的明确提示。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-09 07:13:15 | 修复 desktop-native 在 macOS 12 上无法启动：可执行文件与捆绑 Node 声明为 macOS 13+ | `c34a7774` |
| 2026-11-09 07:13:16 | 为 macOS 13+ 才可用的功能增加明确的不支持说明 | `d94e6ea1` |

## 根因分析

### 问题 1: Go 1.27 链接器默认写入 macOS 13.0 最低版本

**文件**: `desktop-native/third_party/mygo/cmd/mygo/build.go`、`desktop-native/cmd/almapack/m12_macos12.go`

**问题**：
原生应用的 Go 可执行文件由 mygo 构建。Go 1.27 的 darwin 链接器在未显式指定最低系统版本时，会默认写入 `LC_BUILD_VERSION` 中的 `minos 13.0`。这导致即使应用代码本身可以在 macOS 12 上运行，Mach-O 加载器也会拒绝启动。

**修复**：
mygo 在链接 darwin 可执行文件时显式传入 `-macos=<minimumSystemVersion>`，并设置 `MACOSX_DEPLOYMENT_TARGET`，使生成的可执行文件最低系统版本为 macOS 12.0。

同时在 `m12_macos12.go` 中新增检查逻辑，确保构建后的所有 Mach-O 都满足应用声明的 `LSMinimumSystemVersion`：

```go
const (
	// macMinimumSystemVersion is Info.plist's LSMinimumSystemVersion.
	macMinimumSystemVersion = "12.0"
	// darwinNodeVersion is the Node macOS builds bundle (Node 22 LTS, ABI
	// 127): the newest Node whose darwin builds run on macOS 12.
	darwinNodeVersion = "22.23.4"
	darwinNodeMajor   = "22"
)
```

### 问题 2: 打包时捆绑了要求 macOS 13.5 的 Node 24

**文件**: `desktop-native/cmd/almapack/k2_main.go`、`desktop-native/cmd/almapack/m12_macos12.go`、`desktop-native/PACKAGING.md`

**问题**：
修复前，macOS 打包时捆绑的 Node 完全取决于 `-node`、`-fetch-node` 或 `PATH`。如果打包机器上运行的是 Node 23/24，则打包产物会捆绑一个要求 macOS 13.5 的 Node。macOS 12 用户启动应用时，即使 Go 可执行文件能够加载，随应用一起启动的 Node 运行时也无法加载。

修复前 `PACKAGING.md` 的描述是：

```markdown
- The bundled Node is whatever `-node` or PATH gives. Pin it to the Node
  that `build:server` targets.
```

**修复**：
新增 `m12PinNode()`，在 macOS 构建时强制捆绑 Node 22。任何传入的非 Node 22 都会被替换为 `darwinNodeVersion`。

`k2_main.go` 中在参数校验前新增：

```go
if err := p.m12PinNode(); err != nil { // m12_macos12.go
	return err
}
```

`m12_macos12.go` 中：

```go
// m12PinNode runs first in k2Prepare: a macOS build bundles Node
// darwinNodeMajor. A -fetch-node of another major becomes
// darwinNodeVersion; so does a -node (or PATH) Node of another major that
// runs here.
func (p *packer) m12PinNode() error {
	if p.goos != "darwin" {
		return nil
	}
	why := func(v string) {
		logf("macOS: bundling Node %s, not %s: Alma runs on macOS %s, and Node 23 and later need macOS 13.5", darwinNodeVersion, v, macMinimumSystemVersion)
	}
	if v := strings.TrimPrefix(p.k2.fetchNode, "v"); v != "" {
		if m12Major(v) != darwinNodeMajor {
			why(v)
			p.k2.fetchNode = darwinNodeVersion
		}
		return nil
	}
	if !p.native() {
		return nil
	}
	v := "none"
	if node, err := p.nodeBinary(); err == nil {
		out, err := output("", node, "-p", "process.versions.node")
		if err != nil {
			return err
		}
		if v = strings.TrimSpace(out); m12Major(v) == darwinNodeMajor {
			return nil
		}
	}
	why(v)
	node, err := k2FetchNode(darwinNodeVersion, p.goos, p.goarch)
	if err != nil {
		return err
	}
	p.node, p.m12.nodeVersion = node, darwinNodeVersion
	return nil
}
```

`PACKAGING.md` 更新为：

```markdown
- On Windows and Linux the bundled Node is whatever `-node`, `-fetch-node`
  or PATH gives. On macOS it is always Node 22 (`darwinNodeVersion` in
  `cmd/almapack/m12_macos12.go`): Node 23 and later are built for macOS
  13.5, and Alma runs on macOS 12.
```

### 问题 3: 跨架构构建时原生模块 ABI 与目标 Node 不一致

**文件**: `desktop-native/cmd/almapack/stage.go`

**问题**：
在交叉打包时，`better-sqlite3` 等原生模块会针对宿主 Node 的 ABI 安装，而不是目标 Node 的 ABI。当宿主 Node 与目标捆绑 Node 主版本不同时，打包产物中的原生模块会因 ABI 不匹配而无法加载。

**修复**：
交叉构建时通过 `npm_config_target` 将目标 Node 版本传给 npm，使原生模块预编译产物匹配捆绑 Node 的 ABI，而不是宿主 Node 的 ABI。

### 问题 4: 缺少构建后 Mach-O 最低版本检查

**文件**: `desktop-native/cmd/almapack/m12_macos12.go`、`desktop-native/cmd/almapack/main.go`

**问题**：
在 `c34a7774` 之前，构建流程不会检查任何一个 Mach-O 是否要求比应用声明的 `LSMinimumSystemVersion` 更新的 macOS。因此 Go 1.27、Node 24、onnxruntime、Bun 等二进制会混入产物，而没有构建期拦截。

**修复**：
新增 `m12CheckMinOS()`，在构建后遍历所有 Mach-O，读取 `LC_BUILD_VERSION` / `LC_VERSION_MIN_MACOSX`，对需要比 `LSMinimumSystemVersion` 更高系统的 Mach-O 直接报错。可选二进制可以通过 `m12LateBinaries` 白名单免于失败，但必须满足“仅在功能使用时才加载”的要求。

```go
// m12CheckMinOS fails when a Mach-O under app is built for a newer macOS
// than min, other than m12LateBinaries.
func m12CheckMinOS(app, min string) error {
	limit, err := m12ParseVersion(min)
	if err != nil {
		return fmt.Errorf("minimum macOS %q: %w", min, err)
	}
	checked := 0
	late := map[string]int{}
	var bad []string
	err = filepath.WalkDir(app, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		mins, isMacho := m12MinOS(path)
		if !isMacho {
			return nil
		}
		checked++
		rel, _ := filepath.Rel(app, path)
		rel = filepath.ToSlash(rel)
		for _, v := range mins {
			if v <= limit {
				continue
			}
			if lb, ok := m12Late(rel); ok {
				late[lb.why]++
				return nil
			}
			bad = append(bad, fmt.Sprintf("%s (macOS %s)", rel, m12FormatVersion(v)))
			return nil
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return fmt.Errorf("built for a newer macOS than LSMinimumSystemVersion %s (Alma would not start there; build it for %s, or, when it loads only on use and its feature says so on an older macOS, add it to m12LateBinaries):\n  %s", min, min, strings.Join(bad, "\n  "))
	}
	logf("Minimum macOS check: %d Mach-O files run on macOS %s", checked-m12Sum(late), min)
	for _, lb := range m12LateBinaries {
		if n := late[lb.why]; n > 0 {
			logf("  newer macOS, optional (%d): %s", n, lb.why)
		}
	}
	return nil
}
```

### 问题 5: Bun 二进制在 macOS 12 上被直接加载，产生 `dyld` 错误

**文件**: `electron/bunPath.ts`、`electron/bunSandbox.ts`

**问题**：
Bun 1.1.21 及之后的版本均构建为 macOS 13+。macOS 12 用户在执行代码运行、预览、插件或 sherpa TTS 等依赖 Bun 的功能时，会触发无法理解的 `dyld` 错误，而不是得到清晰的能力限制说明。

修复前 `electron/bunPath.ts`：

```typescript
export function resolveBunPath(): string | null {
    const isWin = process.platform === 'win32';
    const bunFilename = isWin ? 'bun.exe' : 'bun';
    // ...
}
```

修复前 `electron/bunSandbox.ts`：

```typescript
const bunPath = resolveBunPath();
if (!bunPath) {
    throw new Error('Bun runtime not found');
}
```

**修复**：
在解析 Bun 路径前先检查 Darwin 主版本，macOS 12（Darwin 21）及更早返回不支持原因；所有调用方在 Bun 为空时展示该原因。

`electron/bunPath.ts` 新增：

```typescript
export function bunUnsupportedReason(): string | null {
    if (process.platform !== 'darwin') return null;
    const darwinMajor = Number.parseInt(os.release().split('.')[0] ?? '', 10);
    if (Number.isFinite(darwinMajor) && darwinMajor < 22) {
        return 'This feature needs macOS 13 or later: the Bun runtime it uses does not run on macOS 12.';
    }
    return null;
}

export function resolveBunPath(): string | null {
    if (bunUnsupportedReason()) return null;
    const isWin = process.platform === 'win32';
    const bunFilename = isWin ? 'bun.exe' : 'bun';
    // ...
}
```

`electron/bunSandbox.ts` 修改为：

```typescript
const bunPath = resolveBunPath();
if (!bunPath) {
    throw new Error(bunUnsupportedReason() ?? 'Bun runtime not found');
}
```

### 问题 6: 本地嵌入模型 onnxruntime-node 在 macOS 12 / 13.0-13.2 上无明确错误

**文件**: `electron/local-embedding-service.ts`、`electron/memory-service.ts`

**问题**：
`onnxruntime-node` 的 macOS 二进制要求 macOS 13.3（Darwin 22.4）。在 macOS 12 或 macOS 13.0-13.2 上加载本地嵌入模型时，会在首次导入运行时时触发底层的 `dyld` 错误。用户看到的是不透明的绑定加载失败，而不是“请切换远端嵌入模型”等可操作的提示。

修复前 `loadModel` 中没有操作系统检查：

```typescript
const info = this.resolveModel(modelIdOrHfId);
const hfId = info?.huggingfaceId ?? modelIdOrHfId;

// Already loaded — refresh LRU position.
if (this.resident.has(hfId)) {
    this.touch(hfId);
}
```

**修复**：
新增 `localEmbeddingUnsupportedReason()`，在加载前检测 macOS 版本。低于 13.3 时直接抛出带有 `EMBEDDING_UNSUPPORTED_OS` 错误码的异常。

`electron/local-embedding-service.ts`：

```typescript
export const EMBEDDING_UNSUPPORTED_OS = 'EMBEDDING_UNSUPPORTED_OS';

export function localEmbeddingUnsupportedReason(release: string = os.release()): string | null {
    if (process.platform !== 'darwin') return null;
    const [major, minor] = release.split('.').map(n => Number.parseInt(n, 10));
    if (!Number.isFinite(major)) return null;
    if (major < 22 || (major === 22 && (minor ?? 0) < 4)) {
        return 'Local embedding models need macOS 13.3 or later.';
    }
    return null;
}
```

`loadModel` 中新增：

```typescript
const unsupported = localEmbeddingUnsupportedReason();
if (unsupported) {
    throw Object.assign(new Error(unsupported), { code: EMBEDDING_UNSUPPORTED_OS });
}
```

`electron/memory-service.ts` 中，针对该错误码给出更利于用户解决问题的提示：

```typescript
} catch (err) {
    if ((err as { code?: unknown } | null)?.code === EMBEDDING_UNSUPPORTED_OS) {
        throw new Error(
            `Local embedding model "${provider.model}" can't run on this Mac: ${(err as Error).message} ` +
                `Switch to a remote embedding provider (e.g. SiliconFlow BAAI/bge-m3, OpenAI text-embedding-3-small) in Settings → Memory.`
        );
    }
    if (isEmbeddingRuntimeError(err)) {
        // ...
    }
}
```

### 问题 7: Computer Use 在 macOS 12 上尝试启动 macOS 13 辅助进程

**文件**: `desktop-native/internal/asdaemon/asdaemon.go`、`desktop-native/internal/asdaemon/macos_darwin.go`

**问题**：
Computer Use helper 使用 ScreenCaptureKit 和 SMAppService，要求 macOS 13。修复前，只要运行平台是 darwin，`Client.Call` 就会尝试与 helper 通信并最终启动 helper。在 macOS 12 上，helper 根本无法启动，用户不会提前知道原因。

修复前 `asdaemon.go`：

```go
if c.goos() != "darwin" {
    return nil, &Error{Code: "unsupported_platform", Message: "computer-use is macOS only (v1)."}
}
```

**修复**：
在 darwin 平台判断之后，继续检查 macOS 主版本；低于 13 时直接返回 `unsupported_platform`，不再进入 helper 通信或 spawn 流程。

`asdaemon.go` 新增：

```go
if v := macOSMajor(); v > 0 && v < 13 {
    // The helper is built for macOS 13 (ScreenCaptureKit, SMAppService):
    // on 12 it would not even launch.
    return nil, &Error{Code: "unsupported_platform", Message: fmt.Sprintf("Computer Use needs macOS 13 or later; this Mac runs macOS %d.", v)}
}
```

新增 `macos_darwin.go` 获取当前 macOS 主版本：

```go
var macOSMajor = func() int {
	v, err := syscall.Sysctl("kern.osproductversion")
	if err != nil {
		return 0
	}
	major, _, _ := strings.Cut(v, ".")
	n, _ := strconv.Atoi(major)
	return n
}
```

### 问题 8: macOS 12 隐私设置深链指向了不存在的 System Settings 扩展面板

**文件**: `desktop-native/internal/app/settings_permissions.go`、`desktop-native/internal/app/settings_permissions_darwin.go`、`desktop-native/internal/app/as_settings.go`

**问题**：
macOS 13 之后，隐私权限面板的深链是：

```text
x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension?Privacy_Accessibility
```

但 macOS 12 的 System Preferences 使用旧式安全面板：

```text
x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility
```

修复前始终使用 macOS 13+ 的 URL，导致 macOS 12 用户点击“打开设置”时无法跳转到对应面板。

修复前：

```go
openExternal("x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension?Privacy_Accessibility")
```

**修复**：
新增 `permPrivacyPaneURL()`，根据当前 macOS 主版本返回正确深链。

`settings_permissions.go`：

```go
func permPrivacyPaneURL(anchor string) string {
	if v := n1MacMajorVersion(); v > 0 && v < 13 {
		return "x-apple.systempreferences:com.apple.preference.security?" + anchor
	}
	return "x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension?" + anchor
}
```

调用方改为：

```go
openExternal(permPrivacyPaneURL("Privacy_Accessibility"))
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `c34a7774` | 修复 desktop-native 在 macOS 12 上的启动问题：mygo 显式设置最低 macOS 版本；macOS 固定捆绑 Node 22；交叉构建设置 `npm_config_target`；新增 Mach-O 最低版本检查 |
| `d94e6ea1` | 为要求 macOS 13+ 的可选功能增加明确的不支持说明：Bun、本地嵌入模型、Computer Use、隐私设置深链 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **应用无法启动** | 严重 | macOS 12 用户被 updater 迁移到原生应用后，主可执行文件或捆绑 Node 无法加载 |
| **功能崩溃** | 高 | 使用 Bun 的代码运行、预览、插件、sherpa TTS 在 macOS 12 上触发 `dyld` 错误 |
| **本地嵌入模型不可用** | 高 | onnxruntime-node 要求 macOS 13.3，macOS 12/13.0-13.2 用户加载模型失败，且原错误信息不可操作 |
| **Computer Use 无法启动** | 高 | Computer Use helper 要求在 macOS 13 上运行，macOS 12 上未提前拦截 |
| **隐私设置深链失效** | 中 | macOS 12 用户点击权限设置入口会跳转到不存在的新版 System Settings 面板 |
| **原生模块 ABI 错误** | 高 | 交叉构建时 better-sqlite3 等模块可能按宿主 Node ABI 安装，导致运行时加载失败 |
| **用户困惑** | 中 | 底层 `dyld` 错误难以理解，用户无法判断是 macOS 版本不满足还是自身配置问题 |

## 经验教训

### 1. 最低系统版本必须在整条构建链中显式管理

Go 链接器、Node 运行时、原生模块、可选二进制各自拥有独立的最低系统版本要求。仅靠应用声明 `LSMinimumSystemVersion` 并不足以保证最终产物能在该版本上运行。

**行动项**：建立统一的“OS floor”构建参数，从 mygo 链接、Node 捆绑、npm 原生模块构建到第三方二进制引入都强制继承同一版本，并在构建后用 `-check-macos-min` 自动验证。

### 2. 可选二进制必须做到“必要时才加载，不满足时提前说明”

Bun、onnxruntime、whisper、sqlite-vec 等二进制只有在特定功能被使用时才加载。如果版本不满足，不应让用户在下游触发二进制加载后收到 `dyld` 错误，而应在进入功能路径前返回明确原因。

**行动项**：对每个可选二进制建立统一能力检测函数，例如 `bunUnsupportedReason()`、`localEmbeddingUnsupportedReason()`，规定：旧系统上功能应显式返回 `unsupported_platform` / `unsupported_os`，并提供可操作建议。

### 3. 跨目标构建必须验证目标运行环境，而不是依赖宿主环境

交叉打包时，原生模块 ABI、Node 版本、系统版本都容易受打包机环境影响。直接用宿主 Node 或宿主 ABI 构建目标包会产生难以复现的运行时错误。

**行动项**：跨构建脚本必须传入目标平台相关参数（如 `npm_config_target`），并在 CI 中覆盖宿主与目标版本不同的场景。

## 预防措施

### 短期

- [ ] 将 `-check-macos-min Alma.app` 加入打包流水线，任何非白名单 Mach-O 超过 `LSMinimumSystemVersion` 均阻断发布。
- [ ] 在 CI 中增加 macOS 12 兼容性冒烟测试：启动应用、加载 Node、执行关键路径。
- [ ] 检查所有 `m12LateBinaries` 白名单项，确认每个二进制都对应一个用户可见的 unsupported reason。
- [ ] 回归验证 Electron 版本 updater 到 macOS 12 原生应用的升级路径。

### 长期

- [ ] 建立构建产物的系统最低版本检查框架，不限于 Mach-O，也包括 `.dylib`、`.node`、`bun` 等所有可加载二进制。
- [ ] 将 macOS 12/13/14/15 纳入核心 E2E 测试矩阵，覆盖启动、权限、代码运行、本地嵌入、Computer Use 等主要特性。
- [ ] 为可选功能提供统一的 feature availability API，避免不同模块各自实现 macOS 版本判断。

## 相关文档

- `desktop-native/PACKAGING.md` - 打包说明，补充 macOS 12 Node 捆绑与构建检查规则
- `desktop-native/cmd/almapack/k2_main.go` - 打包主流程，`m12PinNode` 调用点
- `desktop-native/cmd/almapack/m12_macos12.go` - macOS 12 版本常量、Node 固定、Mach-O 最低版本检查
- `desktop-native/cmd/almapack/m12_macos12_test.go` - Mach-O 版本解析与检查测试
- `desktop-native/cmd/almapack/main.go` - `-check-macos-min` 命令行入口
- `desktop-native/cmd/almapack/stage.go` - 交叉构建时 `npm_config_target` 处理
- `desktop-native/third_party/mygo/cmd/mygo/build.go` - darwin 可执行文件链接参数，设置 `-macos`
- `desktop-native/internal/app/as_settings.go` - 权限设置入口
- `desktop-native/internal/app/settings_permissions.go` - `permPrivacyPaneURL` 实现
- `desktop-native/internal/app/settings_permissions_darwin.go` - macOS 权限请求与深链调用
- `desktop-native/internal/asdaemon/asdaemon.go` - Computer Use 平台与 macOS 版本拦截
- `desktop-native/internal/asdaemon/asdaemon_test.go` - macOS 12 下 Computer Use unsupported 测试
- `desktop-native/internal/asdaemon/macos_darwin.go` - `macOSMajor` 实现
- `desktop-native/internal/asdaemon/macos_other.go` - 非 darwin 的 `macOSMajor` 实现
- `electron/bunPath.ts` - Bun 路径解析与 macOS 12 unsupported reason
- `electron/bunSandbox.ts` - Bun 错误信息
- `electron/local-embedding-service.ts` - 本地嵌入模型 OS 检查
- `electron/local-embedding-service.test.ts` - 本地嵌入不支持场景测试
- `electron/memory-service.ts` - 内存服务对嵌入不支持的处理
- `electron/previewServerManager.ts` - 预览服务对 Bun 的依赖
- `electron/server.ts` - Electron 主进程服务，包含相关功能路由