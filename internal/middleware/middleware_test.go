package middleware

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func gzipBytes(t *testing.T, s string) []byte {
	t.Helper()

	var buf bytes.Buffer

	zw := gzip.NewWriter(&buf)
	_, err := zw.Write([]byte(s))
	require.NoError(t, err)
	require.NoError(t, zw.Close())

	return buf.Bytes()
}

func gunzip(t *testing.T, r io.Reader) string {
	t.Helper()

	zr, err := gzip.NewReader(r)
	require.NoError(t, err)

	b, err := io.ReadAll(zr)
	require.NoError(t, err)

	return string(b)
}

func echo(contentType string, status int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}

		w.WriteHeader(status)
		_, _ = w.Write(body)
	})
}

func TestLogging(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)

	h := Logging(zap.New(core))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodPost, "/api/user/orders?secret=MARKER", strings.NewReader("BODY-MARKER"))
	h.ServeHTTP(httptest.NewRecorder(), req)

	require.Equal(t, 1, logs.Len())

	fields := logs.All()[0].ContextMap()
	assert.Equal(t, "POST", fields["method"])
	assert.Equal(t, "/api/user/orders", fields["path"])
	assert.EqualValues(t, http.StatusAccepted, fields["status"])
	assert.EqualValues(t, 5, fields["bytes_sent"])
	assert.Equal(t, "", fields["encoding"])
	assert.Contains(t, fields, "duration")

	for name, v := range fields {
		if s, ok := v.(string); ok {
			assert.NotContains(t, s, "MARKER", "поле %s", name)
		}
	}
}

func TestLoggingCompressedResponse(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)

	body := strings.Repeat(`{"number":"12345678903","status":"PROCESSED"}`, 50)

	h := Logging(zap.New(core))(Gzip(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})))

	req := httptest.NewRequest(http.MethodGet, "/api/user/orders", nil)
	req.Header.Set("Accept-Encoding", "gzip")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, 1, logs.Len())

	fields := logs.All()[0].ContextMap()
	assert.Equal(t, "gzip", fields["encoding"])
	assert.EqualValues(t, rec.Body.Len(), fields["bytes_sent"], "считаются байты, ушедшие в сеть")
	assert.Less(t, rec.Body.Len(), len(body))
}

func TestLoggingDefaultStatus(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)

	h := Logging(zap.New(core))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	assert.EqualValues(t, http.StatusOK, logs.All()[0].ContextMap()["status"])
}

func TestRecover(t *testing.T) {
	core, logs := observer.New(zap.ErrorLevel)

	h := Recover(zap.New(core))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))

	rec := httptest.NewRecorder()

	require.NotPanics(t, func() {
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/user/balance", nil))
	})

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Empty(t, rec.Body.String())

	require.Equal(t, 1, logs.Len())
	assert.Equal(t, "boom", logs.All()[0].ContextMap()["panic"])
}

func TestRecoverAfterResponseStarted(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	log := zap.New(core)

	h := Logging(log)(Recover(log)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		panic("boom")
	})))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, http.StatusAccepted, rec.Code)

	panics := logs.FilterMessage("panic in handler").All()
	require.Len(t, panics, 1)
	assert.Equal(t, true, panics[0].ContextMap()["response_started"])

	requests := logs.FilterMessage("request").All()
	require.Len(t, requests, 1)
	assert.EqualValues(t, http.StatusAccepted, requests[0].ContextMap()["status"])
}

func TestRecoverPassesAbortHandler(t *testing.T) {
	h := Recover(zap.NewNop())(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))

	assert.PanicsWithValue(t, http.ErrAbortHandler, func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	})
}

func TestRecoverNoPanic(t *testing.T) {
	h := Recover(zap.NewNop())(echo("", http.StatusOK))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestLoggingSeesRecoveredPanic(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	log := zap.New(core)

	h := Logging(log)(Recover(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	requests := logs.FilterMessage("request").All()
	require.Len(t, requests, 1)
	assert.EqualValues(t, http.StatusInternalServerError, requests[0].ContextMap()["status"])
}

func TestGzipRequest(t *testing.T) {
	h := Gzip(echo("text/plain", http.StatusOK))

	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(gzipBytes(t, "12345678903")))
	req.Header.Set("Content-Encoding", "gzip")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "12345678903", rec.Body.String())
	assert.Empty(t, rec.Header().Get("Content-Encoding"))
}

func TestGzipRequestBroken(t *testing.T) {
	called := false

	h := Gzip(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("не gzip"))
	req.Header.Set("Content-Encoding", "gzip")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.False(t, called)
}

func TestGzipRequestTruncated(t *testing.T) {
	h := Gzip(echo("text/plain", http.StatusOK))

	body := gzipBytes(t, strings.Repeat("12345678903", 100))

	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body[:len(body)/2]))
	req.Header.Set("Content-Encoding", "gzip")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestGzipRequestEmptyBody(t *testing.T) {
	h := Gzip(echo("", http.StatusNoContent))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Content-Encoding", "gzip")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNoContent, rec.Code)
}

func TestGzipResponse(t *testing.T) {
	tests := []struct {
		name           string
		acceptEncoding string
		contentType    string
		status         int
		wantGzip       bool
	}{
		{"json сжимается", "gzip", "application/json", http.StatusOK, true},
		{"json с параметром сжимается", "gzip, deflate", "application/json; charset=utf-8", http.StatusOK, true},
		{"текст сжимается", "gzip", "text/plain", http.StatusOK, true},
		{"клиент не просил", "", "application/json", http.StatusOK, false},
		{"клиент запретил", "gzip;q=0", "application/json", http.StatusOK, false},
		{"другое сжатие", "br", "application/json", http.StatusOK, false},
		{"несжимаемый тип", "gzip", "image/png", http.StatusOK, false},
		{"тип не задан", "gzip", "", http.StatusOK, false},
		{"ответ без тела", "gzip", "application/json", http.StatusNoContent, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := Gzip(echo(tt.contentType, tt.status))

			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"current":500.5}`))
			if tt.acceptEncoding != "" {
				req.Header.Set("Accept-Encoding", tt.acceptEncoding)
			}

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			assert.Equal(t, tt.status, rec.Code)

			if tt.wantGzip {
				assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
				assert.Equal(t, `{"current":500.5}`, gunzip(t, rec.Body))

				return
			}

			assert.Empty(t, rec.Header().Get("Content-Encoding"))

			if tt.status != http.StatusNoContent {
				assert.Equal(t, `{"current":500.5}`, rec.Body.String())
			}
		})
	}
}

func TestGzipResponseWithoutExplicitHeader(t *testing.T) {
	h := Gzip(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
	assert.Equal(t, "Accept-Encoding", rec.Header().Get("Vary"))
	assert.Equal(t, `[]`, gunzip(t, rec.Body))
}

func TestQValue(t *testing.T) {
	assert.Equal(t, 1.0, qValue(""))
	assert.Equal(t, 0.5, qValue("q=0.5"))
	assert.Equal(t, 0.0, qValue("q=abc"))
	assert.Equal(t, 0.2, qValue("x=1; Q = 0.2"))
}

func TestWrappersKeepFlush(t *testing.T) {
	h := Logging(zap.NewNop())(Gzip(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		assert.NoError(t, http.NewResponseController(w).Flush())
	})))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	assert.True(t, rec.Flushed, "Flush доходит до исходного ResponseWriter через Unwrap")
}

func TestGzipResponseSecondWriteHeader(t *testing.T) {
	h := Gzip(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusAccepted)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("ok"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusAccepted, rec.Code, "повторный WriteHeader не меняет код")
	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))

	zr, err := gzip.NewReader(rec.Body)
	require.NoError(t, err)

	body, err := io.ReadAll(zr)
	require.NoError(t, err)
	assert.Equal(t, "ok", string(body))
}
