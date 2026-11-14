// Code generated from electron/gitService.ts (DEFAULT_GITIGNORE); keep in sync.

package workspaces

const defaultGitignore = `# Alma
.alma-attachments/
.alma-snapshots/

# Dependencies
node_modules/
.pnpm-store/
.yarn/

# Build outputs
dist/
build/
out/
.next/
.nuxt/
.output/
.svelte-kit/
.vite/
.turbo/

# IDE and editors
.idea/
.vscode/
*.swp
*.swo
*~

# OS files
.DS_Store
Thumbs.db

# Environment files
.env
.env.local
.env.*.local

# Logs
*.log
npm-debug.log*
yarn-debug.log*
yarn-error.log*
pnpm-debug.log*

# Cache
.cache/
.parcel-cache/
.eslintcache
.prettiercache

# Test coverage
coverage/

# Python
__pycache__/
*.py[cod]
.venv/
venv/
*.egg-info/
.pytest_cache/
.mypy_cache/
.ruff_cache/

# Rust / Java build
target/

# Temporary files
tmp/
temp/
*.tmp
`
