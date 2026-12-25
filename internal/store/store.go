package store

import (
	"context"
	"errors"
	"fmt"

	"forum/internal/names"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(b), err
}

func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func (s *Store) SeedAdmin(ctx context.Context, displayName, password string) error {
	first, last, display, norm, err := names.Split(displayName)
	if err != nil {
		return fmt.Errorf("ADMIN_NAME: %w", err)
	}
	var id int64
	err = s.pool.QueryRow(ctx, `SELECT id FROM users WHERE name_norm=$1`, norm).Scan(&id)
	if err == nil {
		_, err = s.pool.Exec(ctx, `UPDATE users SET role='admin' WHERE id=$1`, id)
		return err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO users (first_name, last_name, display_name, name_norm, password_hash, role)
		VALUES ($1,$2,$3,$4,$5,'admin')
	`, first, last, display, norm, hash)
	return err
}

func (s *Store) CreateUser(ctx context.Context, displayName, password, role string) (User, error) {
	first, last, display, norm, err := names.Split(displayName)
	if err != nil {
		return User{}, err
	}
	if password == "" {
		return User{}, fmt.Errorf("введите пароль")
	}
	if role == "" {
		role = "student"
	}
	if !ValidRole(role) {
		return User{}, fmt.Errorf("нет такой роли")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	var u User
	err = s.pool.QueryRow(ctx, `
		INSERT INTO users (first_name, last_name, display_name, name_norm, password_hash, role)
		VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING id, first_name, last_name, display_name, name_norm, password_hash, role, avatar_data IS NOT NULL, created_at
	`, first, last, display, norm, hash, role).Scan(
		&u.ID, &u.FirstName, &u.LastName, &u.DisplayName, &u.NameNorm, &u.PasswordHash, &u.Role, &u.HasAvatar, &u.CreatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return User{}, ErrConflict
		}
		return User{}, err
	}
	return u, nil
}

func (s *Store) UserByNorm(ctx context.Context, norm string) (User, error) {
	return s.scanUser(s.pool.QueryRow(ctx, `
		SELECT id, first_name, last_name, display_name, name_norm, password_hash, role, avatar_data IS NOT NULL, created_at
		FROM users WHERE name_norm=$1
	`, norm))
}

func (s *Store) UserByID(ctx context.Context, id int64) (User, error) {
	return s.scanUser(s.pool.QueryRow(ctx, `
		SELECT id, first_name, last_name, display_name, name_norm, password_hash, role, avatar_data IS NOT NULL, created_at
		FROM users WHERE id=$1
	`, id))
}

func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `DELETE FROM threads WHERE author_id=$1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM posts WHERE author_id=$1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM threads t
		WHERE NOT EXISTS (SELECT 1 FROM posts p WHERE p.thread_id = t.id)
	`); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM users WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}

func (s *Store) scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.FirstName, &u.LastName, &u.DisplayName, &u.NameNorm, &u.PasswordHash, &u.Role, &u.HasAvatar, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

func (s *Store) CreateSession(ctx context.Context, userID int64, token string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO sessions(token, user_id) VALUES ($1,$2)`, token, userID)
	return err
}

func (s *Store) UserByToken(ctx context.Context, token string) (User, error) {
	return s.scanUser(s.pool.QueryRow(ctx, `
		SELECT u.id, u.first_name, u.last_name, u.display_name, u.name_norm, u.password_hash, u.role, u.avatar_data IS NOT NULL, u.created_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token=$1
	`, token))
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token=$1`, token)
	return err
}

func (s *Store) ListCategories(ctx context.Context) ([]Category, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, ico, description FROM categories ORDER BY sort_order`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Category
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Ico, &c.Description); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) UpdateCategoryDesc(ctx context.Context, id, desc string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE categories SET description=$2 WHERE id=$1`, id, desc)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CategoryExists(ctx context.Context, id string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM categories WHERE id=$1)`, id).Scan(&ok)
	return ok, err
}

func isUniqueViolation(err error) bool {
	var pgErr interface{ SQLState() string }
	return errors.As(err, &pgErr) && pgErr.SQLState() == "23505"
}
