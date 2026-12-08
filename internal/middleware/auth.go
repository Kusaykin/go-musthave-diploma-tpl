package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const (
	AuthCookieName = "gophermart_token"

	bearerPrefix = "Bearer "
)

type TokenParser interface {
	Parse(token string) (model.UserID, error)
}

type userIDKey struct{}

func Auth(tokens TokenParser) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, token := range requestTokens(r) {
				id, err := tokens.Parse(token)
				if err != nil {
					continue
				}

				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userIDKey{}, id)))

				return
			}

			w.WriteHeader(http.StatusUnauthorized)
		})
	}
}

func UserID(ctx context.Context) (model.UserID, bool) {
	id, ok := ctx.Value(userIDKey{}).(model.UserID)

	return id, ok && id != ""
}

func requestTokens(r *http.Request) []string {
	var tokens []string

	if header := strings.TrimSpace(r.Header.Get("Authorization")); header != "" {
		if len(header) > len(bearerPrefix) && strings.EqualFold(header[:len(bearerPrefix)], bearerPrefix) {
			header = strings.TrimSpace(header[len(bearerPrefix):])
		}

		tokens = append(tokens, header)
	}

	if cookie, err := r.Cookie(AuthCookieName); err == nil && cookie.Value != "" {
		tokens = append(tokens, cookie.Value)
	}

	return tokens
}
