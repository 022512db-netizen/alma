# GeminiDock 集成

把本机 Gemini.app 的任务模式接进 Alma，既可当主聊天模型，也可当原生 Task 子代理。基于 [hejingzhouai/geminidock](https://github.com/hejingzhouai/geminidock)（MIT）的 macOS 辅助功能助手，不使用 Gemini API，花的是 Gemini App 账号自己的额度。

这套代码运行在 Alma 之外，以本地 ACP 供应商的形式注册，不需要重新编译 Alma。

## 组成

| 文件 | 作用 |
| --- | --- |
| `geminidock_acp.py` | stdio ACP 代理。处理会话、选模、取消、流式片段，过滤 Alma 的系统提示、记忆和自动摘要，只把本轮请求交给 Gemini。 |
| `dock_backend.py` | 驱动 Gemini.app：后台租用专用会话、投递任务、读取 `result.md`。 |
| `dock_models.py` | 在 Gemini 空闲时轮换模型选择器，发现可用模型并恢复原选择。 |
| `dock_tools.py` | Gemini 通过任务目录里的 `tool-N.json` / `reply-N.json` 申请 Alma 工具。 |
| `alma_tool_client.py` | 执行工具：本机 Alma 内置工具、本轮 ACP 会话的 MCP 代理，以及白名单内的直连 stdio MCP。 |
| `register_geminidock.py` | 在 Alma 注册供应商 `geminidock-local`、发现的模型和对应的 Task 专家。 |
| `geminidock-upstream.patch` | 对上游固定版本 `e0f7c71` 的 `ax_helper.swift` 补丁：后台静默投递、会话探测、模型轮换。 |

## 安装

需要 Apple Silicon、macOS 15 以上、`/Applications/Gemini.app`（已登录并开通任务模式）和 Xcode 命令行工具。

```sh
integrations/geminidock/install.sh            # 默认装到 /Applications/myalma
integrations/geminidock/install.sh ~/geminidock
```

脚本会复制适配器、克隆上游并检出固定版本、应用补丁、本机编译 `gemini-ax-helper`，再创建独立工作区 `Gemini工作区`。目标目录里已有不认识的改动时会停止，不会覆盖。

然后手动完成：

1. **系统授权**。在「隐私与安全性 → 辅助功能」（新版系统叫「设备控制和数据访问」）中允许 Alma。系统把权限算在 Alma 上。自编译的 Alma 换了签名后，旧授权会失效，需要用 `tccutil reset Accessibility <bundle id>` 清掉旧记录再重新允许。
2. **关联目录**。Gemini.app → 设置 → 任务 → 关联的文件夹，只添加要用的目录，比如 `<安装目录>/Gemini工作区`。不要关联主目录或安装目录本身。
3. **准备会话池**。正常派发只使用登记过的专用会话，从不新建窗口。准备时可以用上游脚本，这一步会打开菜单并消耗额度：

   ```sh
   cd <安装目录>/GeminiDock
   ./gemini-app-run prepare-pool --dir <安装目录>/Gemini工作区 --count 3
   ./gemini-ax-helper check        # 记下 active_user_alias
   ```

   把 `/tmp/gemini-app-run-state/conv_pool.json` 里的会话 ID 按 `geminidock-pool.example.json` 的格式写入 `<安装目录>/.geminidock-pool.json`。`account`、`mount`、`project` 必须精确匹配，不要放个人聊天。
4. **注册到 Alma**。Gemini 保持在后台、空闲且没有草稿时运行：

   ```sh
   cd <安装目录> && /usr/bin/python3 -B register_geminidock.py
   ```

   脚本不会改默认模型和已有专家。新增模型后再跑一次即可。

## 使用

- **主聊天**：`⌘⇧M` 搜索 `Gemini App`，选默认项或具体模型。在 Alma 里选择安装目录作为项目时，实际工作目录是 `Gemini工作区`。
- **子代理**：专家 ID 为 `gemini-app`、`gemini-app-<模型名>`。不同模型选对应的专家。
- **自检**：发送 `GeminiDock 自检`，只在本机检查权限、关联目录、会话槽位、当前模型和可用工具，不向 Google 发消息。
- **落文件**：要求产出代码或文档时，Gemini 会直接在项目目录里写文件，并在回答里列出路径。

## 工具

Gemini 可按需申请工具，返回结果会交给 Google Gemini。

- **内置工具**：`Read`、`Write`、`Edit`、`Glob`、`Grep`、`Bash`、`Skill`、`Task`。文件工具限制在项目目录内。手选了工具的聊天只开放已选项。`Task` 只能委派给绑定了其他模型的专家，Gemini 子代理不能再委派。
- **MCP**：本轮 ACP 会话带来的 MCP 工具，以及供应商 `acpMcpServerIds` 勾选、且在白名单（默认 `workpc`，环境变量 `GEMINIDOCK_DIRECT_MCP_SERVERS` 可改）里的直连 stdio MCP。启动命令从本机 Alma `/api/mcp-servers/<id>` 读取。
- **远程遥控目录**：项目里有 `.agy-remote-target.json` 且未在 Gemini 关联时，借用 `Gemini工作区` 的槽位，提示 Gemini 通过 `workpc_*` 操作远端。
- **审批**：跟随 Alma 自己的工具审批设置。开着全局自动批准就直接执行，关掉后由 Alma 弹原生确认。
- **关闭**：把供应商 ACP 环境变量 `GEMINIDOCK_ALMA_TOOLS` 设为 `0`。

## 限制

- 慢：Gemini 任务模式每一步要二三十秒，调一次工具多两步。适合后台子代理，主聊天要流畅建议用 API 通道的 Gemini。
- 没有真正的流式输出和思考过程，结果按 `result.md` 的写入进度显示。
- 不支持图片和附件。
- 依赖 Gemini.app 的界面结构，客户端更新后可能失效。
- 会话池里的 Gemini 会话会保留历史。不同项目共用槽位时，历史会混在同一批会话里。
- 远端仓库的提交、推送等限制只靠提示词约束，没有程序拦截。

## 维护

```sh
cd integrations/geminidock && /usr/bin/python3 -B -m unittest discover
```

测试全部离线，不调用 Gemini。升级上游前先保存本地差异，重新生成 `geminidock-upstream.patch`。重新编译助手后，macOS 可能要求重新授权。
