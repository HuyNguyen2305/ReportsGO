package middleware_test

import (
	"crypto/sha256"
	"log/slog"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"reportsgo/internal/handler"
	"reportsgo/internal/middleware"
)

func TestRequireKey(t *testing.T) {
	keys := map[[sha256.Size]byte]string{sha256.Sum256([]byte("good-key")): "dashboard"}
	tests := []struct {
		name, auth string
		keys       map[[sha256.Size]byte]string
		want       int
	}{
		{"right key", "Bearer good-key", keys, http.StatusOK},
		{"scheme in any case", "bearer good-key", keys, http.StatusOK},
		{"no header", "", keys, http.StatusUnauthorized},
		{"wrong key", "Bearer bad-key", keys, http.StatusUnauthorized},
		{"no scheme", "good-key", keys, http.StatusUnauthorized},
		{"other scheme", "Basic good-key", keys, http.StatusUnauthorized},
		{"no keys configured", "Bearer good-key", nil, http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger, logs := newCapture(slog.LevelInfo)
			reached := false
			engine := handler.NewRouter(handler.Deps{
				Logger:     logger,
				Middleware: []gin.HandlerFunc{middleware.RequestID(), middleware.Logger(logger)},
				Auth:       middleware.RequireKey(tt.keys),
				Reports: []handler.RouteRegistrar{registrarFunc(func(rg *gin.RouterGroup) {
					rg.GET("/ok", func(c *gin.Context) { reached = true; c.Status(http.StatusOK) })
				})},
			})

			rec := send(engine, request{target: reportsPath + "/ok", headers: map[string]string{"Authorization": tt.auth}})

			require.Equal(t, tt.want, rec.Code)
			require.Equal(t, tt.want == http.StatusOK, reached)
			require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			line := logs.byMessage(t, "request")[0]
			if tt.want == http.StatusOK {
				require.Equal(t, "dashboard", line["client"])
			} else {
				require.Equal(t, "unauthorized", decodeError(t, rec).Code)
				require.Equal(t, "Bearer", rec.Header().Get("WWW-Authenticate"))
				require.NotContains(t, line, "client")
			}
			require.NotContains(t, logs.raw(), "-key")
			require.Equal(t, http.StatusOK, send(engine, request{target: "/healthz"}).Code, "health stays open")
		})
	}
}
