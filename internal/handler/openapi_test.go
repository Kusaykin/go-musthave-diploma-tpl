package handler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.yaml.in/yaml/v3"
)

const openAPIPath = "../../api/openapi.yaml"

var httpMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE"}

type openAPIOperation struct {
	Security  yaml.Node            `yaml:"security"`
	Responses map[string]yaml.Node `yaml:"responses"`
}

func (o openAPIOperation) public() bool {
	return o.Security.Kind == yaml.SequenceNode && len(o.Security.Content) == 0
}

func loadOpenAPI(t *testing.T) map[string]openAPIOperation {
	t.Helper()

	data, err := os.ReadFile(openAPIPath)
	require.NoError(t, err)

	var doc struct {
		Security []map[string][]string                  `yaml:"security"`
		Paths    map[string]map[string]openAPIOperation `yaml:"paths"`
	}

	require.NoError(t, yaml.Unmarshal(data, &doc))
	require.NotEmpty(t, doc.Security, "авторизация по умолчанию должна быть объявлена на уровне документа")

	operations := make(map[string]openAPIOperation)

	for path, item := range doc.Paths {
		for method, op := range item {
			method = strings.ToUpper(method)
			require.Contains(t, httpMethods, method, "неизвестный ключ в описании пути %s", path)

			operations[method+" "+path] = op
		}
	}

	return operations
}

func routerOperations(t *testing.T, router http.Handler) []string {
	t.Helper()

	routes, ok := router.(chi.Routes)
	require.True(t, ok, "роутер должен быть chi.Routes")

	var operations []string

	err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		operations = append(operations, method+" "+route)
		return nil
	})
	require.NoError(t, err)

	slices.Sort(operations)

	return operations
}

func TestOpenAPIMatchesRouter(t *testing.T) {
	described := loadOpenAPI(t)

	want := make([]string, 0, len(described))
	for op := range described {
		want = append(want, op)
	}

	slices.Sort(want)

	got := routerOperations(t, newTestRouter(zap.NewNop(), &fakeUsers{}))

	assert.Equal(t, want, got, "набор «метод + путь» в %s и в роутере должен совпадать", openAPIPath)
}

func TestOpenAPISecurityMatchesRouter(t *testing.T) {
	router := newTestRouter(zap.NewNop(), &fakeUsers{})

	for name, op := range loadOpenAPI(t) {
		t.Run(name, func(t *testing.T) {
			method, path, _ := strings.Cut(name, " ")

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(method, path, nil))

			if op.public() {
				assert.NotEqual(t, http.StatusUnauthorized, rec.Code, "открытая операция не требует токена")
				return
			}

			assert.Equal(t, http.StatusUnauthorized, rec.Code, "закрытая операция без токена отвечает 401")
			assert.Contains(t, op.Responses, "401", "у закрытой операции должен быть описан ответ 401")
		})
	}
}
