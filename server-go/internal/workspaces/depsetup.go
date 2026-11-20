package workspaces

// worktrunkService.runDependencySetup as an auto worktree runs it: in the
// background, its result only logged on failure to start (Node's caller
// keeps nothing but a .catch).

import (
	"bytes"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// depProjectType is worktrunkService.detectProjectType's type ("" for
// null).
func depProjectType(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	has := map[string]bool{}
	for _, e := range entries {
		has[e.Name()] = true
	}
	switch {
	case has["bun.lockb"] || has["bun.lock"]:
		return "bun"
	case has["pnpm-lock.yaml"]:
		return "pnpm"
	case has["yarn.lock"]:
		return "yarn"
	case has["package-lock.json"], has["package.json"]:
		return "npm"
	}
	if has["poetry.lock"] || has["pyproject.toml"] {
		if has["pyproject.toml"] {
			b, err := os.ReadFile(filepath.Join(dir, "pyproject.toml"))
			if err != nil {
				return "" // Node's catch: null
			}
			if strings.Contains(string(b), "[tool.poetry]") {
				return "poetry"
			}
		}
	}
	switch {
	case has["requirements.txt"], has["Pipfile"]:
		return "pip"
	case has["Cargo.toml"]:
		return "cargo"
	case has["go.mod"]:
		return "go"
	}
	return ""
}

// installCommand is worktrunkService.getInstallCommand.
func installCommand(typ string) []string {
	switch typ {
	case "npm", "yarn", "pnpm", "bun", "poetry":
		return []string{typ, "install"}
	case "pip":
		return []string{"pip", "install", "-r", "requirements.txt"}
	case "cargo":
		return []string{"cargo", "build"}
	case "go":
		return []string{"go", "mod", "download"}
	}
	return nil
}

// runDependencySetup starts the project's install in dir and returns; the
// install runs on in the background.
func runDependencySetup(dir string) {
	args := installCommand(depProjectType(dir))
	if args == nil {
		return
	}
	go func() {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = dir
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Run(); err != nil {
			log.Printf("[AutoWorktree] dependency setup (%s) in %s: %v", strings.Join(args, " "), dir, err)
		}
	}()
}
