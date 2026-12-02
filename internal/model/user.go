package model

import "regexp"

type UserID string

var userIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (id UserID) Valid() bool {
	return userIDPattern.MatchString(string(id))
}

type User struct {
	ID           UserID
	Login        string
	PasswordHash string
}

type Credentials struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}
