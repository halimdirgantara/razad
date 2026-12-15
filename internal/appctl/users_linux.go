package appctl

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// OSUserManager maps an app ID to the fixed system account
// razad-app-<first 12 hex>. UIDs are allocated by useradd from the system
// range; the name is deterministic and the lookup is idempotent.
type OSUserManager struct {
	Useradd string
	Userdel string
}

func (m OSUserManager) name(appID string) string { return "razad-app-" + appID[:12] }

func (m OSUserManager) Ensure(appID string) (int, int, error) {
	name := m.name(appID)
	uid, err := lookupID("-u", name)
	if err != nil {
		useradd := m.Useradd
		if useradd == "" {
			useradd = "useradd"
		}
		cmd := exec.Command(useradd, "--system", "--home-dir", "/nonexistent",
			"--shell", "/usr/sbin/nologin", "--user-group", name)
		if out, err := cmd.CombinedOutput(); err != nil {
			return 0, 0, fmt.Errorf("appctl: useradd: %w: %s", err, strings.TrimSpace(string(out)))
		}
		uid, err = lookupID("-u", name)
		if err != nil {
			return 0, 0, err
		}
	}
	gid, err := lookupID("-g", name)
	if err != nil {
		return 0, 0, err
	}
	return uid, gid, nil
}

func (m OSUserManager) EnsureDB(id string) (int, int, error) {
	name := "razad-db-" + id[:12]
	uid, err := lookupID("-u", name)
	if err != nil {
		useradd := m.Useradd
		if useradd == "" {
			useradd = "useradd"
		}
		cmd := exec.Command(useradd, "--system", "--home-dir", "/nonexistent",
			"--shell", "/usr/sbin/nologin", "--user-group", name)
		if out, err := cmd.CombinedOutput(); err != nil {
			return 0, 0, fmt.Errorf("appctl: useradd: %w: %s", err, strings.TrimSpace(string(out)))
		}
		uid, err = lookupID("-u", name)
		if err != nil {
			return 0, 0, err
		}
	}
	gid, err := lookupID("-g", name)
	if err != nil {
		return 0, 0, err
	}
	return uid, gid, nil
}

func (m OSUserManager) RemoveDB(id string) error {
	userdel := m.Userdel
	if userdel == "" {
		userdel = "userdel"
	}
	name := "razad-db-" + id[:12]
	if _, err := lookupID("-u", name); err != nil {
		return nil
	}
	if out, err := exec.Command(userdel, name).CombinedOutput(); err != nil {
		return fmt.Errorf("appctl: userdel: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (m OSUserManager) Remove(appID string) error {
	userdel := m.Userdel
	if userdel == "" {
		userdel = "userdel"
	}
	name := m.name(appID)
	if _, err := lookupID("-u", name); err != nil {
		return nil
	}
	if out, err := exec.Command(userdel, name).CombinedOutput(); err != nil {
		return fmt.Errorf("appctl: userdel: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func lookupID(flag, name string) (int, error) {
	out, err := exec.Command("id", flag, name).CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("appctl: lookup %s: %w", name, err)
	}
	id, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("appctl: invalid id for %s", name)
	}
	return id, nil
}
