package auth

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func fastHasher() Hasher {
	return Hasher{cost: bcrypt.MinCost}
}

func TestNewHasherUsesDefaultCost(t *testing.T) {
	assert.Equal(t, bcrypt.DefaultCost, NewHasher().cost)
}

func TestHashAndCheck(t *testing.T) {
	h := fastHasher()

	hash, err := h.Hash("correct horse")
	require.NoError(t, err)

	assert.NotContains(t, hash, "correct horse")
	assert.True(t, h.Check(hash, "correct horse"))
	assert.False(t, h.Check(hash, "wrong horse"))
	assert.False(t, h.Check(hash, ""))
	assert.False(t, h.Check("not-a-hash", "correct horse"))
	assert.False(t, h.Check("", "correct horse"))
}

func TestHashIsSalted(t *testing.T) {
	h := fastHasher()

	first, err := h.Hash("same")
	require.NoError(t, err)

	second, err := h.Hash("same")
	require.NoError(t, err)

	assert.NotEqual(t, first, second)
	assert.True(t, h.Check(first, "same"))
	assert.True(t, h.Check(second, "same"))
}

func TestHashStoresCost(t *testing.T) {
	hash, err := fastHasher().Hash("same")
	require.NoError(t, err)

	cost, err := bcrypt.Cost([]byte(hash))
	require.NoError(t, err)
	assert.Equal(t, bcrypt.MinCost, cost)

	assert.True(t, NewHasher().Check(hash, "same"), "стоимость берётся из хеша, а не из настроек")
}

func TestHashLength(t *testing.T) {
	h := fastHasher()

	_, err := h.Hash(strings.Repeat("a", 72))
	require.NoError(t, err)

	_, err = h.Hash(strings.Repeat("a", 73))
	require.ErrorIs(t, err, ErrPasswordTooLong)
}

func TestHashInvalidCost(t *testing.T) {
	_, err := Hasher{cost: bcrypt.MaxCost + 1}.Hash("a")

	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrPasswordTooLong)
}
