package httpapi

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	app "github.com/quoctann/vehicle-care/server/internal/application"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestErrorLogsRedactDependencyAndUnknownCode(t *testing.T) {
	const secret = "private-token-email-sql"
	for _, err := range []error{
		errors.New(secret), fmt.Errorf("dependency: %w", errors.New(secret)),
		&app.Error{Code: secret, Message: secret},
	} {
		core, logs := observer.New(zap.ErrorLevel)
		s := &Server{logger: logging.FromZap(zap.New(core))}
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest("GET", "/", nil)
		c.Request = c.Request.WithContext(logging.WithRequestID(c.Request.Context(), "req_safe"))
		c.Set(requestIDKey, "req_safe")
		s.writeError(c, err)
		if response.Code != 500 || strings.Contains(response.Body.String(), secret) {
			t.Fatalf("unsafe error response: %s", response.Body.String())
		}
		if logs.Len() != 1 {
			t.Fatalf("logs=%d", logs.Len())
		}
		entry := logs.All()[0]
		if strings.Contains(fmt.Sprint(entry.ContextMap()), secret) || entry.ContextMap()["request_id"] != "req_safe" {
			t.Fatal("unsafe error log or missing correlation")
		}
	}
}

func TestAccessLogLevels(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	s := &Server{logger: logging.FromZap(zap.New(core))}
	router := gin.New()
	router.Use(s.accessLog())
	router.GET("/status/:code", func(c *gin.Context) {
		code, _ := strconv.Atoi(c.Param("code"))
		c.Status(code)
	})
	router.GET("/health/live", func(c *gin.Context) { c.Status(200) })
	router.GET("/health/ready", func(c *gin.Context) { c.Status(503) })
	for path, want := range map[string]zapcore.Level{
		"/status/200":   zap.InfoLevel,
		"/status/404":   zap.InfoLevel,
		"/status/500":   zap.ErrorLevel,
		"/health/live":  zap.DebugLevel,
		"/health/ready": zap.ErrorLevel,
	} {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
		entries := logs.TakeAll()
		if len(entries) != 1 || entries[0].Level != want {
			t.Errorf("%s: %v, want %v", path, entries, want)
		}
	}
}
