package model

type UserID string

type User struct {
	ID           UserID
	Login        string
	PasswordHash string
}

type Credentials struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}
