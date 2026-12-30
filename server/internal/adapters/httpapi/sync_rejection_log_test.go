package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/application/user"
	"github.com/quoctann/vehicle-care/server/internal/platform/config"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestPushLogsRejectedMutations(t *testing.T) {
	const mutationID = "11111111-1111-4111-8111-111111111111"
	const secret = "SENTINEL_PRIVATE_VALUE"
	for _, test := range []struct {
		name, mutationID, entityType, payload string
		wantRecords                           int
		wantMutationID, wantEntityType        string
	}{
		{"applied", mutationID, "vehicle", `{"name":"ok"}`, 0, "", ""},
		{"invalid payload", mutationID, "vehicle", `{"plate_number":"` + secret + `"}`, 1, mutationID, "vehicle"},
		{"client-controlled identifiers are bounded", secret, secret, `{"name":"ok"}`, 1, "invalid", "unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			core, logs := observer.New(zap.WarnLevel)
			server := New(&Service{
				User:     user.NewService(&syncUserDependencies{}, time.Hour),
				DataSync: datasync.NewService(&syncDataDependencies{}, 100, 100),
			}, config.Config{SessionTTL: time.Hour}, logging.FromZap(zap.New(core)))
			body := fmt.Sprintf(`{"expected_account_id":%q,"device_id":%q,"mutations":[{"mutation_id":%q,"entity_type":%q,"operation":"create","entity_id":"22222222-2222-4222-8222-222222222222","payload":%s}]}`,
				syncAccountA, syncDevice, test.mutationID, test.entityType, test.payload)
			req := httptest.NewRequest(http.MethodPost, "/sync/push", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", "csrf")
			req.AddCookie(&http.Cookie{Name: "sid", Value: "session-a"})
			req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "csrf"})
			response := httptest.NewRecorder()
			server.Handler().ServeHTTP(response, req)
			if response.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", response.Code, response.Body)
			}

			entries := logs.TakeAll()
			if len(entries) != test.wantRecords {
				t.Fatalf("records=%v want %d", entries, test.wantRecords)
			}
			if test.wantRecords == 0 {
				return
			}
			fields := entries[0].ContextMap()
			if fields["code"] != "sync_mutation_rejected" || fields["mutation_id"] != test.wantMutationID ||
				fields["entity_type"] != test.wantEntityType || fields["error_code"] != "validation_failed" || fields["request_id"] == nil {
				t.Errorf("unexpected record: %v", fields)
			}
			if strings.Contains(fmt.Sprint(fields), secret) {
				t.Errorf("record leaked client data: %v", fields)
			}
		})
	}
}
