package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Project describes what a repository needs before it can be built and run.
type Project struct {
	Runtime        string            `json:"runtime"`
	HasPackageJSON bool              `json:"has_package_json"`
	HasComposer    bool              `json:"has_composer"`
	HasArtisan     bool              `json:"has_artisan"`
	HasEnvExample  bool              `json:"has_env_example"`
	Scripts        map[string]string `json:"scripts,omitempty"`
	NodeEngine     string            `json:"node_engine,omitempty"`
	PhpConstraint  string            `json:"php_constraint,omitempty"`
	PhpExtensions  []string          `json:"php_extensions,omitempty"`
	BuildCommands  []string          `json:"build_commands,omitempty"`
	StartCommand   string            `json:"start_command,omitempty"`
	UsesSQLite     bool              `json:"uses_sqlite,omitempty"`
}

// Analyze inspects a checked-out project. It never executes anything.
func Analyze(dir string) (Project, error) {
	var p Project
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err == nil {
		p.HasPackageJSON = true
		raw, err := os.ReadFile(filepath.Join(dir, "package.json"))
		if err != nil {
			return p, err
		}
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
			Engines struct {
				Node string `json:"node"`
			} `json:"engines"`
		}
		if err := json.Unmarshal(raw, &pkg); err == nil {
			p.Scripts = pkg.Scripts
			p.NodeEngine = pkg.Engines.Node
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "composer.json")); err == nil {
		p.HasComposer = true
		raw, err := os.ReadFile(filepath.Join(dir, "composer.json"))
		if err != nil {
			return p, err
		}
		var cf struct {
			Require map[string]string `json:"require"`
		}
		if err := json.Unmarshal(raw, &cf); err == nil {
			p.PhpConstraint = cf.Require["php"]
			for name := range cf.Require {
				if strings.HasPrefix(name, "ext-") {
					p.PhpExtensions = append(p.PhpExtensions, strings.TrimPrefix(name, "ext-"))
				}
			}
			sort.Strings(p.PhpExtensions)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "artisan")); err == nil {
		p.HasArtisan = true
	}
	if _, err := os.Stat(filepath.Join(dir, ".env.example")); err == nil {
		p.HasEnvExample = true
	}
	if _, err := os.Stat(filepath.Join(dir, "database", "database.sqlite")); err == nil {
		p.UsesSQLite = true
	}

	switch {
	case p.HasArtisan:
		p.Runtime = "php"
		p.StartCommand = "php artisan serve --host=127.0.0.1 --port=${PORT:-8000}"
		p.BuildCommands = append(p.BuildCommands, "composer install --no-interaction --prefer-dist")
	case p.HasComposer:
		p.Runtime = "php"
		p.BuildCommands = append(p.BuildCommands, "composer install --no-interaction --prefer-dist")
		if p.HasPackageJSON {
			p.BuildCommands = append(p.BuildCommands, npmInstall(dir))
		}
	case p.HasPackageJSON:
		p.Runtime = "node"
		p.BuildCommands = append(p.BuildCommands, npmInstall(dir))
		if _, ok := p.Scripts["build"]; ok {
			p.BuildCommands = append(p.BuildCommands, "npm run build")
		}
		if _, ok := p.Scripts["start"]; ok {
			p.StartCommand = "npm start"
		}
		// Never auto-select a dev server for production. If there is no start
		// script the operator must provide the production start command.
	default:
		// Fall back to the runtime detector for go/python/ruby.
		res, err := New().Detect(dir, "")
		if err != nil {
			return p, err
		}
		p.Runtime = res.Name
		p.StartCommand = res.StartCommand
		if res.BuildCommand != "" {
			p.BuildCommands = append(p.BuildCommands, res.BuildCommand)
		}
	}
	return p, nil
}

func npmInstall(dir string) string {
	if _, err := os.Stat(filepath.Join(dir, "package-lock.json")); err == nil {
		return "npm ci"
	}
	return "npm install"
}

// MissingTools lists host commands the project needs that are not on PATH.
func (p Project) MissingTools(look func(string) (string, error)) []string {
	var missing []string
	need := func(name string) {
		if _, err := look(name); err != nil {
			missing = append(missing, name)
		}
	}
	if p.HasPackageJSON {
		need("node")
		need("npm")
	}
	if p.HasComposer {
		need("php")
	}
	return missing
}

// ToolchainDownload reports which missing tools Razad can fetch by itself into
// its data directory, without root.
func (p Project) ToolchainDownload() []string {
	var out []string
	if p.HasPackageJSON {
		out = append(out, "node (bundled Node.js 20 with npm)")
	}
	if p.HasComposer {
		out = append(out, "composer.phar")
	}
	return out
}
