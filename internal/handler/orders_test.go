package handler

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
	err       error
	calls     []uploadCall
	list      []model.Order
	listErr   error
	listCalls []model.UserID
}

func (f *fakeOrders) List(_ context.Context, userID model.UserID) ([]model.Order, error) {
	f.listCalls = append(f.listCalls, userID)

	return f.list, f.listErr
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

func listRequest() *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/user/orders", nil)
	req.Header.Set("Authorization", "Bearer "+goodToken)

	return req
}

func TestListOrders(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	accrual := model.Money(50000)
	fractional := model.Money(72998)
	zero := model.Money(0)

	orders := &fakeOrders{list: []model.Order{
		{Number: "9278923470", Status: model.OrderProcessed, Accrual: &accrual, UploadedAt: time.Date(2020, 12, 10, 15, 15, 45, 0, msk)},
		{Number: "12345678903", Status: model.OrderProcessing, UploadedAt: time.Date(2020, 12, 10, 15, 12, 1, 0, msk)},
		{Number: "346436439", Status: model.OrderInvalid, UploadedAt: time.Date(2020, 12, 9, 16, 9, 53, 0, msk)},
		{Number: "2377225624", Status: model.OrderProcessed, Accrual: &fractional, UploadedAt: time.Date(2020, 12, 9, 10, 0, 0, 0, msk)},
		{Number: "0000", Status: model.OrderProcessed, Accrual: &zero, UploadedAt: time.Date(2020, 12, 8, 10, 0, 0, 0, msk)},
		{Number: "18", Status: model.OrderNew, UploadedAt: time.Date(2020, 12, 7, 10, 0, 0, 0, msk)},
	}}
	router := newTestRouterWith(zap.NewNop(), Services{Orders: orders})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, listRequest())

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.Equal(t, []model.UserID{testUser}, orders.listCalls, "заказы запрашиваются для пользователя из токена")

	assert.JSONEq(t, `[
		{"number": "9278923470", "status": "PROCESSED", "accrual": 500, "uploaded_at": "2020-12-10T15:15:45+03:00"},
		{"number": "12345678903", "status": "PROCESSING", "uploaded_at": "2020-12-10T15:12:01+03:00"},
		{"number": "346436439", "status": "INVALID", "uploaded_at": "2020-12-09T16:09:53+03:00"},
		{"number": "2377225624", "status": "PROCESSED", "accrual": 729.98, "uploaded_at": "2020-12-09T10:00:00+03:00"},
		{"number": "0000", "status": "PROCESSED", "accrual": 0, "uploaded_at": "2020-12-08T10:00:00+03:00"},
		{"number": "18", "status": "NEW", "uploaded_at": "2020-12-07T10:00:00+03:00"}
	]`, rec.Body.String())

	var got []map[string]any

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.Len(t, got, 6)

	numbers := make([]string, len(got))

	for i, item := range got {
		numbers[i], _ = item["number"].(string)

		uploaded, _ := item["uploaded_at"].(string)
		_, err := time.Parse(time.RFC3339, uploaded)
		assert.NoError(t, err, "дата в RFC3339")

		assert.NotContains(t, item, "user_id")
	}

	assert.Equal(t, []string{"9278923470", "12345678903", "346436439", "2377225624", "0000", "18"}, numbers,
		"порядок от сервиса сохраняется")
	assert.NotContains(t, got[1], "accrual", "у заказа без начисления поля нет")
	assert.Contains(t, got[4], "accrual", "нулевое начисление выводится")
}

func TestListOrdersEmpty(t *testing.T) {
	for name, list := range map[string][]model.Order{"nil": nil, "пустой срез": {}} {
		t.Run(name, func(t *testing.T) {
			router := newTestRouterWith(zap.NewNop(), Services{Orders: &fakeOrders{list: list}})

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, listRequest())

			assert.Equal(t, http.StatusNoContent, rec.Code)
			assert.Empty(t, rec.Body.String())
			assert.Empty(t, rec.Header().Get("Content-Type"))
		})
	}
}

func TestListOrdersInternalError(t *testing.T) {
	core, logs := observer.New(zap.ErrorLevel)
	router := newTestRouterWith(zap.New(core), Services{Orders: &fakeOrders{listErr: errors.New("boom")}})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, listRequest())

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Empty(t, rec.Body.String())
	require.Equal(t, 1, logs.Len())
	assert.Equal(t, "list orders", logs.All()[0].Message)
}

func TestListOrdersRequiresToken(t *testing.T) {
	orders := &fakeOrders{}
	router := newTestRouterWith(zap.NewNop(), Services{Orders: orders})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/user/orders", nil))

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, orders.listCalls)
}

func TestListOrdersWithoutUserInContext(t *testing.T) {
	orders := &fakeOrders{}
	h := New(zap.NewNop(), Services{Orders: orders}, testTokenTTL)

	rec := httptest.NewRecorder()
	h.listOrders(rec, listRequest())

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, orders.listCalls)
}

func TestListOrdersGzip(t *testing.T) {
	orders := &fakeOrders{list: []model.Order{{Number: "12345678903", Status: model.OrderNew, UploadedAt: time.Now()}}}
	router := newTestRouterWith(zap.NewNop(), Services{Orders: orders})

	req := listRequest()
	req.Header.Set("Accept-Encoding", "gzip")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))

	zr, err := gzip.NewReader(rec.Body)
	require.NoError(t, err)

	var got []map[string]any

	require.NoError(t, json.NewDecoder(zr).Decode(&got))
	require.Len(t, got, 1)
	assert.Equal(t, "12345678903", got[0]["number"])
}
