package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// HookEvent represents the JSON input from Claude Code
type HookEvent struct {
	HookEventName string                 `json:"hook_event_name"`
	ToolName      string                 `json:"tool_name"`
	ToolInput     map[string]interface{} `json:"tool_input"`
	CWD           string                 `json:"cwd"`
}

// ProjectConfig represents .claude-hooks.json configuration
type ProjectConfig struct {
	Lint      string `json:"lint"`      // Custom lint command (e.g., "pnpm turbo lint")
	Test      string `json:"test"`      // Custom test command
	Typecheck string `json:"typecheck"` // Custom typecheck command
}

// ProjectType represents detected project languages
type ProjectType struct {
	Languages []string
}

// ErrorCollector tracks linting errors
type ErrorCollector struct {
	errors []string
}

func (ec *ErrorCollector) Add(msg string) {
	ec.errors = append(ec.errors, msg)
	fmt.Fprintf(os.Stderr, "❌ %s\n", msg)
}

func (ec *ErrorCollector) Count() int {
	return len(ec.errors)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	// Read JSON from stdin
	event, err := parseHookEvent(os.Stdin)
	if err != nil {
		return fmt.Errorf("failed to parse hook event: %w", err)
	}

	// Only process PostToolUse events for Edit/Write/MultiEdit tools
	if !shouldProcess(event) {
		return nil
	}

	// Get the file path that was edited
	filePath, ok := event.ToolInput["file_path"].(string)
	if !ok || filePath == "" {
		return nil
	}

	// Change to the directory containing the edited file
	fileDir := filepath.Dir(filePath)
	if err := os.Chdir(fileDir); err != nil {
		return fmt.Errorf("failed to change directory: %w", err)
	}

	// Find project root first (needed for config and ignore patterns)
	projectRoot, _ := findProjectRoot()

	// Load ignore patterns
	ignorePatterns, err := loadIgnorePatterns()
	if err != nil {
		return fmt.Errorf("failed to load ignore patterns: %w", err)
	}

	// Check if file should be skipped
	if shouldSkipFile(filePath, ignorePatterns) {
		return nil
	}

	// Collect errors
	errorCollector := &ErrorCollector{}

	// Check for project-level config first (.claude-hooks.json)
	if projectRoot != "" {
		config, err := loadProjectConfig(projectRoot)
		if err == nil && config.Lint != "" {
			// Change to project root to run the command
			if err := os.Chdir(projectRoot); err != nil {
				return fmt.Errorf("failed to change to project root: %w", err)
			}
			runCustomCommand(config.Lint, errorCollector)
			return exitWithResult(errorCollector)
		}
	}

	// Detect project type
	projectType := detectProjectType()
	if len(projectType.Languages) == 0 {
		// No recognized project type, exit silently
		return nil
	}

	// Try project commands (make lint or scripts/lint.sh)
	if tryProjectCommand(filePath, ignorePatterns, errorCollector) {
		// Project command handled linting
		return exitWithResult(errorCollector)
	}

	// Fall back to language-specific linters
	for _, lang := range projectType.Languages {
		runLanguageLinter(lang, ignorePatterns, errorCollector)
	}

	return exitWithResult(errorCollector)
}

func parseHookEvent(r io.Reader) (*HookEvent, error) {
	var event HookEvent
	decoder := json.NewDecoder(r)
	if err := decoder.Decode(&event); err != nil {
		return nil, err
	}
	return &event, nil
}

func shouldProcess(event *HookEvent) bool {
	if event.HookEventName != "PostToolUse" {
		return false
	}
	validTools := map[string]bool{
		"Edit":      true,
		"Write":     true,
		"MultiEdit": true,
	}
	return validTools[event.ToolName]
}

func detectProjectType() *ProjectType {
	pt := &ProjectType{Languages: []string{}}

	// Go project
	if fileExists("go.mod") || fileExists("go.sum") || hasFilesWithExtension(".go", 3) {
		pt.Languages = append(pt.Languages, "go")
	}

	// Python project
	if fileExists("pyproject.toml") || fileExists("setup.py") || fileExists("requirements.txt") || hasFilesWithExtension(".py", 3) {
		pt.Languages = append(pt.Languages, "python")
	}

	// JavaScript/TypeScript project
	if fileExists("package.json") || fileExists("tsconfig.json") || hasFilesWithExtensions([]string{".js", ".ts", ".jsx", ".tsx"}, 3) {
		pt.Languages = append(pt.Languages, "javascript")
	}

	// Rust project
	if fileExists("Cargo.toml") || hasFilesWithExtension(".rs", 3) {
		pt.Languages = append(pt.Languages, "rust")
	}

	// Shell scripts
	if hasFilesWithExtensions([]string{".sh", ".bash"}, 3) {
		pt.Languages = append(pt.Languages, "shell")
	}

	return pt
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func hasFilesWithExtension(ext string, maxDepth int) bool {
	found := false
	_ = filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if found {
			return filepath.SkipAll
		}
		if info.IsDir() {
			depth := strings.Count(path, string(os.PathSeparator))
			if depth > maxDepth {
				return filepath.SkipDir
			}
		}
		if !info.IsDir() && filepath.Ext(path) == ext {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func hasFilesWithExtensions(exts []string, maxDepth int) bool {
	for _, ext := range exts {
		if hasFilesWithExtension(ext, maxDepth) {
			return true
		}
	}
	return false
}

func loadIgnorePatterns() ([]string, error) {
	patterns := []string{}

	// Find project root
	root, err := findProjectRoot()
	if err != nil {
		// No project root found, return empty patterns
		return patterns, nil
	}

	ignorePath := filepath.Join(root, ".claude-hooks-ignore")
	file, err := os.Open(ignorePath)
	if err != nil {
		// No ignore file, return empty patterns
		return patterns, nil
	}
	defer func() {
		_ = file.Close()
	}()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		// Skip comments and empty lines
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}

	return patterns, scanner.Err()
}

func loadProjectConfig(projectRoot string) (*ProjectConfig, error) {
	configPath := filepath.Join(projectRoot, ".claude-hooks.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}

	var config ProjectConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}

	return &config, nil
}

func runCustomCommand(command string, ec *ErrorCollector) {
	// Parse the command string into parts
	parts := parseCommand(command)
	if len(parts) == 0 {
		return
	}

	cmd := exec.Command(parts[0], parts[1:]...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		ec.Add(fmt.Sprintf("lint command failed: %s", command))
		if len(output) > 0 {
			fmt.Fprint(os.Stderr, string(output))
		}
	}
}

func parseCommand(command string) []string {
	// Simple command parsing - splits on spaces but respects quotes
	var parts []string
	var current strings.Builder
	inQuote := false
	quoteChar := rune(0)

	for _, r := range command {
		switch {
		case r == '"' || r == '\'':
			if !inQuote {
				inQuote = true
				quoteChar = r
			} else if r == quoteChar {
				inQuote = false
				quoteChar = 0
			} else {
				current.WriteRune(r)
			}
		case r == ' ' && !inQuote:
			if current.Len() > 0 {
				parts = append(parts, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}

	if current.Len() > 0 {
		parts = append(parts, current.String())
	}

	return parts
}

func findProjectRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		// Check for project markers
		markers := []string{".git", "go.mod", "package.json", "Cargo.toml", "setup.py", "pyproject.toml"}
		for _, marker := range markers {
			path := filepath.Join(dir, marker)
			if fileExists(path) {
				return dir, nil
			}
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			// Reached root directory
			return "", fmt.Errorf("project root not found")
		}
		dir = parent
	}
}

func shouldSkipFile(filePath string, patterns []string) bool {
	// Get basename for matching
	basename := filepath.Base(filePath)

	for _, pattern := range patterns {
		// Directory pattern (ends with /**)
		if strings.HasSuffix(pattern, "/**") {
			dirPattern := strings.TrimSuffix(pattern, "/**")
			if strings.HasPrefix(filePath, dirPattern+"/") {
				return true
			}
		}

		// Glob pattern
		if strings.ContainsAny(pattern, "*?") {
			matched, _ := filepath.Match(pattern, filePath)
			if matched {
				return true
			}
			matched, _ = filepath.Match(pattern, basename)
			if matched {
				return true
			}
		}

		// Exact match
		if filePath == pattern || basename == pattern {
			return true
		}
	}

	return false
}

func tryProjectCommand(filePath string, ignorePatterns []string, ec *ErrorCollector) bool {
	// Try make lint
	if fileExists("Makefile") {
		if commandExists("make") && makeTargetExists("lint") {
			output, err := exec.Command("make", "lint").CombinedOutput()
			if err != nil {
				ec.Add("make lint found issues")
				if len(output) > 0 {
					fmt.Fprint(os.Stderr, string(output))
				}
			}
			return true
		}
	}

	// Try scripts/lint.sh
	if fileExists("scripts/lint.sh") || fileExists("scripts/lint") {
		scriptPath := "scripts/lint.sh"
		if !fileExists(scriptPath) {
			scriptPath = "scripts/lint"
		}
		output, err := exec.Command(scriptPath, filePath).CombinedOutput()
		if err != nil {
			ec.Add("scripts/lint found issues")
			if len(output) > 0 {
				fmt.Fprint(os.Stderr, string(output))
			}
		}
		return true
	}

	return false
}

func makeTargetExists(target string) bool {
	cmd := exec.Command("make", "-n", target)
	cmd.Stdout = nil
	cmd.Stderr = nil
	err := cmd.Run()
	return err == nil
}

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func runLanguageLinter(lang string, ignorePatterns []string, ec *ErrorCollector) {
	switch lang {
	case "go":
		lintGo(ignorePatterns, ec)
	case "python":
		lintPython(ignorePatterns, ec)
	case "javascript":
		lintJavaScript(ignorePatterns, ec)
	case "rust":
		lintRust(ignorePatterns, ec)
	case "shell":
		lintShell(ignorePatterns, ec)
	}
}

func lintGo(ignorePatterns []string, ec *ErrorCollector) {
	// Find Go files
	files := findFiles([]string{".go"}, ignorePatterns)
	if len(files) == 0 {
		return
	}

	// Run gofmt
	if commandExists("gofmt") {
		for _, file := range files {
			output, err := exec.Command("gofmt", "-l", file).CombinedOutput()
			if err == nil && len(output) > 0 {
				// File needs formatting
				_ = exec.Command("gofmt", "-w", file).Run()
			}
		}
	}

	// Run golangci-lint if available
	if commandExists("golangci-lint") {
		output, err := exec.Command("golangci-lint", "run").CombinedOutput()
		if err != nil {
			ec.Add("golangci-lint found issues")
			if len(output) > 0 {
				fmt.Fprint(os.Stderr, string(output))
			}
		}
	}
}

func lintPython(ignorePatterns []string, ec *ErrorCollector) {
	files := findFiles([]string{".py"}, ignorePatterns)
	if len(files) == 0 {
		return
	}

	// Run black for formatting
	if commandExists("black") {
		args := append([]string{"--check"}, files...)
		_, err := exec.Command("black", args...).CombinedOutput()
		if err != nil {
			// Apply formatting
			args = files
			_ = exec.Command("black", args...).Run()
		}
	}

	// Run ruff or flake8
	if commandExists("ruff") {
		args := append([]string{"check", "--fix"}, files...)
		output, err := exec.Command("ruff", args...).CombinedOutput()
		if err != nil {
			ec.Add("ruff found issues")
			if len(output) > 0 {
				fmt.Fprint(os.Stderr, string(output))
			}
		}
	} else if commandExists("flake8") {
		output, err := exec.Command("flake8", files...).CombinedOutput()
		if err != nil {
			ec.Add("flake8 found issues")
			if len(output) > 0 {
				fmt.Fprint(os.Stderr, string(output))
			}
		}
	}
}

func lintJavaScript(ignorePatterns []string, ec *ErrorCollector) {
	files := findFiles([]string{".js", ".ts", ".jsx", ".tsx"}, ignorePatterns)
	if len(files) == 0 {
		return
	}

	// Run npm lint if package.json has eslint
	if fileExists("package.json") {
		data, err := os.ReadFile("package.json")
		if err == nil && strings.Contains(string(data), "eslint") {
			if commandExists("npm") {
				output, err := exec.Command("npm", "run", "lint", "--if-present").CombinedOutput()
				if err != nil {
					ec.Add("eslint found issues")
					if len(output) > 0 {
						fmt.Fprint(os.Stderr, string(output))
					}
				}
			}
		}
	}

	// Run prettier if config exists
	prettierConfigs := []string{".prettierrc", "prettier.config.js", ".prettierrc.json"}
	hasPrettier := false
	for _, config := range prettierConfigs {
		if fileExists(config) {
			hasPrettier = true
			break
		}
	}

	if hasPrettier {
		if commandExists("prettier") {
			args := append([]string{"--check"}, files...)
			_, err := exec.Command("prettier", args...).CombinedOutput()
			if err != nil {
				// Apply formatting
				args = append([]string{"--write"}, files...)
				_ = exec.Command("prettier", args...).Run()
			}
		}
	}
}

func lintRust(ignorePatterns []string, ec *ErrorCollector) {
	files := findFiles([]string{".rs"}, ignorePatterns)
	if len(files) == 0 {
		return
	}

	if !commandExists("cargo") {
		return
	}

	// Run cargo fmt
	_, err := exec.Command("cargo", "fmt", "--", "--check").CombinedOutput()
	if err != nil {
		// Apply formatting
		_ = exec.Command("cargo", "fmt").Run()
	}

	// Run cargo clippy
	output, err := exec.Command("cargo", "clippy", "--quiet", "--", "-D", "warnings").CombinedOutput()
	if err != nil {
		ec.Add("clippy found issues")
		if len(output) > 0 {
			fmt.Fprint(os.Stderr, string(output))
		}
	}
}

func lintShell(ignorePatterns []string, ec *ErrorCollector) {
	files := findFiles([]string{".sh", ".bash"}, ignorePatterns)
	if len(files) == 0 {
		return
	}

	// Run shellcheck
	if commandExists("shellcheck") {
		for _, file := range files {
			output, err := exec.Command("shellcheck", "-x", file).CombinedOutput()
			if err != nil {
				ec.Add(fmt.Sprintf("shellcheck violations in %s", file))
				if len(output) > 0 {
					fmt.Fprint(os.Stderr, string(output))
				}
			}
		}
	}
}

func findFiles(extensions []string, ignorePatterns []string) []string {
	files := []string{}

	extMap := make(map[string]bool)
	for _, ext := range extensions {
		extMap[ext] = true
	}

	_ = filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}

		// Skip hidden directories and common ignore patterns
		if info.IsDir() {
			base := filepath.Base(path)
			if base == ".git" || base == "node_modules" || base == "venv" || base == ".venv" || base == "target" || base == "dist" || base == "build" {
				return filepath.SkipDir
			}
		}

		if !info.IsDir() && extMap[filepath.Ext(path)] {
			if !shouldSkipFile(path, ignorePatterns) {
				files = append(files, path)
			}
		}

		return nil
	})

	return files
}

func exitWithResult(ec *ErrorCollector) error {
	if ec.Count() > 0 {
		fmt.Fprintf(os.Stderr, "\n❌ Found %d blocking issue(s) - fix all above\n", ec.Count())
		fmt.Fprintf(os.Stderr, "⛔ BLOCKING: Must fix ALL errors above before continuing\n")
		os.Exit(2)
	}

	// Success - exit with code 2 to show continuation message
	fmt.Fprintf(os.Stderr, "👉 Style clean. Continue with your task.\n")
	os.Exit(2)
	return nil
}
