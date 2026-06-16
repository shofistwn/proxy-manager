package model

import (
	"time"

	"github.com/google/uuid"
)

type Proxy struct {
	ID             uuid.UUID  `json:"id"`
	Provider       string     `json:"provider"`
	ProviderRef    string     `json:"provider_ref"`
	Username       string     `json:"username"`
	Password       string     `json:"password"`
	ProxyAddress   string     `json:"proxy_address"`
	Port           int        `json:"port"`
	CountryCode    *string    `json:"country_code"`
	CityName       *string    `json:"city_name"`
	InUse          bool       `json:"in_use"`
	LeaseID        *uuid.UUID `json:"lease_id"`
	LeaseExpiresAt *time.Time `json:"lease_expires_at"`
	LastUsedAt     *time.Time `json:"last_used_at"`
	PendingDelete  bool       `json:"pending_delete"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      *time.Time `json:"updated_at"`
}

type LeaseRequest struct {
	CountryCode *string `json:"country_code"`
	TTLSeconds  *int    `json:"ttl_seconds"`
}

type LeaseProxyData struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	ProxyAddress string `json:"proxy_address"`
	Port         int    `json:"port"`
	CountryCode  string `json:"country_code,omitempty"`
	CityName     string `json:"city_name,omitempty"`
}

type LeaseResponse struct {
	Success   bool            `json:"success"`
	LeaseID   string          `json:"lease_id,omitempty"`
	ExpiresAt *time.Time      `json:"expires_at,omitempty"`
	Proxy     *LeaseProxyData `json:"proxy,omitempty"`
	Message   string          `json:"message,omitempty"`
}

type ReleaseRequest struct {
	LeaseID string `json:"lease_id"`
}
