package windowsagent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
)

func TestReleaseDownloadsAndChecksum(t *testing.T) {
	directory := t.TempDir()
	binary := []byte("owned-Windows-binary-fixture")
	require.NoError(t, os.WriteFile(filepath.Join(directory, "agent.exe"), binary, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(directory, "install.ps1"), []byte("# owned installer fixture"), 0600))
	router := echo.New()
	Register(router, directory)
	get := func(path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		return recorder
	}
	response := get("/api/windows/manifest")
	require.Equal(t, 200, response.Code)
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	var manifest map[string]string
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &manifest))
	digest := sha256.Sum256(binary)
	require.Equal(t, hex.EncodeToString(digest[:]), manifest["sha256"])
	require.Equal(t, binary, get("/api/windows/agent.exe").Body.Bytes())
	require.Contains(t, get("/api/windows/install.ps1").Body.String(), "owned installer fixture")
	require.NoError(t, os.Remove(filepath.Join(directory, "agent.exe")))
	require.Equal(t, 503, get("/api/windows/manifest").Code)
}
