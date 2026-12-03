package handler

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

func jsonRequest(body, contentType string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}

	return r
}

func TestReadJSON(t *testing.T) {
	var got model.Credentials

	err := readJSON(httptest.NewRecorder(),
		jsonRequest(`{"login": "alice", "password": "secret"}`, "application/json; charset=utf-8"), &got)

	require.NoError(t, err)
	assert.Equal(t, model.Credentials{Login: "alice", Password: "secret"}, got)
}

func TestReadJSONErrors(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		contentType string
		wantErr     error
	}{
		{"нет типа содержимого", `{}`, "", errContentType},
		{"другой тип содержимого", `{}`, "text/plain", errContentType},
		{"некорректный тип содержимого", `{}`, "application/json; charset", errContentType},
		{"пустое тело", ``, "application/json", nil},
		{"не JSON", `login=alice`, "application/json", nil},
		{"обрезанный JSON", `{"login": "alice"`, "application/json", nil},
		{"неверный тип поля", `{"login": 1}`, "application/json", nil},
		{"неизвестное поле", `{"login": "alice", "extra": 1}`, "application/json", nil},
		{"данные после значения", `{} {}`, "application/json", errTrailingData},
		{"мусор после значения", `{} x`, "application/json", errTrailingData},
		{"слишком большое тело", `{"login": "` + strings.Repeat("a", maxBodySize) + `"}`, "application/json", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got model.Credentials

			err := readJSON(httptest.NewRecorder(), jsonRequest(tt.body, tt.contentType), &got)

			require.Error(t, err)

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
			}
		})
	}
}

func TestReadBodyLimit(t *testing.T) {
	body, err := readBody(httptest.NewRecorder(), jsonRequest("12345678903", "text/plain"))
	require.NoError(t, err)
	assert.Equal(t, "12345678903", string(body))

	_, err = readBody(httptest.NewRecorder(), jsonRequest(strings.Repeat("1", maxBodySize+1), "text/plain"))

	var tooLarge *http.MaxBytesError
	assert.ErrorAs(t, err, &tooLarge)
}

func TestHasContentType(t *testing.T) {
	assert.True(t, hasContentType(jsonRequest("", "text/plain"), contentTypeText))
	assert.True(t, hasContentType(jsonRequest("", "text/plain; charset=utf-8"), contentTypeText))
	assert.True(t, hasContentType(jsonRequest("", "Text/Plain"), contentTypeText))
	assert.False(t, hasContentType(jsonRequest("", "application/json"), contentTypeText))
	assert.False(t, hasContentType(jsonRequest("", ""), contentTypeText))
}

func TestWriteJSON(t *testing.T) {
	h := New(zap.NewNop(), Services{}, 0)
	rec := httptest.NewRecorder()

	h.writeJSON(rec, http.StatusOK, model.Balance{Current: 50050, Withdrawn: 4200})

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.Equal(t, `{"current":500.5,"withdrawn":42}`, rec.Body.String())
}

func TestWriteJSONEncodeError(t *testing.T) {
	core, logs := observer.New(zap.ErrorLevel)
	h := New(zap.New(core), Services{}, 0)
	rec := httptest.NewRecorder()

	h.writeJSON(rec, http.StatusOK, make(chan int))

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Empty(t, rec.Body.String())
	assert.Equal(t, 1, logs.Len())
}

func TestInternalError(t *testing.T) {
	core, logs := observer.New(zap.ErrorLevel)
	h := New(zap.New(core), Services{}, 0)
	rec := httptest.NewRecorder()

	h.internalError(rec, "load balance", errors.New("db is down"))

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Empty(t, rec.Body.String(), "текст внутренней ошибки не отдаётся клиенту")
	require.Equal(t, 1, logs.Len())
	assert.Equal(t, "load balance", logs.All()[0].Message)
}

type brokenWriter struct {
	http.ResponseWriter
}

func (brokenWriter) Write([]byte) (int, error) {
	return 0, errors.New("connection reset")
}

func TestWriteJSONWriteError(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)
	h := New(zap.New(core), Services{}, 0)
	rec := httptest.NewRecorder()

	h.writeJSON(brokenWriter{rec}, http.StatusOK, model.Balance{})

	assert.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 1, logs.Len())
	assert.Equal(t, zap.WarnLevel, logs.All()[0].Level, "обрыв соединения — предупреждение, а не ошибка сервиса")
}
