// Package catalog is the closed list of packages the root helper may install.
// The daemon only sends an ID; package names and commands never cross the
// helper socket from a client.
package catalog

import (
	"os/exec"
	"strings"
)

// Entry is one installable component.
type Entry struct {
	ID          string     `json:"id"`
	Label       string     `json:"label"`
	Description string     `json:"description"`
	Category    string     `json:"category"`
	Kind        string     `json:"kind"`
	Binaries    []string   `json:"-"`
	Packages    []string   `json:"-"`
	Services    []string   `json:"-"`
	Steps       [][]string `json:"-"`
}

func apt(packages ...string) [][]string {
	return [][]string{
		{"/usr/bin/apt-get", "update"},
		append([]string{"/usr/bin/apt-get", "install", "-y", "--no-install-recommends"}, packages...),
	}
}

var Entries = []Entry{
	{ID: "nodejs", Label: "Node.js + npm", Description: "Distribution Node.js runtime and npm.", Category: "Runtime", Kind: "runtime", Binaries: []string{"node", "npm"}, Packages: []string{"nodejs", "npm"}, Steps: apt("nodejs", "npm")},
	{ID: "php", Label: "PHP 8 (CLI + extensions)", Description: "PHP CLI with mbstring, XML, curl, SQLite, zip, bcmath, gd, and intl.", Category: "Runtime", Kind: "runtime", Binaries: []string{"php"}, Packages: []string{"php-cli", "php-mbstring", "php-xml", "php-curl", "php-sqlite3", "php-zip", "php-bcmath", "php-gd", "php-intl"}, Steps: apt("php-cli", "php-mbstring", "php-xml", "php-curl", "php-sqlite3", "php-zip", "php-bcmath", "php-gd", "php-intl")},
	{ID: "php80", Label: "PHP 8.0 (ondrej PPA)", Description: "PHP 8.0 for applications locked below PHP 8.1.", Category: "Runtime", Kind: "runtime", Binaries: []string{"php8.0"}, Packages: []string{"php8.0-cli", "php8.0-mbstring", "php8.0-xml", "php8.0-curl", "php8.0-sqlite3"}, Steps: [][]string{{"/usr/bin/apt-get", "update"}, {"/usr/bin/apt-get", "install", "-y", "--no-install-recommends", "software-properties-common", "ca-certificates", "apt-transport-https"}, {"/usr/bin/add-apt-repository", "-y", "ppa:ondrej/php"}, {"/usr/bin/apt-get", "update"}, {"/usr/bin/apt-get", "install", "-y", "--no-install-recommends", "php8.0-cli", "php8.0-mbstring", "php8.0-xml", "php8.0-curl", "php8.0-sqlite3", "php8.0-zip", "php8.0-bcmath", "php8.0-gd", "php8.0-intl"}}},
	{ID: "python", Label: "Python 3", Description: "Python 3, pip, venv, and development headers.", Category: "Runtime", Kind: "runtime", Binaries: []string{"python3", "pip3"}, Packages: []string{"python3", "python3-pip", "python3-venv", "python3-dev"}, Steps: apt("python3", "python3-pip", "python3-venv", "python3-dev")},
	{ID: "ruby", Label: "Ruby", Description: "Ruby runtime and Bundler.", Category: "Runtime", Kind: "runtime", Binaries: []string{"ruby", "bundle"}, Packages: []string{"ruby", "ruby-bundler"}, Steps: apt("ruby", "ruby-bundler")},
	{ID: "golang", Label: "Go", Description: "Go toolchain from the distribution.", Category: "Runtime", Kind: "runtime", Binaries: []string{"go"}, Packages: []string{"golang-go"}, Steps: apt("golang-go")},
	{ID: "php-ext-mbstring", Label: "PHP mbstring", Description: "Multibyte string extension.", Category: "PHP extension", Kind: "extension", Packages: []string{"php-mbstring"}, Steps: apt("php-mbstring")},
	{ID: "php-ext-xml", Label: "PHP XML", Description: "DOM, SimpleXML, and XMLReader extensions.", Category: "PHP extension", Kind: "extension", Packages: []string{"php-xml"}, Steps: apt("php-xml")},
	{ID: "php-ext-curl", Label: "PHP cURL", Description: "HTTP client extension.", Category: "PHP extension", Kind: "extension", Packages: []string{"php-curl"}, Steps: apt("php-curl")},
	{ID: "php-ext-sqlite3", Label: "PHP SQLite3", Description: "SQLite extension.", Category: "PHP extension", Kind: "extension", Packages: []string{"php-sqlite3"}, Steps: apt("php-sqlite3")},
	{ID: "php-ext-mysql", Label: "PHP MySQL", Description: "MySQL/MariaDB PDO driver.", Category: "PHP extension", Kind: "extension", Packages: []string{"php-mysql"}, Steps: apt("php-mysql")},
	{ID: "php-ext-pgsql", Label: "PHP PostgreSQL", Description: "PostgreSQL PDO driver.", Category: "PHP extension", Kind: "extension", Packages: []string{"php-pgsql"}, Steps: apt("php-pgsql")},
	{ID: "php-ext-zip", Label: "PHP ZIP", Description: "ZIP archive extension.", Category: "PHP extension", Kind: "extension", Packages: []string{"php-zip"}, Steps: apt("php-zip")},
	{ID: "php-ext-gd", Label: "PHP GD", Description: "Image processing extension.", Category: "PHP extension", Kind: "extension", Packages: []string{"php-gd"}, Steps: apt("php-gd")},
	{ID: "php-ext-intl", Label: "PHP Intl", Description: "Internationalization extension.", Category: "PHP extension", Kind: "extension", Packages: []string{"php-intl"}, Steps: apt("php-intl")},
	{ID: "postgresql", Label: "PostgreSQL server", Description: "PostgreSQL server and client; the default cluster is disabled after install.", Category: "Database", Kind: "database", Binaries: []string{"psql"}, Packages: []string{"postgresql"}, Services: []string{"postgresql"}, Steps: apt("postgresql")},
	{ID: "mysql", Label: "MySQL server", Description: "MySQL server and client; the default service is disabled after install.", Category: "Database", Kind: "database", Binaries: []string{"mysqld"}, Packages: []string{"mysql-server"}, Services: []string{"mysql"}, Steps: apt("mysql-server")},
	{ID: "mariadb", Label: "MariaDB server", Description: "MariaDB server and client; the default service is disabled after install.", Category: "Database", Kind: "database", Binaries: []string{"mariadbd"}, Packages: []string{"mariadb-server"}, Services: []string{"mariadb"}, Steps: apt("mariadb-server")},
	{ID: "redis", Label: "Redis server", Description: "Redis server and CLI; the default service is disabled after install.", Category: "Database", Kind: "database", Binaries: []string{"redis-server", "redis-cli"}, Packages: []string{"redis-server"}, Services: []string{"redis-server"}, Steps: apt("redis-server")},
	{ID: "build-essential", Label: "Build tools", Description: "GCC, make, and headers for native modules.", Category: "Build", Kind: "binary", Binaries: []string{"gcc", "make"}, Packages: []string{"build-essential"}, Steps: apt("build-essential")},
	{ID: "git", Label: "Git", Description: "Git client for repository deploys.", Category: "Build", Kind: "binary", Binaries: []string{"git"}, Packages: []string{"git"}, Steps: apt("git")},
	{ID: "composer", Label: "Composer", Description: "Composer dependency manager.", Category: "Build", Kind: "binary", Binaries: []string{"composer"}, Packages: []string{"composer"}, Steps: apt("composer")},
	{ID: "sqlite3", Label: "SQLite CLI", Description: "SQLite command-line shell.", Category: "Build", Kind: "binary", Binaries: []string{"sqlite3"}, Packages: []string{"sqlite3"}, Steps: apt("sqlite3")},
	{ID: "ffmpeg", Label: "FFmpeg", Description: "Audio/video encoding tools.", Category: "Utility", Kind: "binary", Binaries: []string{"ffmpeg"}, Packages: []string{"ffmpeg"}, Steps: apt("ffmpeg")},
	{ID: "imagemagick", Label: "ImageMagick", Description: "Image conversion tools.", Category: "Utility", Kind: "binary", Binaries: []string{"convert"}, Packages: []string{"imagemagick"}, Steps: apt("imagemagick")},
	{ID: "jq", Label: "jq", Description: "JSON processor.", Category: "Utility", Kind: "binary", Binaries: []string{"jq"}, Packages: []string{"jq"}, Steps: apt("jq")},
	{ID: "ripgrep", Label: "ripgrep", Description: "Fast recursive search.", Category: "Utility", Kind: "binary", Binaries: []string{"rg"}, Packages: []string{"ripgrep"}, Steps: apt("ripgrep")},
	{ID: "unzip", Label: "unzip", Description: "ZIP extraction tool.", Category: "Utility", Kind: "binary", Binaries: []string{"unzip"}, Packages: []string{"unzip"}, Steps: apt("unzip")},
	{ID: "certbot", Label: "Certbot", Description: "Let's Encrypt client used by SSL issuance.", Category: "Utility", Kind: "binary", Binaries: []string{"certbot"}, Packages: []string{"certbot"}, Steps: apt("certbot")},
}

// Find returns an entry by id.
func Find(id string) (Entry, bool) {
	for _, entry := range Entries {
		if entry.ID == id {
			return entry, true
		}
	}
	return Entry{}, false
}

// Installed reports whether every package/binary is present. Package checks use
// dpkg so PHP extensions without a dedicated binary are still detected.
func (e Entry) Installed() bool {
	for _, name := range e.Binaries {
		if _, err := exec.LookPath(name); err != nil {
			return false
		}
	}
	for _, pkg := range e.Packages {
		out, err := exec.Command("/usr/bin/dpkg-query", "-W", "-f=${Status}", pkg).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "install ok installed") {
			return false
		}
	}
	return len(e.Binaries)+len(e.Packages) > 0
}
