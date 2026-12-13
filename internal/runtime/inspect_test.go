package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAnalyzeNodeProject(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "package.json", `{"scripts":{"dev":"vite dev","build":"vite build"}}`)
	p, err := Analyze(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !p.HasPackageJSON || p.Runtime != "node" {
		t.Fatalf("runtime not detected: %+v", p)
	}
	if len(p.BuildCommands) != 2 || p.BuildCommands[0] != "npm install" || p.BuildCommands[1] != "npm run build" {
		t.Fatalf("build plan: %+v", p.BuildCommands)
	}
	if p.StartCommand != "npm run dev -- --host 0.0.0.0 --port=3000" {
		t.Fatalf("start: %q", p.StartCommand)
	}
}

func TestAnalyzeLaravelProject(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "composer.json", `{"require":{"php":"^8.0","ext-mbstring":"*","ext-pdo_sqlite":"*"}}`)
	write(t, dir, "artisan", "#!/usr/bin/env php\n")
	write(t, dir, ".env.example", "APP_NAME=Laravel\n")
	p, err := Analyze(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !p.HasComposer || !p.HasArtisan || p.Runtime != "php" {
		t.Fatalf("laravel not detected: %+v", p)
	}
	if p.PhpConstraint != "^8.0" || len(p.PhpExtensions) != 2 {
		t.Fatalf("composer metadata: %+v", p)
	}
	if len(p.BuildCommands) != 1 || p.BuildCommands[0] != "composer install --no-interaction --prefer-dist" {
		t.Fatalf("build plan: %+v", p.BuildCommands)
	}
	if p.StartCommand != "php artisan serve --host=0.0.0.0 --port=8000" {
		t.Fatalf("start: %q", p.StartCommand)
	}
}

func TestMissingToolsAndAutoDownload(t *testing.T) {
	p := Project{HasPackageJSON: true, HasComposer: true}
	missing := p.MissingTools(func(string) (string, error) { return "", os.ErrNotExist })
	if len(missing) != 3 {
		t.Fatalf("missing: %+v", missing)
	}
	auto := p.ToolchainDownload()
	if len(auto) != 2 {
		t.Fatalf("auto download: %+v", auto)
	}
}
