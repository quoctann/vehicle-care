package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	app "github.com/quoctann/vehicle-care/server/internal/application"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging/logtest"
)

func TestErrorLogsRedactDependencyAndUnknownCode(t *testing.T) {
	const secret = "private-token-email-sql"
	for _, err := range []error{
		errors.New(secret), fmt.Errorf("dependency: %w", errors.New(secret)),
		&app.Error{Code: secret, Message: secret},
	} {
		logger, logs := logtest.New(t, slog.LevelError)
		s := &Server{logger: logger}
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest("GET", "/", nil)
		c.Request = c.Request.WithContext(logging.WithRequestID(c.Request.Context(), "req_safe"))
		c.Set(requestIDKey, "req_safe")
		s.writeError(c, err)
		if response.Code != 500 || strings.Contains(response.Body.String(), secret) {
			t.Fatalf("unsafe error response: %s", response.Body.String())
		}
		entries := logs.TakeAll()
		if len(entries) != 1 {
			t.Fatalf("logs=%v", entries)
		}
		if strings.Contains(fmt.Sprint(entries[0]), secret) || entries[0]["request_id"] != "req_safe" {
			t.Fatal("unsafe error log or missing correlation")
		}
	}
}

func TestAccessLogLevels(t *testing.T) {
	logger, logs := logtest.New(t, slog.LevelDebug)
	s := &Server{logger: logger}
	router := gin.New()
	router.Use(s.accessLog())
	router.GET("/status/:code", func(c *gin.Context) {
		code, _ := strconv.Atoi(c.Param("code"))
		c.Status(code)
	})
	router.GET("/health/live", func(c *gin.Context) { c.Status(200) })
	router.GET("/health/ready", func(c *gin.Context) { c.Status(503) })
	for path, want := range map[string]string{
		"/status/200":   "info",
		"/status/404":   "info",
		"/status/500":   "error",
		"/health/live":  "debug",
		"/health/ready": "error",
	} {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
		entries := logs.TakeAll()
		if len(entries) != 1 || entries[0]["level"] != want {
			t.Errorf("%s: %v, want %v", path, entries, want)
		}
	}
}
