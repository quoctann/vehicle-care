package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"
	"golang.org/x/crypto/bcrypt"

	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/application/user"
	"github.com/quoctann/vehicle-care/server/internal/domain"
	"github.com/quoctann/vehicle-care/server/internal/platform/config"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
)

const (
	contractAccount  = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	contractStranger = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	contractDevice   = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	contractEntity   = "22222222-2222-4222-8222-222222222222"
	contractPassword = "password123"
)

func loadOpenAPI(t *testing.T) *openapi3.T {
	t.Helper()
	openapi3.DefineStringFormatValidator("uuid", openapi3.NewRegexpFormatValidator(openapi3.FormatOfStringForUUIDOfRFC4122))
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	doc.Servers = nil // match by path only
	return doc
}

func TestOpenAPIListsExactlyTheRegisteredRoutes(t *testing.T) {
	doc := loadOpenAPI(t)
	parameter := regexp.MustCompile(`:(\w+)`)
	registered := map[string]bool{}
	for _, route := range New(&Service{}, config.Config{}, logging.NewNop()).router.Routes() {
		key := route.Method + " " + parameter.ReplaceAllString(route.Path, "{$1}")
		registered[key] = true
		if item := doc.Paths.Value(strings.Fields(key)[1]); item == nil || item.GetOperation(route.Method) == nil {
			t.Errorf("%s is served but missing from api/openapi.yaml", key)
		}
	}
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			if !registered[method+" "+path] {
				t.Errorf("%s %s is in api/openapi.yaml but not served", method, path)
			}
		}
	}
}

// The payload cases that both sides accept must also satisfy the schema.
func TestOpenAPIAcceptsSharedPayloadCases(t *testing.T) {
	doc := loadOpenAPI(t)
	data, err := os.ReadFile("../../../../testdata/sync-payload-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []struct {
			EntityType string         `json:"entity_type"`
			Name       string         `json:"name"`
			Valid      bool           `json:"valid"`
			Payload    map[string]any `json:"payload"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &file); err != nil || len(file.Cases) == 0 {
		t.Fatalf("shared payload cases: %v", err)
	}
	for _, test := range file.Cases {
		if !test.Valid {
			continue // some server rules, such as byte limits, have no schema form
		}
		err := doc.Components.Schemas["SyncEntity"].Value.VisitJSON(map[string]any{
			"entity_type": test.EntityType, "operation": "create", "payload": test.Payload,
		}, openapi3.EnableFormatValidation())
		if err != nil {
			t.Errorf("%s/%s: %v", test.EntityType, test.Name, err)
		}
	}
}

type (
	contractUserPorts = user.IPorts
	contractSyncPorts = datasync.IPorts
)

// contractDependencies answers like the real stores for one signed-in account.
type contractDependencies struct {
	contractUserPorts
	contractSyncPorts
	user.IGooglePorts
	hash     []byte
	limited  bool
	limitErr error
	result   domain.MutationResult
}

func (d *contractDependencies) account() *domain.Account {
	return &domain.Account{ID: contractAccount, Email: "a@example.test", Timezone: "UTC+07:00", PasswordHash: d.hash, AuthVersion: 1}
}

func (d *contractDependencies) AccountByEmail(_ context.Context, email string) (*domain.Account, error) {
	if email != "a@example.test" {
		return nil, user.ErrAccountNotFound
	}
	return d.account(), nil
}
func (d *contractDependencies) AccountByID(context.Context, string) (*domain.Account, error) {
	return d.account(), nil
}
func (d *contractDependencies) CreateAccount(context.Context, domain.Account) error { return nil }
func (d *contractDependencies) SetEmailVerified(context.Context, string) error      { return nil }
func (d *contractDependencies) SetPassword(context.Context, string, []byte, int64) error {
	return nil
}
func (d *contractDependencies) UpdateAccountTimezone(_ context.Context, _, timezone string) (*domain.Account, error) {
	account := d.account()
	account.Timezone = timezone
	return account, nil
}
func (d *contractDependencies) RegisterDevice(context.Context, string, string) (time.Time, error) {
	return time.Now().UTC(), nil
}
func (d *contractDependencies) CreateSession(context.Context, string, domain.Session) error {
	return nil
}
func (d *contractDependencies) DeleteSession(context.Context, string) error { return nil }
func (d *contractDependencies) Session(_ context.Context, id string, _ time.Time) (*domain.Session, bool, error) {
	return &domain.Session{AccountID: contractAccount, CSRFToken: "csrf", AuthVersion: 1}, id == "session", nil
}
func (d *contractDependencies) GetAndRefreshSession(ctx context.Context, id string, now, _ time.Time) (*domain.Session, bool, error) {
	return d.Session(ctx, id, now)
}
func (d *contractDependencies) CreateToken(context.Context, user.TokenKind, string, string, time.Time) error {
	return nil
}
func (d *contractDependencies) ConsumeToken(_ context.Context, _ user.TokenKind, token string, _ time.Time) (string, bool, error) {
	return contractAccount + ":1", token == "good", nil
}
func (d *contractDependencies) GoogleLinked(context.Context, string) (bool, error) {
	return false, nil
}
func (d *contractDependencies) SaveGoogleState(context.Context, string, user.GoogleState, time.Duration) error {
	return nil
}
func (d *contractDependencies) TakeGoogleState(context.Context, string) (user.GoogleState, bool, error) {
	return user.GoogleState{}, false, nil
}
func (d *contractDependencies) AllowAuth(context.Context, string, int, time.Duration) (bool, error) {
	return !d.limited, d.limitErr
}
func (d *contractDependencies) AllowRate(context.Context, string, int, int, time.Duration) (bool, time.Duration, error) {
	return !d.limited, time.Minute, d.limitErr
}
func (d *contractDependencies) Ping(context.Context) error { return d.limitErr }
func (d *contractDependencies) DeviceRegistered(_ context.Context, _, deviceID string) (bool, error) {
	return deviceID == contractDevice, nil
}
func (d *contractDependencies) ApplyMutation(_ context.Context, _, _ string, mutation domain.Mutation, _ time.Time) *domain.MutationResult {
	result := d.result
	result.MutationID = mutation.MutationID
	return &result
}
func (d *contractDependencies) Pull(context.Context, string, int64, int, *int64) (*domain.PullPage, error) {
	return &domain.PullPage{
		Changes: []domain.Change{{
			ServerSeq: 1, EntityType: domain.EntityPartType, EntityID: contractEntity, Operation: domain.OperationCreate,
			Payload:        map[string]any{"code": "engine_oil", "name": "Dầu nhớt", "display_order": 1, "active": true},
			ServerSyncedAt: time.Now().UTC(),
		}},
		NextCursor: 1, UntilSeq: 1,
	}, nil
}
func (d *contractDependencies) ListPartTypes(context.Context, string) ([]*domain.PartType, error) {
	return []*domain.PartType{{ID: contractEntity, Code: "engine_oil", Name: "Dầu nhớt", Active: true, AccountID: contractAccount, ServerSeq: 1, ServerSyncedAt: time.Now().UTC()}}, nil
}

// TestHandlersMatchOpenAPI sends real requests through the full middleware
// stack. A response whose status or body differs from api/openapi.yaml fails.
func TestHandlersMatchOpenAPI(t *testing.T) {
	doc := loadOpenAPI(t)
	router, err := legacy.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(contractPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	const (
		anonymous = iota
		signedIn
		noCSRF
	)
	seq, syncedAt, retryable := int64(7), time.Now().UTC(), true
	applied := domain.MutationResult{Status: domain.StatusApplied, ServerSeq: &seq, ServerSyncedAt: &syncedAt}
	temporary := domain.MutationResult{Status: domain.StatusRetryableError, ErrorCode: domain.MutationErrorInternal, ErrorMessage: "retry", Retryable: &retryable}
	account := `"expected_account_id":"` + contractAccount + `"`
	stranger := `"expected_account_id":"` + contractStranger + `"`
	push := func(expected, device, name string) string {
		return `{` + expected + `,"device_id":"` + device + `","mutations":[{"mutation_id":"11111111-1111-4111-8111-111111111111","entity_type":"vehicle","operation":"create","entity_id":"` + contractEntity +
			`","payload":{"name":"` + name + `","plate_number":null,"archived_at":null,"deleted_at":null,"due_soon_ratio":null}}]}`
	}
	device := `"device_id":"` + contractDevice + `","platform":"web","app_version":"1"`

	covered := map[string]bool{}
	for _, test := range []struct {
		name, method, path, body string
		auth, status             int
		prepare                  func(*contractDependencies)
	}{
		{name: "live", method: "GET", path: "/health/live", status: 200},
		{name: "ready", method: "GET", path: "/health/ready", status: 200},
		{name: "not ready", method: "GET", path: "/health/ready", status: 503, prepare: func(d *contractDependencies) { d.limitErr = errors.New("down") }},

		{name: "signup", method: "POST", path: "/auth/signup", body: `{"email":"new@example.test","password":"password123"}`, status: 201},
		{name: "signup taken", method: "POST", path: "/auth/signup", body: `{"email":"a@example.test","password":"password123"}`, status: 409},
		{name: "signup invalid", method: "POST", path: "/auth/signup", body: `{"email":"new@example.test","password":"short"}`, status: 400},
		{name: "signup too large", method: "POST", path: "/auth/signup", body: `{"email":"` + strings.Repeat("x", 1<<20) + `"}`, status: 413},
		{name: "login", method: "POST", path: "/auth/login", body: `{"email":"a@example.test","password":"password123"}`, status: 200},
		{name: "login wrong", method: "POST", path: "/auth/login", body: `{"email":"a@example.test","password":"wrong"}`, status: 401},
		{name: "login limited", method: "POST", path: "/auth/login", body: `{"email":"a@example.test","password":"wrong"}`, status: 429, prepare: func(d *contractDependencies) { d.limited = true }},
		{name: "login limiter down", method: "POST", path: "/auth/login", body: `{"email":"a@example.test","password":"wrong"}`, status: 503, prepare: func(d *contractDependencies) { d.limitErr = errors.New("down") }},
		{name: "verify", method: "POST", path: "/auth/verify-email", body: `{"token":"good"}`, status: 200},
		{name: "verify expired", method: "POST", path: "/auth/verify-email", body: `{"token":"old"}`, status: 400},
		{name: "resend", method: "POST", path: "/auth/verify-email/resend", body: `{"email":"a@example.test"}`, status: 200},
		{name: "forgot", method: "POST", path: "/auth/password/forgot", body: `{"email":"a@example.test"}`, status: 200},
		{name: "reset", method: "POST", path: "/auth/password/reset", body: `{"token":"good","new_password":"password456"}`, status: 200},
		{name: "reset expired", method: "POST", path: "/auth/password/reset", body: `{"token":"old","new_password":"password456"}`, status: 400},
		{name: "session", method: "GET", path: "/auth/session", auth: signedIn, status: 200},
		{name: "no session", method: "GET", path: "/auth/session", status: 401},
		{name: "logout", method: "POST", path: "/auth/logout", auth: signedIn, status: 204},
		{name: "logout without csrf", method: "POST", path: "/auth/logout", auth: noCSRF, status: 403},

		{name: "google start", method: "GET", path: "/auth/google/start", status: 302},
		{name: "google callback", method: "GET", path: "/auth/google/callback?state=login.x&code=y", status: 302},
		{name: "google status", method: "GET", path: "/auth/google/status?expected_account_id=" + contractAccount, auth: signedIn, status: 200},
		{name: "google status without account", method: "GET", path: "/auth/google/status", auth: signedIn, status: 400},
		{name: "google status stale", method: "GET", path: "/auth/google/status?expected_account_id=" + contractStranger, auth: signedIn, status: 409},
		{name: "google link", method: "POST", path: "/auth/google/link", body: `{"password":"password123",` + account + `}`, auth: signedIn, status: 200},
		{name: "google link wrong password", method: "POST", path: "/auth/google/link", body: `{"password":"wrong",` + account + `}`, auth: signedIn, status: 401},
		{name: "google link stale", method: "POST", path: "/auth/google/link", body: `{"password":"password123",` + stranger + `}`, auth: signedIn, status: 409},

		{name: "timezone", method: "POST", path: "/account/timezone", body: `{"timezone":"UTC+09:00",` + account + `}`, auth: signedIn, status: 200},
		{name: "timezone unsupported", method: "POST", path: "/account/timezone", body: `{"timezone":"Asia/Tokyo"}`, auth: signedIn, status: 400},
		{name: "timezone stale", method: "POST", path: "/account/timezone", body: `{"timezone":"UTC+09:00",` + stranger + `}`, auth: signedIn, status: 409},
		{name: "device", method: "POST", path: "/devices/register", body: `{` + account + `,` + device + `}`, auth: signedIn, status: 200},
		{name: "device stale", method: "POST", path: "/devices/register", body: `{` + stranger + `,` + device + `}`, auth: signedIn, status: 409},
		{name: "push applied", method: "POST", path: "/sync/push", body: push(account, contractDevice, "Wave"), auth: signedIn, status: 200},
		{name: "push retryable", method: "POST", path: "/sync/push", body: push(account, contractDevice, "Wave"), auth: signedIn, status: 200, prepare: func(d *contractDependencies) { d.result = temporary }},
		{name: "push unregistered device", method: "POST", path: "/sync/push", body: push(account, contractStranger, "Wave"), auth: signedIn, status: 403},
		{name: "push stale", method: "POST", path: "/sync/push", body: push(stranger, contractDevice, "Wave"), auth: signedIn, status: 409},
		{name: "push empty", method: "POST", path: "/sync/push", body: `{` + account + `,"device_id":"` + contractDevice + `","mutations":[]}`, auth: signedIn, status: 400},
		{name: "pull", method: "GET", path: "/sync/pull?after_seq=0&limit=100&until_seq=5&expected_account_id=" + contractAccount, auth: signedIn, status: 200},
		{name: "pull invalid", method: "GET", path: "/sync/pull?limit=0&expected_account_id=" + contractAccount, auth: signedIn, status: 400},
		{name: "pull stale", method: "GET", path: "/sync/pull?expected_account_id=" + contractStranger, auth: signedIn, status: 409},
		{name: "part types", method: "GET", path: "/part-types", auth: signedIn, status: 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			deps := &contractDependencies{hash: hash, result: applied}
			if test.prepare != nil {
				test.prepare(deps)
			}
			users := user.NewService(deps, time.Hour)
			server := New(&Service{
				User: users, Google: user.NewGoogleService(users, deps, googleHTTPProvider{}),
				DataSync: datasync.NewService(deps, 100, 100), AuthLimiter: deps, APILimiter: deps,
			}, config.Config{GoogleOAuthEnabled: true, FrontendRedirectURL: "https://app.test", SessionTTL: time.Hour, SMTPTimeout: 10 * time.Millisecond}, logging.NewNop(), deps)

			request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
			if test.body != "" {
				request.Header.Set("Content-Type", "application/json")
			}
			if test.auth != anonymous {
				request.AddCookie(&http.Cookie{Name: "sid", Value: "session"})
				request.AddCookie(&http.Cookie{Name: "csrf_token", Value: "csrf"})
			}
			if test.auth == signedIn {
				request.Header.Set("X-CSRF-Token", "csrf")
			}
			response := httptest.NewRecorder()
			server.Handler().ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status=%d want %d: %s", response.Code, test.status, response.Body)
			}

			route, pathParams, err := router.FindRoute(request)
			if err != nil {
				t.Fatal(err)
			}
			request.Body = io.NopCloser(strings.NewReader(test.body))
			input := &openapi3filter.RequestValidationInput{
				Request: request, PathParams: pathParams, Route: route,
				Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, IncludeResponseStatus: true},
			}
			if response.Code < 400 {
				if err := openapi3filter.ValidateRequest(request.Context(), input); err != nil {
					t.Errorf("the server accepted a request the contract forbids: %v", err)
				}
				covered[operationKey(route)] = true
			}
			if err := openapi3filter.ValidateResponse(request.Context(), &openapi3filter.ResponseValidationInput{
				RequestValidationInput: input, Status: response.Code, Header: response.Header(),
				Body: io.NopCloser(bytes.NewReader(response.Body.Bytes())), Options: input.Options,
			}); err != nil {
				t.Errorf("response breaks the contract: %v", err)
			}
		})
	}

	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			if !covered[method+" "+path] {
				t.Errorf("%s %s has no successful case here", method, path)
			}
		}
	}
}

func operationKey(route *routers.Route) string { return route.Method + " " + route.Path }
