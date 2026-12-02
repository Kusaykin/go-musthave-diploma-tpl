package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const (
	sample = "unit-test"
	testID = model.UserID("3f2b8c1e-5d47-4a9b-8e21-0c6f7a9d4b10")
)

func newManager(t *testing.T, signing string) *Manager {
	t.Helper()

	m, err := NewManager(signing, time.Hour)
	require.NoError(t, err)

	return m
}

func signed(t *testing.T, method jwt.SigningMethod, signing any, claims jwt.RegisteredClaims) string {
	t.Helper()

	token, err := jwt.NewWithClaims(method, claims).SignedString(signing)
	require.NoError(t, err)

	return token
}

func tamper(token string) string {
	i := strings.LastIndex(token, ".") + 1

	replacement := "A"
	if token[i] == 'A' {
		replacement = "B"
	}

	return token[:i] + replacement + token[i+1:]
}

func validClaims() jwt.RegisteredClaims {
	return jwt.RegisteredClaims{
		Subject:   string(testID),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}
}

func TestIssueAndParse(t *testing.T) {
	m := newManager(t, sample)

	token, err := m.Issue(testID)
	require.NoError(t, err)

	id, err := m.Parse(token)
	require.NoError(t, err)
	assert.Equal(t, testID, id)
}

func TestNewManagerRejectsBadTTL(t *testing.T) {
	for _, ttl := range []time.Duration{0, -time.Second} {
		_, err := NewManager(sample, ttl)
		require.ErrorIs(t, err, errBadTTL)
	}
}

func TestTokenLifetime(t *testing.T) {
	m := newManager(t, sample)
	start := time.Now()
	m.now = func() time.Time { return start }

	token, err := m.Issue(testID)
	require.NoError(t, err)

	m.now = func() time.Time { return start.Add(time.Hour - time.Second) }
	_, err = m.Parse(token)
	require.NoError(t, err)

	m.now = func() time.Time { return start.Add(time.Hour + time.Second) }
	_, err = m.Parse(token)
	require.ErrorIs(t, err, ErrInvalidToken)
}

func TestSameSigningAcceptsTokens(t *testing.T) {
	token, err := newManager(t, sample).Issue(testID)
	require.NoError(t, err)

	id, err := newManager(t, sample).Parse(token)
	require.NoError(t, err)
	assert.Equal(t, testID, id)
}

func TestEmptySigningIsRandom(t *testing.T) {
	first := newManager(t, "")
	second := newManager(t, "")

	assert.Len(t, first.secret, generatedSecretSize)
	assert.NotEqual(t, first.secret, second.secret)

	token, err := first.Issue(testID)
	require.NoError(t, err)

	_, err = first.Parse(token)
	require.NoError(t, err)

	_, err = second.Parse(token)
	require.ErrorIs(t, err, ErrInvalidToken)
}

func TestParseRejects(t *testing.T) {
	m := newManager(t, sample)

	valid, err := m.Issue(testID)
	require.NoError(t, err)

	noExpiry := validClaims()
	noExpiry.ExpiresAt = nil

	noSubject := validClaims()
	noSubject.Subject = ""

	badSubject := validClaims()
	badSubject.Subject = "42"

	expired := validClaims()
	expired.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))

	tests := []struct {
		name  string
		token string
	}{
		{"пустая строка", ""},
		{"мусор", "not-a-token"},
		{"три части мусора", "a.b.c"},
		{"изменённая подпись", tamper(valid)},
		{"чужая подпись", signed(t, jwt.SigningMethodHS256, []byte("other"), validClaims())},
		{"без подписи (alg none)", signed(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, validClaims())},
		{"другой алгоритм", signed(t, jwt.SigningMethodHS512, []byte(sample), validClaims())},
		{"просрочен", signed(t, jwt.SigningMethodHS256, []byte(sample), expired)},
		{"нет срока действия", signed(t, jwt.SigningMethodHS256, []byte(sample), noExpiry)},
		{"нет идентификатора", signed(t, jwt.SigningMethodHS256, []byte(sample), noSubject)},
		{"идентификатор не UUID", signed(t, jwt.SigningMethodHS256, []byte(sample), badSubject)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, err := m.Parse(tt.token)

			require.ErrorIs(t, err, ErrInvalidToken)
			assert.Empty(t, id)
		})
	}
}
