package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"forum/internal/avatar"
	"forum/internal/names"
	"forum/internal/store"
)

type Server struct {
	store *store.Store
}

func New(st *store.Store) *Server {
	return &Server{store: st}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.health)
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("GET /api/bootstrap", s.bootstrap)
	mux.HandleFunc("GET /api/threads", s.listThreads)
	mux.HandleFunc("GET /api/threads/{id}", s.getThread)
	mux.HandleFunc("POST /api/threads", s.createThread)
	mux.HandleFunc("PATCH /api/threads/{id}", s.patchThread)
	mux.HandleFunc("DELETE /api/threads/{id}", s.deleteThread)
	mux.HandleFunc("POST /api/threads/{id}/posts", s.createPost)
	mux.HandleFunc("PATCH /api/posts/{id}", s.patchPost)
	mux.HandleFunc("DELETE /api/posts/{id}", s.deletePost)
	mux.HandleFunc("POST /api/posts/{id}/like", s.likePost)
	mux.HandleFunc("GET /api/users", s.listUsers)
	mux.HandleFunc("GET /api/users/{id}", s.getUser)
	mux.HandleFunc("POST /api/users", s.createUser)
	mux.HandleFunc("DELETE /api/users/{id}", s.deleteUser)
	mux.HandleFunc("PATCH /api/users/{id}/role", s.patchRole)
	mux.HandleFunc("POST /api/users/{id}/avatar", s.setAvatar)
	mux.HandleFunc("GET /api/avatars/{id}", s.getAvatar)
	mux.HandleFunc("PATCH /api/categories/{id}", s.patchCategory)
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("POST /api/admin/wipe-threads", s.wipeThreads)
	return s.cors(mux)
}

type ctxKey int

const userKey ctxKey = 1

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) currentUser(r *http.Request) *store.User {
	h := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || token == "" {
		return nil
	}
	u, err := s.store.UserByToken(r.Context(), token)
	if err != nil {
		return nil
	}
	return &u
}

func (s *Server) requireUser(w http.ResponseWriter, r *http.Request) *store.User {
	u := s.currentUser(r)
	if u == nil {
		writeErr(w, http.StatusUnauthorized, "нужно войти")
		return nil
	}
	return u
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный запрос")
		return
	}
	_, _, _, norm, err := names.Split(in.Name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(in.Password) == "" {
		writeErr(w, http.StatusBadRequest, "введите пароль")
		return
	}
	u, err := s.store.UserByNorm(r.Context(), norm)
	if err != nil || !store.CheckPassword(u.PasswordHash, in.Password) {
		writeErr(w, http.StatusUnauthorized, "неверное имя или пароль")
		return
	}
	token, err := randomToken()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "не удалось создать сессию")
		return
	}
	if err := s.store.CreateSession(r.Context(), u.ID, token); err != nil {
		writeErr(w, http.StatusInternalServerError, "не удалось создать сессию")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": token,
		"user":  s.userJSON(u),
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	h := r.Header.Get("Authorization")
	if token, ok := strings.CutPrefix(h, "Bearer "); ok && token != "" {
		_ = s.store.DeleteSession(r.Context(), token)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if u == nil {
		writeJSON(w, http.StatusOK, map[string]any{"user": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": s.userJSON(*u)})
}

func (s *Server) bootstrap(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	cats, err := s.store.ListCategories(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка базы")
		return
	}
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка базы")
		return
	}
	includeClass := u != nil && store.IsHeadRole(u.Role)
	counts, err := s.store.CategoryCounts(r.Context(), includeClass)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка базы")
		return
	}
	threads, posts, nUsers, err := s.store.Stats(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка базы")
		return
	}
	if !includeClass {
		filtered := cats[:0]
		for _, c := range cats {
			if c.ID == "class_news" {
				continue
			}
			filtered = append(filtered, c)
		}
		cats = filtered
	}
	for i := range users {
		users[i].Avatar = s.avatarURL(users[i].ID, users[i].Avatar != "")
	}
	var me any
	if u != nil {
		me = s.userJSON(*u)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"me":         me,
		"categories": cats,
		"users":      users,
		"counts":     counts,
		"stats": map[string]int{
			"threads": threads,
			"posts":   posts,
			"users":   nUsers,
		},
	})
}

func (s *Server) listThreads(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	cat := r.URL.Query().Get("cat")
	if cat == "class_news" && (u == nil || !store.IsHeadRole(u.Role)) {
		writeErr(w, http.StatusForbidden, "раздел только для старосты и классного руководителя")
		return
	}
	f := store.ThreadFilter{
		Cat:          cat,
		IncludeClass: u != nil && store.IsHeadRole(u.Role),
		WithPosts:    r.URL.Query().Get("posts") == "1",
	}
	if r.URL.Query().Get("mine") == "1" {
		if u == nil {
			writeErr(w, http.StatusUnauthorized, "нужно войти")
			return
		}
		f.AuthorID = u.ID
	}
	list, err := s.store.ListThreads(r.Context(), f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка базы")
		return
	}
	if list == nil {
		list = []store.Thread{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) getThread(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный id")
		return
	}
	th, err := s.store.ThreadByID(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	u := s.currentUser(r)
	if th.Cat == "class_news" && (u == nil || !store.IsHeadRole(u.Role)) {
		writeErr(w, http.StatusForbidden, "раздел только для старосты и классного руководителя")
		return
	}
	writeJSON(w, http.StatusOK, th)
}

func (s *Server) createThread(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	var in struct {
		Cat   string `json:"cat"`
		Tag   string `json:"tag"`
		Title string `json:"title"`
		Text  string `json:"text"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный запрос")
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Text = strings.TrimSpace(in.Text)
	in.Tag = strings.TrimSpace(in.Tag)
	if len([]rune(in.Title)) < 3 {
		writeErr(w, http.StatusBadRequest, "короткий заголовок")
		return
	}
	if len([]rune(in.Text)) < 3 {
		writeErr(w, http.StatusBadRequest, "короткий текст")
		return
	}
	ok, err := s.store.CategoryExists(r.Context(), in.Cat)
	if err != nil || !ok {
		writeErr(w, http.StatusBadRequest, "нет такого раздела")
		return
	}
	if in.Cat == "news" && u.Role != "admin" {
		writeErr(w, http.StatusForbidden, "новости создаёт только админ")
		return
	}
	if in.Cat == "class_news" && !store.IsHeadRole(u.Role) {
		writeErr(w, http.StatusForbidden, "раздел только для старосты и классного руководителя")
		return
	}
	if in.Tag == "" {
		in.Tag = "Обсуждение"
	}
	th, err := s.store.CreateThread(r.Context(), in.Cat, in.Tag, in.Title, in.Text, u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "не удалось создать тему")
		return
	}
	writeJSON(w, http.StatusCreated, th)
}

func (s *Server) patchThread(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	if !store.IsHeadRole(u.Role) {
		writeErr(w, http.StatusForbidden, "недостаточно прав")
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный id")
		return
	}
	var in struct {
		Pinned *bool `json:"pinned"`
		Closed *bool `json:"closed"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный запрос")
		return
	}
	if err := s.store.SetThreadFlags(r.Context(), id, in.Pinned, in.Closed); err != nil {
		writeStoreErr(w, err)
		return
	}
	th, err := s.store.ThreadByID(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, th)
}

func (s *Server) deleteThread(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	if !store.IsHeadRole(u.Role) {
		writeErr(w, http.StatusForbidden, "недостаточно прав")
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный id")
		return
	}
	if err := s.store.DeleteThread(r.Context(), id); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) createPost(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный id")
		return
	}
	th, err := s.store.ThreadByID(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if th.Cat == "class_news" && !store.IsHeadRole(u.Role) {
		writeErr(w, http.StatusForbidden, "раздел только для старосты и классного руководителя")
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный запрос")
		return
	}
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" {
		writeErr(w, http.StatusBadRequest, "пустое сообщение")
		return
	}
	p, err := s.store.AddPost(r.Context(), id, u.ID, in.Text)
	if err != nil {
		if err.Error() == "тема закрыта" {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) patchPost(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный id")
		return
	}
	p, err := s.store.PostByID(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if p.Cat == "class_news" && !store.IsHeadRole(u.Role) {
		writeErr(w, http.StatusForbidden, "недостаточно прав")
		return
	}
	if u.Role != "admin" && !store.IsHeadRole(u.Role) && p.AuthorID != u.ID {
		writeErr(w, http.StatusForbidden, "можно править только свои сообщения")
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный запрос")
		return
	}
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" {
		writeErr(w, http.StatusBadRequest, "пустое сообщение")
		return
	}
	if err := s.store.UpdatePost(r.Context(), id, in.Text); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deletePost(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный id")
		return
	}
	p, err := s.store.PostByID(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if u.Role != "admin" && !store.IsHeadRole(u.Role) && p.AuthorID != u.ID {
		writeErr(w, http.StatusForbidden, "можно удалять только свои сообщения")
		return
	}
	threadID, deleted, cat, err := s.store.DeletePost(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"threadId":      threadID,
		"threadDeleted": deleted,
		"cat":           cat,
	})
}

func (s *Server) likePost(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный id")
		return
	}
	p, err := s.store.PostByID(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if p.Cat == "class_news" && !store.IsHeadRole(u.Role) {
		writeErr(w, http.StatusForbidden, "недостаточно прав")
		return
	}
	liked, err := s.store.ToggleLike(r.Context(), id, u.ID)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"liked": liked})
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка базы")
		return
	}
	for i := range users {
		users[i].Avatar = s.avatarURL(users[i].ID, users[i].Avatar != "")
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный id")
		return
	}
	u, err := s.store.UserViewByID(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	u.Avatar = s.avatarURL(u.ID, u.Avatar != "")
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	if u.Role != "admin" {
		writeErr(w, http.StatusForbidden, "только администратор")
		return
	}
	var in struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный запрос")
		return
	}
	created, err := s.store.CreateUser(r.Context(), in.Name, in.Password, in.Role)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeErr(w, http.StatusConflict, "такой пользователь уже есть")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, s.userJSON(created))
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	if u.Role != "admin" {
		writeErr(w, http.StatusForbidden, "только администратор")
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный id")
		return
	}
	if id == u.ID {
		writeErr(w, http.StatusBadRequest, "нельзя удалить себя")
		return
	}
	if err := s.store.DeleteUser(r.Context(), id); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) patchRole(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	if u.Role != "admin" {
		writeErr(w, http.StatusForbidden, "только администратор")
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный id")
		return
	}
	target, err := s.store.UserByID(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if target.Role == "admin" && target.ID == u.ID {
		writeErr(w, http.StatusBadRequest, "нельзя снять роль с себя")
		return
	}
	var in struct {
		Role string `json:"role"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный запрос")
		return
	}
	if in.Role == "" || in.Role == "guest" {
		in.Role = "student"
	}
	if err := s.store.SetUserRole(r.Context(), id, in.Role); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) setAvatar(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный id")
		return
	}
	if u.Role != "admin" && u.ID != id {
		writeErr(w, http.StatusForbidden, "можно менять только свою аватарку")
		return
	}
	if _, err := s.store.UserByID(r.Context(), id); err != nil {
		writeStoreErr(w, err)
		return
	}
	var in struct {
		Avatar string `json:"avatar"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный запрос")
		return
	}
	raw, err := decodeDataURL(in.Avatar)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	compressed, mime, err := avatar.Compress(raw)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.SetAvatar(r.Context(), id, compressed, mime); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"avatar": s.avatarURL(id, true)})
}

func (s *Server) getAvatar(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	data, mime, err := s.store.Avatar(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) patchCategory(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	if u.Role != "admin" {
		writeErr(w, http.StatusForbidden, "только администратор")
		return
	}
	id := r.PathValue("id")
	var in struct {
		Desc string `json:"desc"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "некорректный запрос")
		return
	}
	if err := s.store.UpdateCategoryDesc(r.Context(), id, strings.TrimSpace(in.Desc)); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	list, err := s.store.ListThreads(r.Context(), store.ThreadFilter{
		Query:        q,
		IncludeClass: u != nil && store.IsHeadRole(u.Role),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка базы")
		return
	}
	if list == nil {
		list = []store.Thread{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) wipeThreads(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	if u.Role != "admin" {
		writeErr(w, http.StatusForbidden, "только администратор")
		return
	}
	if err := s.store.WipeThreads(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, "не удалось очистить форум")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) userJSON(u store.User) map[string]any {
	return map[string]any{
		"id":     u.ID,
		"name":   u.DisplayName,
		"role":   u.Role,
		"avatar": s.avatarURL(u.ID, u.HasAvatar),
	}
}

func (s *Server) avatarURL(id int64, hasAvatar bool) string {
	if !hasAvatar {
		return ""
	}
	return "/api/avatars/" + strconv.FormatInt(id, 10)
}

func decodeDataURL(s string) ([]byte, error) {
	if !strings.HasPrefix(s, "data:image/") {
		return nil, fmt.Errorf("нужна картинка")
	}
	_, data, ok := strings.Cut(s, ",")
	if !ok {
		return nil, fmt.Errorf("нужна картинка")
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, fmt.Errorf("нужна картинка")
	}
	if len(raw) == 0 || len(raw) > avatar.MaxInput {
		return nil, fmt.Errorf("картинка слишком большая")
	}
	return raw, nil
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func pathID(r *http.Request, key string) (int64, error) {
	return strconv.ParseInt(r.PathValue(key), 10, 64)
}

func readJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 3_000_000))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeStoreErr(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "не найдено")
		return
	}
	log.Printf("store error: %v", err)
	writeErr(w, http.StatusInternalServerError, "ошибка базы")
}
