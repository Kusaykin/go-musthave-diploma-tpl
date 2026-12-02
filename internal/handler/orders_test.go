package handler

import (
	"bytes"
	"compress/gzip"
	"context"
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

type uploadCall struct {
	userID model.UserID
	number string
}

type fakeOrders struct {
	err   error
	calls []uploadCall
}

func (f *fakeOrders) Upload(_ context.Context, userID model.UserID, number string) error {
	f.calls = append(f.calls, uploadCall{userID, number})

	return f.err
}

func uploadRequest(body, contentType string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/api/user/orders", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+goodToken)

	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	return req
}

func TestUploadOrder(t *testing.T) {
	const number = "12345678903"

	tests := []struct {
		name        string
		body        string
		contentType string
		err         error
		want        int
		wantNumber  string
	}{
		{name: "новый номер", body: number, contentType: "text/plain", want: http.StatusAccepted, wantNumber: number},
		{name: "тип с параметрами", body: number, contentType: "text/plain; charset=utf-8", want: http.StatusAccepted, wantNumber: number},
		{name: "перевод строки в конце", body: number + "\n", contentType: "text/plain", want: http.StatusAccepted, wantNumber: number},
		{name: "пробелы по краям", body: " \t" + number + "\r\n ", contentType: "text/plain", want: http.StatusAccepted, wantNumber: number},
		{
			name: "уже загружен этим пользователем", body: number, contentType: "text/plain",
			err: model.ErrOrderOwnedByUser, want: http.StatusOK, wantNumber: number,
		},
		{
			name: "уже загружен другим пользователем", body: number, contentType: "text/plain",
			err: model.ErrOrderOwnedByAnother, want: http.StatusConflict, wantNumber: number,
		},
		{
			name: "номер не проходит проверку", body: "12345678904", contentType: "text/plain",
			err: model.ErrInvalidOrderNumber, want: http.StatusUnprocessableEntity, wantNumber: "12345678904",
		},
		{
			name: "пользователя нет в базе", body: number, contentType: "text/plain",
			err: model.ErrUserNotFound, want: http.StatusUnauthorized, wantNumber: number,
		},
		{
			name: "внутренняя ошибка", body: number, contentType: "text/plain",
			err: errors.New("boom"), want: http.StatusInternalServerError, wantNumber: number,
		},
		{name: "пустое тело", body: "", contentType: "text/plain", want: http.StatusBadRequest},
		{name: "только пробелы", body: " \n", contentType: "text/plain", want: http.StatusBadRequest},
		{name: "нет типа содержимого", body: number, want: http.StatusBadRequest},
		{name: "тип JSON", body: number, contentType: "application/json", want: http.StatusBadRequest},
		{name: "слишком большое тело", body: strings.Repeat("1", maxBodySize+1), contentType: "text/plain", want: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orders := &fakeOrders{err: tt.err}
			router := newTestRouterWith(zap.NewNop(), Services{Orders: orders})

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, uploadRequest(tt.body, tt.contentType))

			assert.Equal(t, tt.want, rec.Code)
			assert.Empty(t, rec.Body.String())

			if tt.wantNumber == "" {
				assert.Empty(t, orders.calls)
				return
			}

			assert.Equal(t, []uploadCall{{testUser, tt.wantNumber}}, orders.calls)
		})
	}
}

func TestUploadOrderRequiresToken(t *testing.T) {
	orders := &fakeOrders{}
	router := newTestRouterWith(zap.NewNop(), Services{Orders: orders})

	req := httptest.NewRequest(http.MethodPost, "/api/user/orders", strings.NewReader("12345678903"))
	req.Header.Set("Content-Type", "text/plain")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, orders.calls)
}

func TestUploadOrderWithoutUserInContext(t *testing.T) {
	orders := &fakeOrders{}
	h := New(zap.NewNop(), Services{Orders: orders}, testTokenTTL)

	rec := httptest.NewRecorder()
	h.uploadOrder(rec, uploadRequest("12345678903", "text/plain"))

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, orders.calls)
}

func TestUploadOrderGzip(t *testing.T) {
	orders := &fakeOrders{}
	router := newTestRouterWith(zap.NewNop(), Services{Orders: orders})

	var body bytes.Buffer

	zw := gzip.NewWriter(&body)
	_, err := zw.Write([]byte("12345678903"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())

	req := httptest.NewRequest(http.MethodPost, "/api/user/orders", &body)
	req.Header.Set("Authorization", "Bearer "+goodToken)
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Content-Encoding", "gzip")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusAccepted, rec.Code)
	assert.Equal(t, []uploadCall{{testUser, "12345678903"}}, orders.calls)
}

func TestUploadOrderLogsInternalError(t *testing.T) {
	core, logs := observer.New(zap.ErrorLevel)
	router := newTestRouterWith(zap.New(core), Services{Orders: &fakeOrders{err: errors.New("boom")}})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, uploadRequest("12345678903", "text/plain"))

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Equal(t, 1, logs.Len())
	assert.Equal(t, "upload order", logs.All()[0].Message)
}
