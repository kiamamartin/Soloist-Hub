package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ClientCert is an issued client certificate. Its key is never stored.
type ClientCert struct {
	ID          int64
	Name        string
	Fingerprint []byte
	CreatedAt   time.Time
	NotAfter    time.Time
	RevokedAt   time.Time // zero = active
}

// AddClientCert records an issued certificate and returns its ID.
func (s *Store) AddClientCert(ctx context.Context, c ClientCert) (int64, error) {
	res, err := s.db.ExecContext(ctx, "INSERT INTO client_certs (name, fingerprint, created_at, not_after) VALUES (?, ?, ?, ?)",
		c.Name, c.Fingerprint, toMS(c.CreatedAt), toMS(c.NotAfter))
	if err != nil {
		return 0, fmt.Errorf("store: add client certificate: %w", err)
	}
	return res.LastInsertId()
}

// ClientCerts lists all certificates, newest first, including revoked ones.
func (s *Store) ClientCerts(ctx context.Context) ([]ClientCert, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, name, fingerprint, created_at, not_after, revoked_at FROM client_certs ORDER BY id DESC")
	if err != nil {
		return nil, fmt.Errorf("store: list client certificates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ClientCert
	for rows.Next() {
		var c ClientCert
		var created, notAfter, revoked int64
		if err := rows.Scan(&c.ID, &c.Name, &c.Fingerprint, &created, &notAfter, &revoked); err != nil {
			return nil, fmt.Errorf("store: scan client certificate: %w", err)
		}
		c.CreatedAt, c.NotAfter, c.RevokedAt = fromMS(created), fromMS(notAfter), fromMS(revoked)
		out = append(out, c)
	}
	return out, rows.Err()
}

// ClientCertLive reports whether the certificate is known, current and not revoked.
func (s *Store) ClientCertLive(ctx context.Context, fingerprint []byte, now time.Time) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM client_certs WHERE fingerprint = ? AND revoked_at = 0 AND not_after > ?",
		fingerprint, now.UnixMilli()).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: look up client certificate: %w", err)
	}
	return true, nil
}

// RevokeClientCert revokes a certificate.
func (s *Store) RevokeClientCert(ctx context.Context, id int64, now time.Time) error {
	return execOne(ctx, s.db, "UPDATE client_certs SET revoked_at = ? WHERE id = ? AND revoked_at = 0", now.UnixMilli(), id)
}
