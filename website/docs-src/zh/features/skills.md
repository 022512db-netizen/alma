# Skills

通过自定义 Skills 扩展 AI 行为。

## 什么是 Skills？

Skills 是自定义的 AI 能力扩展，可以：

- 定义专业知识领域
- 创建自定义工作流
- 添加项目特定行为

## 创建 Skill

### Skill 结构
```yaml
name: my-skill
description: 我的自定义 Skill
prompt: |
  你是一个专门处理 {{topic}} 的助手。

  遵循这些规则：
  1. 保持简洁
  2. 使用代码示例
  3. 解释原因
```

### 存放位置
Skills 存放在：
- 用户级别：`~/.alma/skills/`
- 项目级别：`.alma/skills/`

## 使用 Skills

### 自动加载
放在正确目录的 Skills 会自动加载。

### 手动激活
在对话中提及 Skill 名称来激活：
```
使用 my-skill 帮我解决这个问题
```

### 斜杠命令
某些 Skills 可以通过斜杠命令触发：
```
/my-skill
```

## Skill 配置

### 基本字段
- `name`：唯一标识符
- `description`：功能描述
- `prompt`：系统提示词

### 高级选项
- `tools`：启用的工具列表
- `model`：指定模型
- `triggers`：触发条件

## 示例

### 代码风格 Skill
```yaml
name: code-style
description: 强制执行代码风格规范
prompt: |
  在回复代码时遵循这些规范：
  - 使用 TypeScript
  - 优先函数式编程
  - 添加详细注释
```

### 文档写作 Skill
```yaml
name: docs-writer
description: 技术文档写作助手
prompt: |
  你是技术文档专家。

  写作时注意：
  - 结构清晰
  - 示例丰富
  - 易于理解
```

## 最佳实践

1. **保持专注**：每个 Skill 专注一个领域
2. **清晰说明**：写好描述让 AI 理解何时使用
3. **测试验证**：在不同场景下测试 Skill
4. **版本管理**：用 Git 管理 Skills 文件
