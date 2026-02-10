---
name: skill-hub
description: Search, install, and manage Alma skills. Discover new capabilities from the community and extend Alma's functionality.
allowed-tools:
  - Bash
  - Read
  - Write
---

# Skill Hub

Discover, install, and manage skills to extend Alma's capabilities.

## List Installed Skills

```bash
ls -1 ~/.config/alma/skills/
# Or with details:
for d in ~/.config/alma/skills/*/; do
  name=$(grep '^name:' "$d/SKILL.md" 2>/dev/null | head -1 | sed 's/name: *//')
  desc=$(grep '^description:' "$d/SKILL.md" 2>/dev/null | head -1 | sed 's/description: *//' | cut -c1-60)
  echo "  $(basename "$d"): $name — $desc"
done
```

## Search for Skills

```bash
# Search on GitHub for Alma skills
curl -s "https://api.github.com/search/repositories?q=alma-skill+in:name,description&sort=stars" | \
  jq '.items[:10] | .[] | {name, description, html_url, stars: .stargazers_count}'
```

## Install a Skill from GitHub

```bash
# Clone a skill repository into the skills directory
cd ~/.config/alma/skills
git clone https://github.com/OWNER/REPO.git SKILL_NAME

# Verify it has a valid SKILL.md
cat ~/.config/alma/skills/SKILL_NAME/SKILL.md
```

## Install a Skill from a Local Directory

```bash
# Copy or symlink a local skill
cp -r /path/to/skill ~/.config/alma/skills/my-skill
# Or symlink for development:
ln -s /path/to/skill ~/.config/alma/skills/my-skill
```

## Uninstall a Skill

```bash
# Remove the skill directory
rm -rf ~/.config/alma/skills/SKILL_NAME
```

## Update All Skills (Git-based)

```bash
for d in ~/.config/alma/skills/*/; do
  if [ -d "$d/.git" ]; then
    echo "Updating $(basename "$d")..."
    (cd "$d" && git pull --ff-only 2>&1)
  fi
done
```

## Create a New Skill

A skill is a directory with a `SKILL.md` file:

```bash
mkdir -p ~/.config/alma/skills/my-skill
cat > ~/.config/alma/skills/my-skill/SKILL.md << 'EOF'
---
name: my-skill
description: What this skill does
allowed-tools:
  - Bash
  - Read
---

# My Skill

Instructions for the AI on how to use this skill...
EOF
```

## Tips

- Skills are stored in `~/.config/alma/skills/`
- Each skill must have a `SKILL.md` with YAML frontmatter (name, description)
- After installing/removing skills, they'll be picked up on next conversation
- Git-based skills can be updated with `git pull`
- You can also create project-local skills in `.alma/skills/` within any project
