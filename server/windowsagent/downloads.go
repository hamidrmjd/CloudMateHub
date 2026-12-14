// Package windowsagent serves the release-owned Windows bootstrap and binary.
package windowsagent

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"

	"github.com/labstack/echo/v5"
)

// Register exposes artifacts only. Enrollment uses the existing device APIs.
func Register(router *echo.Echo, directory string) {
	router.GET("/api/windows/install.ps1", func(c *echo.Context) error {
		c.Response().Header().Set("Cache-Control", "no-store")
		c.Response().Header().Set("Content-Type", "text/plain; charset=utf-8")
		data, err := os.ReadFile(filepath.Join(directory, "install.ps1"))
		if err != nil {
			return c.NoContent(http.StatusServiceUnavailable)
		}
		return c.Blob(http.StatusOK, "text/plain; charset=utf-8", data)
	})
	router.GET("/api/windows/agent.exe", func(c *echo.Context) error {
		c.Response().Header().Set("Cache-Control", "no-store")
		file, err := os.Open(filepath.Join(directory, "agent.exe"))
		if err != nil {
			return c.NoContent(http.StatusServiceUnavailable)
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return c.NoContent(http.StatusServiceUnavailable)
		}
		c.Response().Header().Set("Content-Disposition", `attachment; filename="verahub-agent.exe"`)
		http.ServeContent(c.Response(), c.Request(), "verahub-agent.exe", info.ModTime(), file)
		return nil
	})
	router.GET("/api/windows/manifest", func(c *echo.Context) error {
		c.Response().Header().Set("Cache-Control", "no-store")
		data, err := os.ReadFile(filepath.Join(directory, "agent.exe"))
		if err != nil {
			return c.NoContent(http.StatusServiceUnavailable)
		}
		digest := sha256.Sum256(data)
		return c.JSON(http.StatusOK, map[string]string{"sha256": hex.EncodeToString(digest[:]), "platform": "windows/amd64"})
	})
}
