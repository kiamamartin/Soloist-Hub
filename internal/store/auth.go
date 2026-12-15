package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrNotFound means no live row matched.
var ErrNotFound = errors.New("store: not found")

// Token is an API token. The secret itself is never stored.
type Token struct {
	ID         int64
	Name       string
	Scopes     string
	CreatedAt  time.Time
	LastUsedAt time.Time
	ExpiresAt  time.Time // zero = never
	RevokedAt  time.Time // zero = active
}

// Session is a dashboard login that borrows its token's scopes.
type Session struct {
	ID         int64
	Token      Token
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	UserAgent  string
	IP         string
}

// AuditEntry is one audit_log row.
type AuditEntry struct {
	ID        int64
	At        time.Time
	Actor     string
	ActorKind string
	Action    string
	Target    string
	ArgsJSON  string
	Result    string
	IP        string
}

func toMS(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMS(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

const tokenColumns = "t.id, t.name, t.scopes, t.created_at, t.last_used_at, t.expires_at, t.revoked_at" // #nosec G101 -- column names

// tokenLive takes the current time as its one argument.
const tokenLive = "t.revoked_at = 0 AND (t.expires_at = 0 OR t.expires_at > ?)" // #nosec G101 -- SQL condition

// scanToken scans tokenColumns followed by extra.
func scanToken(row interface{ Scan(...any) error }, t *Token, extra ...any) error {
	var created, used, expires, revoked int64
	if err := row.Scan(append([]any{&t.ID, &t.Name, &t.Scopes, &created, &used, &expires, &revoked}, extra...)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("store: scan token: %w", err)
	}
	t.CreatedAt, t.LastUsedAt, t.ExpiresAt, t.RevokedAt = fromMS(created), fromMS(used), fromMS(expires), fromMS(revoked)
	return nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertToken(ctx context.Context, db execer, t *Token, hash []byte) error {
	res, err := db.ExecContext(ctx, "INSERT INTO tokens (name, hash, scopes, created_at, expires_at) VALUES (?, ?, ?, ?, ?)",
		t.Name, hash, t.Scopes, toMS(t.CreatedAt), toMS(t.ExpiresAt))
	if err != nil {
		return fmt.Errorf("store: create token: %w", err)
	}
	t.ID, err = res.LastInsertId()
	return err
}

// CreateToken saves t under hash and returns it with its ID.
func (s *Store) CreateToken(ctx context.Context, t Token, hash []byte) (Token, error) {
	err := insertToken(ctx, s.db, &t, hash)
	return t, err
}

// TokenByHash returns the live token with this hash.
func (s *Store) TokenByHash(ctx context.Context, hash []byte, now time.Time) (Token, error) {
	var t Token
	err := scanToken(s.db.QueryRowContext(ctx, // #nosec G202 -- constant fragments
		"SELECT "+tokenColumns+" FROM tokens t WHERE t.hash = ? AND "+tokenLive, hash, now.UnixMilli()), &t)
	return t, err
}

// Tokens lists all tokens, newest first, including revoked ones.
func (s *Store) Tokens(ctx context.Context) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+tokenColumns+" FROM tokens t ORDER BY t.id DESC") // #nosec G202 -- constant
	if err != nil {
		return nil, fmt.Errorf("store: list tokens: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Token
	for rows.Next() {
		var t Token
		if err := scanToken(rows, &t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeToken revokes a token and deletes its sessions.
func (s *Store) RevokeToken(ctx context.Context, id int64, now time.Time) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := execOne(ctx, tx, "UPDATE tokens SET revoked_at = ? WHERE id = ? AND revoked_at = 0", now.UnixMilli(), id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE token_id = ?", id); err != nil {
			return fmt.Errorf("store: delete sessions: %w", err)
		}
		return nil
	})
}

// execOne runs a statement that must change a row, else ErrNotFound.
func execOne(ctx context.Context, db execer, query string, args ...any) error {
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: update: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

// touchEvery limits "last used" bookkeeping to one write a minute.
const touchEvery = time.Minute

// TouchToken updates last_used_at.
func (s *Store) TouchToken(ctx context.Context, id int64, now time.Time) error {
	_, err := s.db.ExecContext(ctx, "UPDATE tokens SET last_used_at = ? WHERE id = ? AND last_used_at <= ?",
		now.UnixMilli(), id, now.Add(-touchEvery).UnixMilli())
	return err
}

// TouchSession updates last_seen_at.
func (s *Store) TouchSession(ctx context.Context, id int64, now time.Time) error {
	_, err := s.db.ExecContext(ctx, "UPDATE sessions SET last_seen_at = ? WHERE id = ? AND last_seen_at <= ?",
		now.UnixMilli(), id, now.Add(-touchEvery).UnixMilli())
	return err
}

// CreateSession saves a session for se.Token.ID under hash.
func (s *Store) CreateSession(ctx context.Context, se Session, hash []byte) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_id, hash, created_at, last_seen_at, expires_at, ua, ip)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, se.Token.ID, hash, toMS(se.CreatedAt), toMS(se.LastSeenAt), toMS(se.ExpiresAt), se.UserAgent, se.IP)
	if err != nil {
		return 0, fmt.Errorf("store: create session: %w", err)
	}
	return res.LastInsertId()
}

const sessionQuery = "SELECT " + tokenColumns + `, s.id, s.created_at, s.last_seen_at, s.expires_at, s.ua, s.ip
	FROM sessions s JOIN tokens t ON t.id = s.token_id
	WHERE s.expires_at > ? AND s.last_seen_at > ? AND ` + tokenLive

func scanSession(row interface{ Scan(...any) error }) (Session, error) {
	var se Session
	var created, seen, expires int64
	if err := scanToken(row, &se.Token, &se.ID, &created, &seen, &expires, &se.UserAgent, &se.IP); err != nil {
		return Session{}, err
	}
	se.CreatedAt, se.LastSeenAt, se.ExpiresAt = fromMS(created), fromMS(seen), fromMS(expires)
	return se, nil
}

// SessionByHash returns the live session with this hash: not expired, seen
// within idle, and with a live token.
func (s *Store) SessionByHash(ctx context.Context, hash []byte, now time.Time, idle time.Duration) (Session, error) {
	ms := now.UnixMilli()
	return scanSession(s.db.QueryRowContext(ctx, sessionQuery+" AND s.hash = ?", ms, now.Add(-idle).UnixMilli(), ms, hash))
}

// Sessions lists live sessions, newest first.
func (s *Store) Sessions(ctx context.Context, now time.Time, idle time.Duration) ([]Session, error) {
	ms := now.UnixMilli()
	rows, err := s.db.QueryContext(ctx, sessionQuery+" ORDER BY s.id DESC", ms, now.Add(-idle).UnixMilli(), ms)
	if err != nil {
		return nil, fmt.Errorf("store: list sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Session
	for rows.Next() {
		se, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, se)
	}
	return out, rows.Err()
}

// DeleteSession ends a session.
func (s *Store) DeleteSession(ctx context.Context, id int64) error {
	return execOne(ctx, s.db, "DELETE FROM sessions WHERE id = ?", id)
}

// CreatePairingCode saves a single-use code that turns into a token.
func (s *Store) CreatePairingCode(ctx context.Context, hash []byte, name, scopes string, expires time.Time) error {
	if _, err := s.db.ExecContext(ctx, "INSERT INTO pairing_codes (hash, name, scopes, expires_at) VALUES (?, ?, ?, ?)",
		hash, name, scopes, expires.UnixMilli()); err != nil {
		return fmt.Errorf("store: create pairing code: %w", err)
	}
	return nil
}

// RedeemPairingCode consumes a code and creates its token in one transaction.
func (s *Store) RedeemPairingCode(ctx context.Context, codeHash, tokenHash []byte, now, expires time.Time) (Token, error) {
	t := Token{CreatedAt: now, ExpiresAt: expires}
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "DELETE FROM pairing_codes WHERE hash = ? AND expires_at > ? RETURNING name, scopes",
			codeHash, now.UnixMilli()).Scan(&t.Name, &t.Scopes)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("store: redeem pairing code: %w", err)
		}
		return insertToken(ctx, tx, &t, tokenHash)
	})
	return t, err
}

// AppendAudit adds one audit entry.
func (s *Store) AppendAudit(ctx context.Context, e AuditEntry) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO audit_log (at, actor, actor_kind, action, target, args_json, result, ip)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, toMS(e.At), e.Actor, e.ActorKind, e.Action, e.Target, e.ArgsJSON, e.Result, e.IP); err != nil {
		return fmt.Errorf("store: append audit: %w", err)
	}
	return nil
}

// Audit returns entries newest first; before > 0 pages to older IDs.
func (s *Store) Audit(ctx context.Context, before int64, limit int) ([]AuditEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, at, actor, actor_kind, action, target, args_json, result, ip
		FROM audit_log WHERE ? <= 0 OR id < ? ORDER BY id DESC LIMIT ?`, before, before, limit)
	if err != nil {
		return nil, fmt.Errorf("store: read audit: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var at int64
		if err := rows.Scan(&e.ID, &at, &e.Actor, &e.ActorKind, &e.Action, &e.Target, &e.ArgsJSON, &e.Result, &e.IP); err != nil {
			return nil, fmt.Errorf("store: scan audit: %w", err)
		}
		e.At = fromMS(at)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Prune deletes audit entries older than auditBefore and dead credentials.
func (s *Store) Prune(ctx context.Context, now, auditBefore time.Time) error {
	ms := now.UnixMilli()
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql string
			arg int64
		}{
			{"DELETE FROM audit_log WHERE at < ?", auditBefore.UnixMilli()},
			{"DELETE FROM sessions WHERE expires_at <= ?", ms},
			{"DELETE FROM pairing_codes WHERE expires_at <= ?", ms},
		} {
			if _, err := tx.ExecContext(ctx, q.sql, q.arg); err != nil {
				return fmt.Errorf("store: prune: %w", err)
			}
		}
		return nil
	})
}
