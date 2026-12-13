// Package systemdeps installs host runtimes that cannot be bundled, using an
// explicit catalog and a one-shot sudo password. It never accepts a package
// name from the client.
package systemdeps

import "os/exec"

// Profile is one installable dependency set.
type Profile struct {
	ID          string     `json:"id"`
	Label       string     `json:"label"`
	Description string     `json:"description"`
	Binaries    []string   `json:"-"`
	Steps       [][]string `json:"-"`
}

// Catalog is the closed set of profiles the daemon may install.
var Catalog = []Profile{
	{
		ID:          "php",
		Label:       "PHP (distribution)",
		Description: "PHP CLI plus mbstring, xml, curl, sqlite3, zip, bcmath, gd, and intl from the distribution repository.",
		Binaries:    []string{"php"},
		Steps: [][]string{
			{"/usr/bin/apt-get", "update"},
			{"/usr/bin/apt-get", "install", "-y", "--no-install-recommends",
				"php-cli", "php-mbstring", "php-xml", "php-curl", "php-sqlite3",
				"php-zip", "php-bcmath", "php-gd", "php-intl"},
		},
	},
	{
		ID:          "php80",
		Label:       "PHP 8.0 (ondrej PPA)",
		Description: "PHP 8.0 and common extensions, for applications locked to PHP < 8.1 (for example Laravel 8).",
		Binaries:    []string{"php8.0"},
		Steps: [][]string{
			{"/usr/bin/apt-get", "update"},
			{"/usr/bin/apt-get", "install", "-y", "--no-install-recommends",
				"software-properties-common", "ca-certificates", "apt-transport-https"},
			{"/usr/bin/add-apt-repository", "-y", "ppa:ondrej/php"},
			{"/usr/bin/apt-get", "update"},
			{"/usr/bin/apt-get", "install", "-y", "--no-install-recommends",
				"php8.0-cli", "php8.0-mbstring", "php8.0-xml", "php8.0-curl",
				"php8.0-sqlite3", "php8.0-zip", "php8.0-bcmath", "php8.0-gd", "php8.0-intl"},
		},
	},
	{
		ID:          "nodejs",
		Label:       "Node.js and npm",
		Description: "The distribution's Node.js and npm, for projects that do not need a newer Node line.",
		Binaries:    []string{"node", "npm"},
		Steps: [][]string{
			{"/usr/bin/apt-get", "update"},
			{"/usr/bin/apt-get", "install", "-y", "--no-install-recommends", "nodejs", "npm"},
		},
	},
}

// Find returns a catalog profile by id.
func Find(id string) (Profile, bool) {
	for _, p := range Catalog {
		if p.ID == id {
			return p, true
		}
	}
	return Profile{}, false
}

// Installed reports whether every binary of the profile is on PATH.
func (p Profile) Installed() bool {
	for _, name := range p.Binaries {
		if _, err := exec.LookPath(name); err != nil {
			return false
		}
	}
	return true
}
