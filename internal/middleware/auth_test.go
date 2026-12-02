package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const (
	goodToken = "good"
	testUser  = model.UserID("3f2b8c1e-5d47-4a9b-8e21-0c6f7a9d4b10")
)

type fakeParser struct{}

func (fakeParser) Parse(token string) (model.UserID, error) {
	if token != goodToken {
		return "", errors.New("invalid token")
	}

	return testUser, nil
}

func TestAuth(t *testing.T) {
	tests := []struct {
		name   string
		header string
		cookie string
		want   int
	}{
		{name: "без токена", want: http.StatusUnauthorized},
		{name: "заголовок Bearer", header: "Bearer " + goodToken, want: http.StatusOK},
		{name: "схема в другом регистре", header: "bearer " + goodToken, want: http.StatusOK},
		{name: "лишние пробелы", header: "  Bearer   " + goodToken + " ", want: http.StatusOK},
		{name: "заголовок без схемы", header: goodToken, want: http.StatusOK},
		{name: "cookie", cookie: goodToken, want: http.StatusOK},
		{name: "мусор в заголовке", header: "Bearer junk", want: http.StatusUnauthorized},
		{name: "только схема", header: "Bearer ", want: http.StatusUnauthorized},
		{name: "другая схема", header: "Basic " + goodToken, want: http.StatusUnauthorized},
		{name: "мусор в cookie", cookie: "junk", want: http.StatusUnauthorized},
		{name: "мусор в заголовке, верная cookie", header: "Bearer junk", cookie: goodToken, want: http.StatusOK},
		{name: "верный заголовок, мусор в cookie", header: "Bearer " + goodToken, cookie: "junk", want: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false

			h := Auth(fakeParser{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true

				id, ok := UserID(r.Context())
				assert.True(t, ok)
				assert.Equal(t, testUser, id)
			}))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}

			if tt.cookie != "" {
				req.AddCookie(&http.Cookie{Name: AuthCookieName, Value: tt.cookie})
			}

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			assert.Equal(t, tt.want, rec.Code)
			assert.Equal(t, tt.want == http.StatusOK, called)
			assert.Empty(t, rec.Body.String())
		})
	}
}

func TestUserIDWithoutAuth(t *testing.T) {
	id, ok := UserID(t.Context())

	assert.False(t, ok)
	assert.Empty(t, id)
}
