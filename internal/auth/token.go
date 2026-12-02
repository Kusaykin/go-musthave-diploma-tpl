package auth

import (
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const (
	DefaultTokenTTL = 24 * time.Hour

	generatedSecretSize = 32
)

var (
	ErrInvalidToken = errors.New("auth: invalid token")

	errBadTTL = errors.New("auth: token ttl must be positive")
)

type Manager struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

func NewManager(secret string, ttl time.Duration) (*Manager, error) {
	if ttl <= 0 {
		return nil, errBadTTL
	}

	key := []byte(secret)

	if len(key) == 0 {
		key = make([]byte, generatedSecretSize)
		if _, err := rand.Read(key); err != nil {
			return nil, fmt.Errorf("generate signing key: %w", err)
		}
	}

	return &Manager{secret: key, ttl: ttl, now: time.Now}, nil
}

func (m *Manager) Issue(id model.UserID) (string, error) {
	now := m.now()

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   string(id),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(m.ttl)),
	})

	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}

	return signed, nil
}

func (m *Manager) Parse(token string) (model.UserID, error) {
	var claims jwt.RegisteredClaims

	_, err := jwt.ParseWithClaims(token, &claims,
		func(*jwt.Token) (any, error) { return m.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(m.now),
	)
	id := model.UserID(claims.Subject)

	if err != nil || !id.Valid() {
		return "", ErrInvalidToken
	}

	return id, nil
}
