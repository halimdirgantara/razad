package policies

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Errors an operator can hit while changing a policy, or while the guard
// refuses an action.
var (
	ErrUnknownPolicy     = errors.New("policies: unknown policy key")
	ErrInvalidValue      = errors.New("policies: invalid value")
	ErrDeployDisabled    = errors.New("policies: deploys are disabled for this organization")
	ErrRuntimeNotAllowed = errors.New("policies: runtime is not allowed for this organization")
	ErrTooManyApps       = errors.New("policies: too many apps are running for this organization")
)

// RuntimeNames are the runtimes the detector can report. A runtime outside
// this set (or "unknown") is not blocked by the allowlist: the daemon cannot
// classify it yet, and guessing would block a legitimate deploy.
var RuntimeNames = []string{"node", "bun", "php", "go", "python", "ruby", "container"}

// Spec describes one overridable policy.
type Spec struct {
	Key         string
	Title       string
	Kind        string // bool, int, runtimes
	Default     string
	Description string
	Enforcement string
}

// Specs is the registry of policies an organization may override. Everything
// else on the Policies page stays read-only.
func Specs() []Spec {
	return []Spec{
		{
			Key: "deploy_disabled", Title: "Deploys disabled", Kind: "bool", Default: "false",
			Description: "Refuse deploy, rollback, and restart for every app in the organization.",
			Enforcement: "POST /api/v1/apps/{id}/deploy answers 403 policy_denied",
		},
		{
			Key: "max_running_apps", Title: "Maximum running apps", Kind: "int", Default: "0",
			Description: "Cap how many apps may run at once. 0 means no limit.",
			Enforcement: "deploy and restart answer 403 policy_denied when the cap is reached",
		},
		{
			Key: "allowed_runtimes", Title: "Allowed runtimes", Kind: "runtimes", Default: "",
			Description: "Only deploy apps whose detected runtime is in this list. Empty means every runtime.",
			Enforcement: "deploy and restart answer 403 policy_denied for another runtime",
		},
	}
}

func specOf(key string) (Spec, bool) {
	for _, s := range Specs() {
		if s.Key == key {
			return s, true
		}
	}
	return Spec{}, false
}

// Validate normalises a submitted value for a key.
func Validate(key, value string) (string, error) {
	spec, ok := specOf(key)
	if !ok {
		return "", ErrUnknownPolicy
	}
	value = strings.TrimSpace(value)

	switch spec.Kind {
	case "bool":
		b, err := strconv.ParseBool(strings.ToLower(value))
		if err != nil {
			return "", fmt.Errorf("%w: use true or false", ErrInvalidValue)
		}
		return strconv.FormatBool(b), nil

	case "int":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > 50 {
			return "", fmt.Errorf("%w: use a number between 0 and 50", ErrInvalidValue)
		}
		return strconv.Itoa(n), nil

	case "runtimes":
		if value == "" {
			return "", fmt.Errorf("%w: pick at least one runtime, or reset the policy", ErrInvalidValue)
		}
		bagian := strings.Split(value, ",")
		bersih := make([]string, 0, len(bagian))
		for _, b := range bagian {
			b = strings.ToLower(strings.TrimSpace(b))
			if b == "" {
				continue
			}
			if !contains(RuntimeNames, b) {
				return "", fmt.Errorf("%w: unknown runtime %q", ErrInvalidValue, b)
			}
			if !contains(bersih, b) {
				bersih = append(bersih, b)
			}
		}
		if len(bersih) == 0 {
			return "", fmt.Errorf("%w: pick at least one runtime", ErrInvalidValue)
		}
		return strings.Join(bersih, ","), nil
	}
	return "", ErrInvalidValue
}

func contains(daftar []string, cari string) bool {
	for _, s := range daftar {
		if s == cari {
			return true
		}
	}
	return false
}

// Service stores and evaluates the overridable policies.
type Service struct {
	repo *Repository
}

// NewService builds the policy service.
func NewService(repo *Repository) *Service { return &Service{repo: repo} }

// Overrides returns the organization's overrides keyed by policy key.
func (s *Service) Overrides(orgID string) (map[string]Override, error) {
	if orgID == "" {
		return map[string]Override{}, nil
	}
	daftar, err := s.repo.List(orgID)
	if err != nil {
		return nil, err
	}
	hasil := make(map[string]Override, len(daftar))
	for _, o := range daftar {
		hasil[o.Key] = o
	}
	return hasil, nil
}

// Set validates and stores one override.
func (s *Service) Set(orgID, key, value, actorID string) error {
	if orgID == "" {
		return fmt.Errorf("policies: set: missing organization")
	}
	bersih, err := Validate(key, value)
	if err != nil {
		return err
	}
	return s.repo.Upsert(orgID, key, bersih, actorID)
}

// Delete removes an override; the policy falls back to its default.
func (s *Service) Delete(orgID, key string) error {
	if orgID == "" {
		return fmt.Errorf("policies: delete: missing organization")
	}
	if _, ok := specOf(key); !ok {
		return ErrUnknownPolicy
	}
	_, err := s.repo.Delete(orgID, key)
	return err
}

// nilai returns effective values, defaults included.
func (s *Service) nilai(orgID string) (map[string]string, map[string]Override, error) {
	override, err := s.Overrides(orgID)
	if err != nil {
		return nil, nil, err
	}
	hasil := make(map[string]string, len(Specs()))
	for _, spec := range Specs() {
		hasil[spec.Key] = spec.Default
	}
	for k, o := range override {
		if _, ok := specOf(k); ok {
			hasil[k] = o.Value
		}
	}
	return hasil, override, nil
}

// DeployDisabled reports whether the organization has paused deploys.
func (s *Service) DeployDisabled(orgID string) error {
	v, _, err := s.nilai(orgID)
	if err != nil {
		return nil // fail-open: a read failure must not stop an operator
	}
	if v["deploy_disabled"] == "true" {
		return ErrDeployDisabled
	}
	return nil
}

// CheckStart is called by the app service before a deploy or restart.
func (s *Service) CheckStart(orgID, runtime string, running int) error {
	v, _, err := s.nilai(orgID)
	if err != nil {
		return nil
	}
	if v["deploy_disabled"] == "true" {
		return ErrDeployDisabled
	}
	if izin := v["allowed_runtimes"]; izin != "" {
		runtime = strings.ToLower(runtime)
		if runtime != "" && runtime != "unknown" && !contains(strings.Split(izin, ","), runtime) {
			return fmt.Errorf("%w: %s", ErrRuntimeNotAllowed, runtime)
		}
	}
	if maks, err := strconv.Atoi(v["max_running_apps"]); err == nil && maks > 0 && running >= maks {
		return ErrTooManyApps
	}
	return nil
}

// Effective is the list the panel renders: defaults, overrides, and whether the
// caller may edit the value.
func (s *Service) Effective(orgID string) ([]Effective, error) {
	nilai, override, err := s.nilai(orgID)
	if err != nil {
		return nil, err
	}
	hasil := make([]Effective, 0, len(Specs()))
	for _, spec := range Specs() {
		e := Effective{
			Spec:       spec,
			Value:      nilai[spec.Key],
			Default:    spec.Default,
			Editable:   orgID != "",
			Overridden: false,
		}
		if o, ok := override[spec.Key]; ok {
			e.Overridden = true
			e.UpdatedBy = o.UpdatedBy
			t := o.UpdatedAt
			e.UpdatedAt = &t
		}
		hasil = append(hasil, e)
	}
	return hasil, nil
}

// Effective is one policy row with its resolved value.
type Effective struct {
	Spec
	Value      string     `json:"value"`
	Default    string     `json:"default_value"`
	Editable   bool       `json:"editable"`
	Overridden bool       `json:"overridden"`
	UpdatedBy  string     `json:"updated_by,omitempty"`
	UpdatedAt  *time.Time `json:"updated_at,omitempty"`
}
