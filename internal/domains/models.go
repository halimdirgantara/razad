// Package domains handles DNS domain registration, app binding, and proxy
// routing. Each domain belongs to an organization and can optionally be
// bound to one or more apps (port-based routing).
package domains

import "time"

// Domain is a registered DNS name that can be routed by the proxy.
type Domain struct {
	ID                string    `json:"id" db:"id"`
	OrganizationID    string    `json:"organization_id" db:"organization_id"`
	Name              string    `json:"name" db:"name"`
	TargetPort        int       `json:"target_port" db:"target_port"`
	TLSEnabled        bool      `json:"tls_enabled" db:"tls_enabled"`
	Status            string    `json:"status" db:"status"` // pending, active, failed
	VerificationToken string    `json:"verification_token" db:"verification_token"`
	CreatedAt         time.Time `json:"created_at" db:"created_at"`
	UpdatedAt         time.Time `json:"updated_at" db:"updated_at"`
}

// Binding links a domain to an app on a specific port.
type Binding struct {
	ID         string    `json:"id" db:"id"`
	DomainID   string    `json:"domain_id" db:"domain_id"`
	AppID      string    `json:"app_id" db:"app_id"`
	Port       int       `json:"port" db:"port"`
	PathPrefix string    `json:"path_prefix" db:"path_prefix"`
	CreatedAt  time.Time `json:"created_at" db:"created_at"`
}

// DomainWithBindings is a domain plus its current bindings — convenient for
// API responses.
type DomainWithBindings struct {
	Domain
	Bindings []Binding `json:"bindings"`
}

// CreateRequest is the payload for creating a domain.
type CreateRequest struct {
	Name       string `json:"name"`
	TargetPort int    `json:"target_port"`
	TLSEnabled bool   `json:"tls_enabled"`
}

// UpdateRequest is the payload for updating a domain.
type UpdateRequest struct {
	TargetPort *int  `json:"target_port,omitempty"`
	TLSEnabled *bool `json:"tls_enabled,omitempty"`
}

// BindRequest is the payload for binding a domain to an app.
type BindRequest struct {
	AppID      string `json:"app_id"`
	Port       int    `json:"port"`
	PathPrefix string `json:"path_prefix"`
}
