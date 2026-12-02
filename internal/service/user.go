package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const (
	maxLoginBytes    = 255
	maxPasswordBytes = 72
)

type UserStore interface {
	CreateUser(ctx context.Context, login, passwordHash string) (model.UserID, error)
	UserByLogin(ctx context.Context, login string) (model.User, error)
}

type PasswordHasher interface {
	Hash(password string) (string, error)
	Check(hash, password string) bool
}

type TokenIssuer interface {
	Issue(id model.UserID) (string, error)
}

type Users struct {
	store     UserStore
	hasher    PasswordHasher
	tokens    TokenIssuer
	dummyHash string
}

func NewUsers(store UserStore, hasher PasswordHasher, tokens TokenIssuer) (*Users, error) {
	dummy, err := hasher.Hash("gophermart")
	if err != nil {
		return nil, fmt.Errorf("users service: %w", err)
	}

	return &Users{store: store, hasher: hasher, tokens: tokens, dummyHash: dummy}, nil
}

func (s *Users) Register(ctx context.Context, cred model.Credentials) (string, error) {
	if err := validateCredentials(cred); err != nil {
		return "", err
	}

	hash, err := s.hasher.Hash(cred.Password)
	if err != nil {
		return "", fmt.Errorf("register: %w", err)
	}

	id, err := s.store.CreateUser(ctx, cred.Login, hash)
	if err != nil {
		return "", wrapUnlessDomain("register", err, model.ErrLoginTaken)
	}

	return s.issue("register", id)
}

func (s *Users) Login(ctx context.Context, cred model.Credentials) (string, error) {
	if err := validateCredentials(cred); err != nil {
		return "", err
	}

	user, err := s.store.UserByLogin(ctx, cred.Login)
	if errors.Is(err, model.ErrUserNotFound) {
		s.hasher.Check(s.dummyHash, cred.Password)

		return "", model.ErrInvalidCredentials
	}

	if err != nil {
		return "", fmt.Errorf("login: %w", err)
	}

	if !s.hasher.Check(user.PasswordHash, cred.Password) {
		return "", model.ErrInvalidCredentials
	}

	return s.issue("login", user.ID)
}

func (s *Users) issue(op string, id model.UserID) (string, error) {
	token, err := s.tokens.Issue(id)
	if err != nil {
		return "", fmt.Errorf("%s: %w", op, err)
	}

	return token, nil
}

func validateCredentials(cred model.Credentials) error {
	if cred.Login == "" || cred.Password == "" || strings.TrimSpace(cred.Login) != cred.Login ||
		len(cred.Login) > maxLoginBytes || len(cred.Password) > maxPasswordBytes {
		return model.ErrCredentialsFormat
	}

	return nil
}

func wrapUnlessDomain(op string, err error, domain ...error) error {
	for _, d := range domain {
		if errors.Is(err, d) {
			return err
		}
	}

	return fmt.Errorf("%s: %w", op, err)
}
