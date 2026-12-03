package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const aliceID = model.UserID("3f2b8c1e-5d47-4a9b-8e21-0c6f7a9d4b10")

var errBoom = errors.New("boom")

type fakeStore struct {
	users     map[string]model.User
	createErr error
	findErr   error
	created   int
}

func (f *fakeStore) CreateUser(_ context.Context, login, hash string) (model.UserID, error) {
	if f.createErr != nil {
		return "", f.createErr
	}

	if _, ok := f.users[login]; ok {
		return "", model.ErrLoginTaken
	}

	if f.users == nil {
		f.users = map[string]model.User{}
	}

	f.created++
	f.users[login] = model.User{ID: aliceID, Login: login, PasswordHash: hash}

	return aliceID, nil
}

func (f *fakeStore) UserByLogin(_ context.Context, login string) (model.User, error) {
	if f.findErr != nil {
		return model.User{}, f.findErr
	}

	user, ok := f.users[login]
	if !ok {
		return model.User{}, model.ErrUserNotFound
	}

	return user, nil
}

type fakeHasher struct {
	hashErr error
	checks  []string
}

func (f *fakeHasher) Hash(value string) (string, error) {
	if f.hashErr != nil {
		return "", f.hashErr
	}

	return "hashed:" + value, nil
}

func (f *fakeHasher) Check(hash, value string) bool {
	f.checks = append(f.checks, hash)

	return hash == "hashed:"+value
}

type fakeTokens struct {
	err error
}

func (f fakeTokens) Issue(id model.UserID) (string, error) {
	if f.err != nil {
		return "", f.err
	}

	return "token-for-" + string(id), nil
}

func newUsers(t *testing.T, store *fakeStore, hasher *fakeHasher, tokens fakeTokens) *Users {
	t.Helper()

	s, err := NewUsers(store, hasher, tokens)
	require.NoError(t, err)

	return s
}

func cred(login, pass string) model.Credentials {
	return model.Credentials{Login: login, Password: pass}
}

func TestNewUsersFailsWithoutHasher(t *testing.T) {
	_, err := NewUsers(&fakeStore{}, &fakeHasher{hashErr: errBoom}, fakeTokens{})

	require.ErrorIs(t, err, errBoom)
}

func TestRegister(t *testing.T) {
	store := &fakeStore{}
	s := newUsers(t, store, &fakeHasher{}, fakeTokens{})

	token, err := s.Register(t.Context(), cred("alice", "qwerty"))

	require.NoError(t, err)
	assert.Equal(t, "token-for-"+string(aliceID), token)
	assert.Equal(t, "hashed:qwerty", store.users["alice"].PasswordHash, "в хранилище уходит хеш, а не пароль")
}

func TestRegisterLoginTaken(t *testing.T) {
	store := &fakeStore{}
	s := newUsers(t, store, &fakeHasher{}, fakeTokens{})

	_, err := s.Register(t.Context(), cred("alice", "qwerty"))
	require.NoError(t, err)

	token, err := s.Register(t.Context(), cred("alice", "other"))

	require.ErrorIs(t, err, model.ErrLoginTaken)
	assert.Empty(t, token)
	assert.Equal(t, 1, store.created)
}

func TestCredentialsFormat(t *testing.T) {
	tests := []struct {
		name string
		cred model.Credentials
	}{
		{"пустой логин", cred("", "qwerty")},
		{"пустой пароль", cred("alice", "")},
		{"оба пусты", cred("", "")},
		{"логин из пробелов", cred("   ", "qwerty")},
		{"пробел перед логином", cred(" alice", "qwerty")},
		{"пробел после логина", cred("alice ", "qwerty")},
		{"перевод строки после логина", cred("alice\n", "qwerty")},
		{"логин длиннее 255 байт", cred(strings.Repeat("a", 256), "qwerty")},
		{"пароль длиннее 72 байт", cred("alice", strings.Repeat("a", 73))},
		{"пароль длиннее 72 байт в UTF-8", cred("alice", strings.Repeat("я", 37))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			hasher := &fakeHasher{}
			s := newUsers(t, store, hasher, fakeTokens{})

			_, err := s.Register(t.Context(), tt.cred)
			require.ErrorIs(t, err, model.ErrCredentialsFormat)

			_, err = s.Login(t.Context(), tt.cred)
			require.ErrorIs(t, err, model.ErrCredentialsFormat)

			assert.Zero(t, store.created)
			assert.Empty(t, hasher.checks)
		})
	}
}

func TestLoginWithInnerSpaceIsAllowed(t *testing.T) {
	s := newUsers(t, &fakeStore{}, &fakeHasher{}, fakeTokens{})

	_, err := s.Register(t.Context(), cred("alice smith", " qwerty "))

	require.NoError(t, err)
}

func TestCredentialsAtLimits(t *testing.T) {
	s := newUsers(t, &fakeStore{}, &fakeHasher{}, fakeTokens{})

	_, err := s.Register(t.Context(), cred(strings.Repeat("a", 255), strings.Repeat("b", 72)))

	require.NoError(t, err)
}

func TestRegisterInternalErrors(t *testing.T) {
	tests := []struct {
		name   string
		store  *fakeStore
		hasher *fakeHasher
		tokens fakeTokens
	}{
		{"хранилище", &fakeStore{createErr: errBoom}, &fakeHasher{}, fakeTokens{}},
		{"выпуск токена", &fakeStore{}, &fakeHasher{}, fakeTokens{err: errBoom}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newUsers(t, tt.store, tt.hasher, tt.tokens)

			_, err := s.Register(t.Context(), cred("alice", "qwerty"))

			require.ErrorIs(t, err, errBoom)
			assert.NotErrorIs(t, err, model.ErrLoginTaken)
		})
	}
}

func TestRegisterHashError(t *testing.T) {
	hasher := &fakeHasher{}
	s := newUsers(t, &fakeStore{}, hasher, fakeTokens{})
	hasher.hashErr = errBoom

	_, err := s.Register(t.Context(), cred("alice", "qwerty"))

	require.ErrorIs(t, err, errBoom)
}

func TestLogin(t *testing.T) {
	s := newUsers(t, &fakeStore{}, &fakeHasher{}, fakeTokens{})

	_, err := s.Register(t.Context(), cred("alice", "qwerty"))
	require.NoError(t, err)

	token, err := s.Login(t.Context(), cred("alice", "qwerty"))

	require.NoError(t, err)
	assert.Equal(t, "token-for-"+string(aliceID), token)
}

func TestLoginRejectsWithSameError(t *testing.T) {
	hasher := &fakeHasher{}
	s := newUsers(t, &fakeStore{}, hasher, fakeTokens{})

	_, err := s.Register(t.Context(), cred("alice", "qwerty"))
	require.NoError(t, err)

	_, wrongValue := s.Login(t.Context(), cred("alice", "other"))
	_, unknownLogin := s.Login(t.Context(), cred("bob", "qwerty"))

	require.ErrorIs(t, wrongValue, model.ErrInvalidCredentials)
	require.ErrorIs(t, unknownLogin, model.ErrInvalidCredentials)
	assert.Equal(t, wrongValue.Error(), unknownLogin.Error())

	require.Len(t, hasher.checks, 2, "для неизвестного логина сверка тоже выполняется")
	assert.Equal(t, s.dummyHash, hasher.checks[1])
}

func TestLoginInternalErrors(t *testing.T) {
	t.Run("хранилище", func(t *testing.T) {
		s := newUsers(t, &fakeStore{findErr: errBoom}, &fakeHasher{}, fakeTokens{})

		_, err := s.Login(t.Context(), cred("alice", "qwerty"))

		require.ErrorIs(t, err, errBoom)
		assert.NotErrorIs(t, err, model.ErrInvalidCredentials)
	})

	t.Run("выпуск токена", func(t *testing.T) {
		store := &fakeStore{users: map[string]model.User{
			"alice": {ID: aliceID, Login: "alice", PasswordHash: "hashed:qwerty"},
		}}
		s := newUsers(t, store, &fakeHasher{}, fakeTokens{err: errBoom})

		_, err := s.Login(t.Context(), cred("alice", "qwerty"))

		require.ErrorIs(t, err, errBoom)
	})
}
