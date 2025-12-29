# Skills

Skills extend Alma's AI behavior with custom knowledge, prompts, and workflows.

## What are Skills?

Skills are markdown files that:
- Provide specialized knowledge to the AI
- Define custom slash commands
- Enable project-specific workflows
- Share expertise across conversations

## Skill Locations

Alma loads skills from multiple locations:

### Personal Skills
`~/.alma/skills/`

Your personal skills, available in all conversations.

### Project Skills
`<workspace>/.alma/skills/`

Project-specific skills, loaded when that workspace is active.

### Official Skills
Built-in skills from Claude Code and the Alma team.

### Marketplace Skills
Additional skills from the community.

## Creating Skills

Create a markdown file in a skills directory:

```markdown
---
name: code-reviewer
description: Expert code review assistant
triggers:
  - /review
  - /code-review
---

# Code Review Skill

You are an expert code reviewer. When reviewing code:

1. Check for bugs and errors
2. Assess performance implications
3. Suggest improvements
4. Follow language-specific best practices

## Response Format

- Start with a summary
- List issues by severity
- Provide specific suggestions
- Include code examples
```

## Skill Metadata

### Required Fields
- **name**: Unique identifier
- **description**: Brief description

### Optional Fields
- **triggers**: Slash commands that activate the skill
- **model**: Specific model to use
- **tools**: Tools to enable
- **enabled**: Whether the skill is active

## Using Skills

### Automatic Activation
Skills activate based on context and conversation content.

### Slash Commands
Use configured triggers:
```
/review src/app.ts
/code-review
```

### Explicit Reference
Mention the skill name in your message.

## Skill Management

### Viewing Skills
1. Go to **Settings** → **Skills**
2. Browse available skills
3. Filter by location

### Enabling/Disabling
Toggle skills on or off without deleting them.

### Editing Skills
1. Click a skill
2. Edit the content
3. Changes save automatically

### Refreshing
Click **Refresh** to reload skills from disk.

## Skill Examples

### Writing Assistant
```markdown
---
name: writer
description: Professional writing assistant
triggers:
  - /write
  - /edit
---

# Writing Assistant

Help with:
- Blog posts and articles
- Technical documentation
- Marketing copy
- Email drafts

Follow these principles:
- Clear and concise
- Active voice
- Appropriate tone
- Proper grammar
```

### Git Workflow
```markdown
---
name: git-helper
description: Git workflow assistant
triggers:
  - /git
  - /commit
---

# Git Workflow

Help with git operations:
- Commit message formatting
- Branch management
- Merge conflict resolution
- Rebase workflows

Use conventional commits format.
```

### Project Context
```markdown
---
name: project-context
description: Project-specific knowledge
---

# Project: MyApp

## Architecture
- React frontend
- Node.js backend
- PostgreSQL database

## Conventions
- TypeScript strict mode
- ESLint + Prettier
- Jest for testing

## Common Tasks
- Start dev: npm run dev
- Test: npm test
- Build: npm run build
```

## Best Practices

### Keep Skills Focused
Each skill should have a clear, single purpose.

### Use Clear Triggers
Choose intuitive slash commands that are easy to remember.

### Include Examples
Provide examples of expected input and output.

### Version Control
Store skills in git for versioning and sharing.

## Troubleshooting

### "Skill Not Loading"
- Check file location and extension (.md)
- Verify YAML frontmatter syntax
- Click Refresh to reload

### "Trigger Not Working"
- Check trigger format (include /)
- Ensure skill is enabled
- Verify no conflicts with built-in commands

### "Skill Not Activating"
- Make sure the skill is enabled
- Check if context matches skill description
- Try using an explicit trigger
