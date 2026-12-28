package server

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

// SetWebAssets 设置内嵌前端静态资源.
func (s *Server) SetWebAssets(assets fs.FS) {
	if assets == nil {
		s.webFS = nil
		s.webHandler = nil
		return
	}
	s.webFS = assets
	s.webHandler = http.FileServer(http.FS(assets))
}

func (s *Server) serveWeb(c *gin.Context) {
	requestPath := c.Request.URL.Path
	if requestPath == "/api" || strings.HasPrefix(requestPath, "/api/") {
		c.Status(http.StatusNotFound)
		return
	}
	if s.webFS == nil || s.webHandler == nil ||
		(c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead) {
		c.Status(http.StatusNotFound)
		return
	}
	cleanPath := strings.TrimPrefix(path.Clean("/"+requestPath), "/")
	if cleanPath != "" && cleanPath != "." {
		if info, err := fs.Stat(s.webFS, cleanPath); err == nil && !info.IsDir() {
			s.webHandler.ServeHTTP(c.Writer, c.Request)
			return
		}
	}
	data, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", data)
}
