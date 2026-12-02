package migrations

import (
	"io/fs"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var fileName = regexp.MustCompile(`^(\d{3})_([a-z0-9_]+)\.(up|down)\.sql$`)

func TestEveryMigrationHasUpAndDown(t *testing.T) {
	entries, err := fs.ReadDir(FS, ".")
	require.NoError(t, err)
	require.NotEmpty(t, entries)

	directions := map[string]map[string]bool{}

	for _, e := range entries {
		m := fileName.FindStringSubmatch(e.Name())
		require.NotNil(t, m, "имя файла %q не соответствует шаблону NNN_name.up|down.sql", e.Name())

		version := m[1] + "_" + m[2]
		if directions[version] == nil {
			directions[version] = map[string]bool{}
		}

		directions[version][m[3]] = true

		body, err := fs.ReadFile(FS, e.Name())
		require.NoError(t, err)
		assert.NotEmpty(t, body, "файл %s пуст", e.Name())
	}

	for version, d := range directions {
		assert.True(t, d["up"], "у миграции %s нет файла up", version)
		assert.True(t, d["down"], "у миграции %s нет файла down", version)
	}
}

func TestOnlySQLFilesAreEmbedded(t *testing.T) {
	entries, err := fs.ReadDir(FS, ".")
	require.NoError(t, err)

	for _, e := range entries {
		assert.Regexp(t, `\.sql$`, e.Name())
	}
}
