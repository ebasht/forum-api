package store

import "time"

type User struct {
	ID           int64
	FirstName    string
	LastName     string
	DisplayName  string
	NameNorm     string
	PasswordHash string
	Role         string
	HasAvatar    bool
	CreatedAt    time.Time
}

type Category struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Ico         string `json:"ico"`
	Description string `json:"desc"`
}

type Post struct {
	ID     int64    `json:"id"`
	Author string   `json:"author"`
	Text   string   `json:"text"`
	TS     int64    `json:"ts"`
	Edited bool     `json:"edited"`
	Likes  []string `json:"likes"`
}

type Thread struct {
	ID        int64  `json:"id"`
	Cat       string `json:"cat"`
	Tag       string `json:"tag"`
	Title     string `json:"title"`
	Author    string `json:"author"`
	Pinned    bool   `json:"pinned"`
	Closed    bool   `json:"closed"`
	TS        int64  `json:"ts"`
	LastTS    int64  `json:"lastTs"`
	PostCount int    `json:"postCount"`
	LikeCount int    `json:"likeCount"`
	Posts     []Post `json:"posts,omitempty"`
}

type UserView struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	Avatar  string `json:"avatar"`
	Posts   int    `json:"posts"`
	Threads int    `json:"threads"`
	Likes   int    `json:"likes"`
}

func IsHeadRole(role string) bool {
	return role == "head" || role == "teacher" || role == "admin"
}

func ValidRole(role string) bool {
	switch role {
	case "student", "head", "teacher", "admin":
		return true
	default:
		return false
	}
}
