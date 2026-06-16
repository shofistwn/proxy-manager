package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"proxy-manager/internal/model"
)

var ErrNoAvailableProxy = errors.New("no_available_proxy")

type ProxyRepository interface {
	LeaseProxy(ctx context.Context, req *model.LeaseRequest, leaseID uuid.UUID, expiresAt time.Time) (*model.Proxy, error)
	ReleaseProxy(ctx context.Context, leaseID uuid.UUID) error
	ExpireLeases(ctx context.Context) error
	UpsertProxies(ctx context.Context, proxies []*model.Proxy) error
	MarkMissingProxiesPendingDelete(ctx context.Context, provider string, currentProviderRefs []string) error
	GetStats(ctx context.Context) (total, inUse, free int, err error)
}

type proxyRepository struct {
	db *sql.DB
}

func NewProxyRepository(db *sql.DB) ProxyRepository {
	return &proxyRepository{db: db}
}

func (r *proxyRepository) LeaseProxy(ctx context.Context, req *model.LeaseRequest, leaseID uuid.UUID, expiresAt time.Time) (*model.Proxy, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var p model.Proxy

	// Base query to find a candidate proxy.
	// We want to lock the selected row so other concurrent transactions skip it.
	query := `
		SELECT id, provider, provider_ref, username, password, proxy_address, port, country_code, city_name, in_use, lease_id, lease_expires_at, last_used_at, pending_delete, created_at, updated_at
		FROM proxies
		WHERE pending_delete = false AND (in_use = false OR lease_expires_at < NOW())
	`

	var args []interface{}

	if req.CountryCode != nil && *req.CountryCode != "" {
		query += ` AND country_code = $1`
		args = append(args, *req.CountryCode)
	}

	query += ` ORDER BY last_used_at ASC NULLS FIRST LIMIT 1 FOR UPDATE SKIP LOCKED`

	err = r.scanProxy(tx.QueryRowContext(ctx, query, args...), &p)

	if err != nil {
		if err == sql.ErrNoRows {
			// If a country code was specified but no proxy found, try without country code fallback
			if req.CountryCode != nil && *req.CountryCode != "" {
				fallbackQuery := `
					SELECT id, provider, provider_ref, username, password, proxy_address, port, country_code, city_name, in_use, lease_id, lease_expires_at, last_used_at, pending_delete, created_at, updated_at
					FROM proxies
					WHERE pending_delete = false AND (in_use = false OR lease_expires_at < NOW())
					ORDER BY last_used_at ASC NULLS FIRST LIMIT 1 FOR UPDATE SKIP LOCKED
				`
				err = r.scanProxy(tx.QueryRowContext(ctx, fallbackQuery), &p)
				if err != nil {
					if err == sql.ErrNoRows {
						return nil, ErrNoAvailableProxy
					}
					return nil, err
				}
			} else {
				return nil, ErrNoAvailableProxy
			}
		} else {
			return nil, err
		}
	}

	// Update the selected proxy to mark it in use
	now := time.Now()
	updateQuery := `
		UPDATE proxies
		SET in_use = true, lease_id = $1, lease_expires_at = $2, last_used_at = $3, updated_at = $3
		WHERE id = $4
	`
	_, err = tx.ExecContext(ctx, updateQuery, leaseID, expiresAt, now, p.ID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	p.InUse = true
	p.LeaseID = &leaseID
	p.LeaseExpiresAt = &expiresAt
	p.LastUsedAt = &now

	return &p, nil
}

func (r *proxyRepository) ReleaseProxy(ctx context.Context, leaseID uuid.UUID) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Check if pending_delete is true
	var pendingDelete bool
	var proxyID uuid.UUID
	err = tx.QueryRowContext(ctx, `SELECT id, pending_delete FROM proxies WHERE lease_id = $1`, leaseID).Scan(&proxyID, &pendingDelete)
	if err != nil {
		if err == sql.ErrNoRows {
			// Idempotent: return nil if lease_id not found (already released or expired)
			return nil
		}
		return err
	}

	if pendingDelete {
		// Delete it completely if pending_delete is true
		_, err = tx.ExecContext(ctx, `DELETE FROM proxies WHERE id = $1`, proxyID)
		if err != nil {
			return err
		}
	} else {
		// Just release the lease
		_, err = tx.ExecContext(ctx, `
			UPDATE proxies
			SET in_use = false, lease_id = NULL, lease_expires_at = NULL, updated_at = NOW()
			WHERE id = $1
		`, proxyID)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (r *proxyRepository) ExpireLeases(ctx context.Context) error {
	// First, delete expired leases that are pending delete
	_, err := r.db.ExecContext(ctx, `
		DELETE FROM proxies 
		WHERE in_use = true AND lease_expires_at < NOW() AND pending_delete = true
	`)
	if err != nil {
		return err
	}

	// Next, reset expired leases that are NOT pending delete
	_, err = r.db.ExecContext(ctx, `
		UPDATE proxies
		SET in_use = false, lease_id = NULL, lease_expires_at = NULL, updated_at = NOW()
		WHERE in_use = true AND lease_expires_at < NOW() AND pending_delete = false
	`)
	return err
}

func (r *proxyRepository) UpsertProxies(ctx context.Context, proxies []*model.Proxy) error {
	if len(proxies) == 0 {
		return nil
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Use pq.CopyIn for large bulk inserts, but since we need UPSERT (ON CONFLICT),
	// we will construct a single batched query or use prepared statements.
	// For simplicity and safety against SQL injection, we'll use a prepared statement.
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO proxies (provider, provider_ref, username, password, proxy_address, port, country_code, city_name)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (provider, provider_ref) DO UPDATE SET
			username = EXCLUDED.username,
			password = EXCLUDED.password,
			proxy_address = EXCLUDED.proxy_address,
			port = EXCLUDED.port,
			country_code = EXCLUDED.country_code,
			city_name = EXCLUDED.city_name,
			pending_delete = false,
			updated_at = NOW()
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, p := range proxies {
		_, err = stmt.ExecContext(ctx, p.Provider, p.ProviderRef, p.Username, p.Password, p.ProxyAddress, p.Port, p.CountryCode, p.CityName)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (r *proxyRepository) MarkMissingProxiesPendingDelete(ctx context.Context, provider string, currentProviderRefs []string) error {
	// Mark proxies that are in_use as pending_delete
	// and delete proxies that are not in_use

	// Since currentProviderRefs can be large, we can pass it as a PostgreSQL array.
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 1. Delete free proxies that no longer exist
	_, err = tx.ExecContext(ctx, `
		DELETE FROM proxies
		WHERE provider = $1 AND in_use = false AND provider_ref != ALL($2)
	`, provider, pq.Array(currentProviderRefs))
	if err != nil {
		return err
	}

	// 2. Mark in-use proxies that no longer exist as pending_delete
	_, err = tx.ExecContext(ctx, `
		UPDATE proxies
		SET pending_delete = true, updated_at = NOW()
		WHERE provider = $1 AND in_use = true AND provider_ref != ALL($2) AND pending_delete = false
	`, provider, pq.Array(currentProviderRefs))
	if err != nil {
		return err
	}

	return tx.Commit()
}

func (r *proxyRepository) GetStats(ctx context.Context) (total, inUse, free int, err error) {
	err = r.db.QueryRowContext(ctx, `
		SELECT 
			COUNT(*) as total,
			COUNT(*) FILTER (WHERE in_use = true) as in_use,
			COUNT(*) FILTER (WHERE in_use = false) as free
		FROM proxies
	`).Scan(&total, &inUse, &free)
	return
}

func (r *proxyRepository) scanProxy(scanner interface {
	Scan(dest ...interface{}) error
}, p *model.Proxy) error {
	return scanner.Scan(
		&p.ID,
		&p.Provider,
		&p.ProviderRef,
		&p.Username,
		&p.Password,
		&p.ProxyAddress,
		&p.Port,
		&p.CountryCode,
		&p.CityName,
		&p.InUse,
		&p.LeaseID,
		&p.LeaseExpiresAt,
		&p.LastUsedAt,
		&p.PendingDelete,
		&p.CreatedAt,
		&p.UpdatedAt,
	)
}
