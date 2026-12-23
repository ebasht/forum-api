package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Store) ListUsers(ctx context.Context) ([]UserView, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.display_name, u.role, CASE WHEN u.avatar_data IS NOT NULL THEN '1' ELSE '' END,
		       COALESCE(pc.cnt,0), COALESCE(tc.cnt,0), COALESCE(lc.cnt,0)
		FROM users u
		LEFT JOIN (
			SELECT author_id, COUNT(*) AS cnt FROM posts GROUP BY author_id
		) pc ON pc.author_id = u.id
		LEFT JOIN (
			SELECT author_id, COUNT(*) AS cnt FROM threads GROUP BY author_id
		) tc ON tc.author_id = u.id
		LEFT JOIN (
			SELECT p.author_id, COUNT(*) AS cnt
			FROM likes l JOIN posts p ON p.id = l.post_id
			GROUP BY p.author_id
		) lc ON lc.author_id = u.id
		ORDER BY u.display_name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserView
	for rows.Next() {
		var u UserView
		if err := rows.Scan(&u.ID, &u.Name, &u.Role, &u.Avatar, &u.Posts, &u.Threads, &u.Likes); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) UserViewByID(ctx context.Context, id int64) (UserView, error) {
	var u UserView
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.display_name, u.role, CASE WHEN u.avatar_data IS NOT NULL THEN '1' ELSE '' END,
		       COALESCE((SELECT COUNT(*) FROM posts WHERE author_id=u.id),0),
		       COALESCE((SELECT COUNT(*) FROM threads WHERE author_id=u.id),0),
		       COALESCE((SELECT COUNT(*) FROM likes l JOIN posts p ON p.id=l.post_id WHERE p.author_id=u.id),0)
		FROM users u WHERE u.id=$1
	`, id).Scan(&u.ID, &u.Name, &u.Role, &u.Avatar, &u.Posts, &u.Threads, &u.Likes)
	if errors.Is(err, pgx.ErrNoRows) {
		return UserView{}, ErrNotFound
	}
	return u, err
}

func (s *Store) SetUserRole(ctx context.Context, id int64, role string) error {
	if !ValidRole(role) {
		return fmt.Errorf("нет такой роли")
	}
	tag, err := s.pool.Exec(ctx, `UPDATE users SET role=$2 WHERE id=$1`, id, role)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetAvatar(ctx context.Context, id int64, data []byte, mime string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE users SET avatar_data=$2, avatar_mime=$3 WHERE id=$1`, id, data, mime)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) Avatar(ctx context.Context, id int64) ([]byte, string, error) {
	var data []byte
	var mime string
	err := s.pool.QueryRow(ctx, `SELECT avatar_data, COALESCE(avatar_mime,'image/jpeg') FROM users WHERE id=$1`, id).Scan(&data, &mime)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 {
		return nil, "", ErrNotFound
	}
	return data, mime, nil
}

func (s *Store) Stats(ctx context.Context) (threads, posts, users int, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM threads),
			(SELECT COUNT(*) FROM posts),
			(SELECT COUNT(*) FROM users)
	`).Scan(&threads, &posts, &users)
	return
}

func (s *Store) CategoryCounts(ctx context.Context, includeClassNews bool) (map[string]int, error) {
	q := `SELECT category_id, COUNT(*) FROM threads`
	if !includeClassNews {
		q += ` WHERE category_id <> 'class_news'`
	}
	q += ` GROUP BY category_id`
	rows, err := s.pool.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

type ThreadFilter struct {
	Cat          string
	AuthorID     int64
	Query        string
	IncludeClass bool
	WithPosts    bool
}

func (s *Store) ListThreads(ctx context.Context, f ThreadFilter) ([]Thread, error) {
	args := []any{}
	where := []string{"1=1"}
	if f.Cat != "" {
		args = append(args, f.Cat)
		where = append(where, fmt.Sprintf("t.category_id=$%d", len(args)))
	}
	if f.AuthorID != 0 {
		args = append(args, f.AuthorID)
		where = append(where, fmt.Sprintf("t.author_id=$%d", len(args)))
	}
	if !f.IncludeClass {
		where = append(where, "t.category_id <> 'class_news'")
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		args = append(args, "%"+strings.ToLower(q)+"%")
		where = append(where, fmt.Sprintf(`(
			LOWER(t.title) LIKE $%d OR EXISTS (
				SELECT 1 FROM posts px WHERE px.thread_id=t.id AND LOWER(px.body) LIKE $%d
			)
		)`, len(args), len(args)))
	}
	sql := `
		SELECT t.id, t.category_id, t.tag, t.title, u.display_name, t.pinned, t.closed, t.created_at,
		       COALESCE((SELECT MAX(p.created_at) FROM posts p WHERE p.thread_id=t.id), t.created_at),
		       COALESCE((SELECT COUNT(*) FROM posts p WHERE p.thread_id=t.id),0),
		       COALESCE((SELECT COUNT(*) FROM likes l JOIN posts p ON p.id=l.post_id WHERE p.thread_id=t.id),0)
		FROM threads t
		JOIN users u ON u.id = t.author_id
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY t.pinned DESC, COALESCE((SELECT MAX(p.created_at) FROM posts p WHERE p.thread_id=t.id), t.created_at) DESC
	`
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Thread
	for rows.Next() {
		th, err := scanThread(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, th)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if f.WithPosts {
		for i := range out {
			posts, err := s.ListPosts(ctx, out[i].ID)
			if err != nil {
				return nil, err
			}
			out[i].Posts = posts
		}
	}
	return out, nil
}

func (s *Store) ThreadByID(ctx context.Context, id int64) (Thread, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT t.id, t.category_id, t.tag, t.title, u.display_name, t.pinned, t.closed, t.created_at,
		       COALESCE((SELECT MAX(p.created_at) FROM posts p WHERE p.thread_id=t.id), t.created_at),
		       COALESCE((SELECT COUNT(*) FROM posts p WHERE p.thread_id=t.id),0),
		       COALESCE((SELECT COUNT(*) FROM likes l JOIN posts p ON p.id=l.post_id WHERE p.thread_id=t.id),0)
		FROM threads t
		JOIN users u ON u.id = t.author_id
		WHERE t.id=$1
	`, id)
	th, err := scanThread(row)
	if err != nil {
		return Thread{}, err
	}
	posts, err := s.ListPosts(ctx, id)
	if err != nil {
		return Thread{}, err
	}
	th.Posts = posts
	return th, nil
}

func scanThread(row pgx.Row) (Thread, error) {
	var th Thread
	var created, last time.Time
	err := row.Scan(&th.ID, &th.Cat, &th.Tag, &th.Title, &th.Author, &th.Pinned, &th.Closed, &created, &last, &th.PostCount, &th.LikeCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return Thread{}, ErrNotFound
	}
	if err != nil {
		return Thread{}, err
	}
	th.TS = created.UnixMilli()
	th.LastTS = last.UnixMilli()
	return th, nil
}

func (s *Store) ListPosts(ctx context.Context, threadID int64) ([]Post, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, u.display_name, p.body, p.created_at, p.edited
		FROM posts p
		JOIN users u ON u.id = p.author_id
		WHERE p.thread_id=$1
		ORDER BY p.created_at, p.id
	`, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var posts []Post
	ids := []int64{}
	for rows.Next() {
		var p Post
		var created time.Time
		if err := rows.Scan(&p.ID, &p.Author, &p.Text, &created, &p.Edited); err != nil {
			return nil, err
		}
		p.TS = created.UnixMilli()
		p.Likes = []string{}
		posts = append(posts, p)
		ids = append(ids, p.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return posts, nil
	}
	likeRows, err := s.pool.Query(ctx, `
		SELECT l.post_id, u.display_name
		FROM likes l
		JOIN users u ON u.id = l.user_id
		WHERE l.post_id = ANY($1)
		ORDER BY u.display_name
	`, ids)
	if err != nil {
		return nil, err
	}
	defer likeRows.Close()
	byPost := map[int64][]string{}
	for likeRows.Next() {
		var pid int64
		var name string
		if err := likeRows.Scan(&pid, &name); err != nil {
			return nil, err
		}
		byPost[pid] = append(byPost[pid], name)
	}
	if err := likeRows.Err(); err != nil {
		return nil, err
	}
	for i := range posts {
		if likedBy := byPost[posts[i].ID]; likedBy != nil {
			posts[i].Likes = likedBy
		}
	}
	return posts, nil
}

func (s *Store) CreateThread(ctx context.Context, cat, tag, title, text string, authorID int64) (Thread, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Thread{}, err
	}
	defer tx.Rollback(ctx)
	var threadID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO threads (category_id, tag, title, author_id)
		VALUES ($1,$2,$3,$4) RETURNING id
	`, cat, tag, title, authorID).Scan(&threadID); err != nil {
		return Thread{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO posts (thread_id, author_id, body) VALUES ($1,$2,$3)
	`, threadID, authorID, text); err != nil {
		return Thread{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Thread{}, err
	}
	return s.ThreadByID(ctx, threadID)
}

func (s *Store) SetThreadFlags(ctx context.Context, id int64, pinned, closed *bool) error {
	th, err := s.ThreadByID(ctx, id)
	if err != nil {
		return err
	}
	if pinned != nil {
		th.Pinned = *pinned
	}
	if closed != nil {
		th.Closed = *closed
	}
	_, err = s.pool.Exec(ctx, `UPDATE threads SET pinned=$2, closed=$3 WHERE id=$1`, id, th.Pinned, th.Closed)
	return err
}

func (s *Store) DeleteThread(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM threads WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AddPost(ctx context.Context, threadID, authorID int64, text string) (Post, error) {
	th, err := s.ThreadByID(ctx, threadID)
	if err != nil {
		return Post{}, err
	}
	if th.Closed {
		return Post{}, fmt.Errorf("тема закрыта")
	}
	var p Post
	var created time.Time
	err = s.pool.QueryRow(ctx, `
		INSERT INTO posts (thread_id, author_id, body)
		VALUES ($1,$2,$3)
		RETURNING id, created_at, edited
	`, threadID, authorID, text).Scan(&p.ID, &created, &p.Edited)
	if err != nil {
		return Post{}, err
	}
	u, err := s.UserByID(ctx, authorID)
	if err != nil {
		return Post{}, err
	}
	p.Author = u.DisplayName
	p.Text = text
	p.TS = created.UnixMilli()
	p.Likes = []string{}
	return p, nil
}

type PostRecord struct {
	ID       int64
	ThreadID int64
	AuthorID int64
	Author   string
	Text     string
	Cat      string
}

func (s *Store) PostByID(ctx context.Context, id int64) (PostRecord, error) {
	var p PostRecord
	err := s.pool.QueryRow(ctx, `
		SELECT p.id, p.thread_id, p.author_id, u.display_name, p.body, t.category_id
		FROM posts p
		JOIN users u ON u.id = p.author_id
		JOIN threads t ON t.id = p.thread_id
		WHERE p.id=$1
	`, id).Scan(&p.ID, &p.ThreadID, &p.AuthorID, &p.Author, &p.Text, &p.Cat)
	if errors.Is(err, pgx.ErrNoRows) {
		return PostRecord{}, ErrNotFound
	}
	return p, err
}

func (s *Store) UpdatePost(ctx context.Context, id int64, text string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE posts SET body=$2, edited=true WHERE id=$1`, id, text)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeletePost(ctx context.Context, id int64) (threadID int64, threadDeleted bool, cat string, err error) {
	p, err := s.PostByID(ctx, id)
	if err != nil {
		return 0, false, "", err
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM posts WHERE id=$1`, id); err != nil {
		return 0, false, "", err
	}
	var left int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM posts WHERE thread_id=$1`, p.ThreadID).Scan(&left); err != nil {
		return 0, false, "", err
	}
	if left == 0 {
		if _, err := s.pool.Exec(ctx, `DELETE FROM threads WHERE id=$1`, p.ThreadID); err != nil {
			return 0, false, "", err
		}
		return p.ThreadID, true, p.Cat, nil
	}
	return p.ThreadID, false, p.Cat, nil
}

func (s *Store) ToggleLike(ctx context.Context, postID, userID int64) (bool, error) {
	if _, err := s.PostByID(ctx, postID); err != nil {
		return false, err
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM likes WHERE post_id=$1 AND user_id=$2`, postID, userID)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() > 0 {
		return false, nil
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO likes (post_id, user_id) VALUES ($1,$2)`, postID, userID)
	return true, err
}

func (s *Store) WipeThreads(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM threads`)
	return err
}
