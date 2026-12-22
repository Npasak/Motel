package db

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
)

// NormalizeRole ensures role is one of user, super, or admin.
func NormalizeRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "admin":
		return "admin"
	case "super":
		return "super"
	default:
		return "user"
	}
}

// RoleLevel returns numeric privilege level: user=1, super=2, admin=3.
func RoleLevel(role string) int {
	switch NormalizeRole(role) {
	case "admin":
		return 3
	case "super":
		return 2
	default:
		return 1
	}
}

func hashUserPassword(username, password string) string {
	sum := sha256.Sum256([]byte("motel-user:" + strings.TrimSpace(username) + ":" + password))
	return hex.EncodeToString(sum[:])
}

// VerifyPassword checks whether a plaintext password matches the stored password_hash.
func (u *AppUser) VerifyPassword(password string) bool {
	if u == nil || u.PasswordHash == "" || password == "" {
		return false
	}
	got := hashUserPassword(u.Username, password)
	return subtle.ConstantTimeCompare([]byte(got), []byte(u.PasswordHash)) == 1
}

// GetUser fetches a user by username, or nil if not found.
func (s *Store) GetUser(username string) (*AppUser, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, nil
	}
	var u AppUser
	var active int
	err := s.sql.QueryRow(`
		SELECT username, display_name, role, password_hash, is_active, created_at, updated_at
		FROM users WHERE username = ?
	`, username).Scan(&u.Username, &u.DisplayName, &u.Role, &u.PasswordHash, &active, &u.CreatedAt, &u.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.Role = NormalizeRole(u.Role)
	u.HasLocalPass = u.PasswordHash != ""
	u.IsActive = active == 1
	return &u, nil
}

// ListUsers returns all configured users ordered by role privilege and username.
func (s *Store) ListUsers() ([]AppUser, error) {
	rows, err := s.sql.Query(`
		SELECT username, display_name, role, password_hash, is_active, created_at, updated_at
		FROM users
		ORDER BY CASE role WHEN 'admin' THEN 0 WHEN 'super' THEN 1 ELSE 2 END, username ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AppUser, 0)
	for rows.Next() {
		var u AppUser
		var active int
		if err := rows.Scan(&u.Username, &u.DisplayName, &u.Role, &u.PasswordHash, &active, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		u.Role = NormalizeRole(u.Role)
		u.HasLocalPass = u.PasswordHash != ""
		u.IsActive = active == 1
		out = append(out, u)
	}
	return out, rows.Err()
}

// UpsertUser creates or updates a user and their role (optionally setting a local password).
func (s *Store) UpsertUser(username, displayName, role, localPassword string, isActive bool) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return fmt.Errorf("กรุณาระบุ Username")
	}
	role = NormalizeRole(role)
	displayName = strings.TrimSpace(displayName)
	activeInt := 0
	if isActive {
		activeInt = 1
	}
	now := nowISO()

	existing, err := s.GetUser(username)
	if err != nil {
		return err
	}

	passHash := ""
	if localPassword != "" {
		passHash = hashUserPassword(username, localPassword)
	} else if existing != nil {
		passHash = existing.PasswordHash
	}

	_, err = s.sql.Exec(`
		INSERT INTO users (username, display_name, role, password_hash, is_active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(username) DO UPDATE SET
			display_name = excluded.display_name,
			role = excluded.role,
			password_hash = excluded.password_hash,
			is_active = excluded.is_active,
			updated_at = excluded.updated_at
	`, username, displayName, role, passHash, activeInt, now, now)
	if err == nil {
		_ = s.SyncEncrypted()
	}
	return err
}

// UpdateUserRole changes a user's RBAC role.
func (s *Store) UpdateUserRole(username, role string) error {
	username = strings.TrimSpace(username)
	role = NormalizeRole(role)
	res, err := s.sql.Exec(`UPDATE users SET role = ?, updated_at = ? WHERE username = ?`, role, nowISO(), username)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	_ = s.SyncEncrypted()
	return nil
}

// SetUserActive bans (isActive=false) or unbans (isActive=true) a user.
func (s *Store) SetUserActive(username string, isActive bool) error {
	username = strings.TrimSpace(username)
	activeInt := 0
	if isActive {
		activeInt = 1
	}
	res, err := s.sql.Exec(`UPDATE users SET is_active = ?, updated_at = ? WHERE username = ?`, activeInt, nowISO(), username)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	_ = s.SyncEncrypted()
	return nil
}

// DeleteUser removes a user from the system.
func (s *Store) DeleteUser(username string) error {
	username = strings.TrimSpace(username)
	res, err := s.sql.Exec(`DELETE FROM users WHERE username = ?`, username)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	_ = s.SyncEncrypted()
	return nil
}
