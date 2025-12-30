# 设置概览

Alma 通过设置面板提供广泛的自定义选项。

## 访问设置

- 按 `Cmd+,` (macOS) 或 `Ctrl+,` (Windows)
- 点击侧边栏的**齿轮图标**

## 设置分类

| 分类 | 描述 |
|------|------|
| [通用](/zh/settings/general) | 工具模型、语言、启动、窗口行为 |
| [提供商](/zh/settings/providers) | AI 提供商配置和 API 密钥 |
| [聊天](/zh/settings/chat) | 响应参数、流式传输、工具、音效 |
| [提示词](/zh/settings/prompts) | 对话的系统提示词 |
| [记忆](/zh/settings/memory) | 记忆系统和检索设置 |
| [MCP](/zh/settings/mcp) | Model Context Protocol 服务器 |
| [技能](/zh/settings/skills) | 技能配置 |
| [工作区](/zh/settings/workspace) | 工作区管理 |
| [Whisper](/zh/settings/whisper) | 语音转文字设置 |
| [网页搜索](/zh/settings/websearch) | 搜索引擎配置 |
| [界面](/zh/settings/ui) | 外观、字体、布局、编辑器设置 |
| [主题](/zh/settings/themes) | 颜色主题（深色/浅色模式） |
| [网络](/zh/settings/network) | 代理和连接设置 |
| [快捷键](/zh/settings/keybindings) | 键盘快捷键 |
| [关于](/zh/settings/about) | 版本信息和更新 |

## 快捷设置

部分设置可以直接从聊天界面访问：

- **模型选择**：点击聊天标题中的模型名称
- **工具**：点击输入区域的工具图标
- **扩展思考**：点击大脑图标切换扩展思考
- **工作区**：点击文件夹图标选择工作区

## 设置存储

设置存储在本地：
- macOS: `~/Library/Application Support/alma/`
- Windows: `%APPDATA%/alma/`
- Linux: `~/.config/alma/`

## 重置设置

重置为默认值：
1. 打开设置
2. 点击侧边栏的**重置设置**
3. 确认重置

::: warning
这会重置所有设置，但会保留您的数据（对话、提供商、记忆）。
:::

## 导入/导出设置

您可以将设置导出为 JSON 文件用于备份或分享：
1. 打开设置
2. 点击侧边栏的**导出设置**
3. 保存 JSON 文件

导入设置：
1. 打开设置
2. 点击侧边栏的**导入设置**
3. 选择之前导出的 JSON 文件

## 键盘快捷键

在**设置** → **快捷键**中自定义键盘快捷键。

| 操作 | 默认值 (macOS) | 默认值 (Windows) |
|------|----------------|------------------|
| 新建聊天 | `Cmd+N` | `Ctrl+N` |
| 设置 | `Cmd+,` | `Ctrl+,` |
| 切换侧边栏 | `Cmd+B` | `Ctrl+B` |
| 搜索对话 | `Cmd+F` | `Ctrl+F` |
| 快捷聊天 | `Cmd+Shift+Space` | `Ctrl+Shift+Space` |
| 切换 Whisper | `Cmd+Shift+V` | `Ctrl+Shift+V` |
