package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOpenSessionFileInEditor_RefusesPathsOutsideTheCheckout(t *testing.T) {
	svc := &SessionsService{}
	for _, path := range []string{"", "/etc/passwd", "../outside.go", "a/../../outside.go"} {
		err := svc.OpenSessionFileInEditor(t.Context(), "1", path)
		assert.Equal(t, KindInvalid, KindOf(err), "path %q", path)
	}
}

func TestFileExists(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.go")
	assert.NoError(t, os.WriteFile(file, nil, 0o600))

	assert.True(t, fileExists(file))
	assert.False(t, fileExists(dir))
	assert.False(t, fileExists(filepath.Join(dir, "gone.go")))
}
