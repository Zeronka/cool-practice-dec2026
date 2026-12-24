package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"cool-practice/backend/internal/router"
	"cool-practice/backend/internal/token"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

const testPassword = "Test-password-123!"
const testJWTSecret = "integration-test-signing-secret-32-bytes"

type testUser struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	Email        string    `json:"email"`
	Privileges   int       `json:"privileges"`
	RegisteredAt time.Time `json:"registered_at"`
	Token        string    `json:"token"`
}

type loginResponse struct {
	Token     string   `json:"token"`
	ExpiresIn int      `json:"expires_in"`
	User      testUser `json:"user"`
}

type passwordUpdateResponse struct {
	testUser
	PasswordVersion int64 `json:"password_version"`
}

type testClient struct {
	baseURL        string
	httpClient     *http.Client
	db             *pgxpool.Pool
	usernamePrefix string
	nextID         int
}

// Клиент вызывает настоящий backend. URL API и БД должны относиться
// к одному тестовому экземпляру с применёнными миграциями.
func newTestClient(t *testing.T) *testClient {
	t.Helper()
	baseURL, database := os.Getenv("USER_API_BASE_URL"), os.Getenv("USER_API_DATABASE_URL")
	if baseURL == "" && database == "" {
		return newInProcessClient(t)
	}
	if baseURL == "" || database == "" {
		t.Fatal("both USER_API_BASE_URL and USER_API_DATABASE_URL are required")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		t.Fatal("USER_API_BASE_URL must be an absolute HTTP(S) URL, including /api/v1")
	}
	pool, err := pgxpool.New(t.Context(), database)
	if err != nil {
		t.Fatal("invalid USER_API_DATABASE_URL")
	}
	if err := pool.Ping(t.Context()); err != nil {
		pool.Close()
		t.Fatal("cannot connect to users API test database")
	}
	client := &testClient{
		baseURL:        strings.TrimRight(baseURL, "/"),
		db:             pool,
		usernamePrefix: "it" + strconv.FormatInt(time.Now().UnixNano(), 36),
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := pool.Exec(ctx, "DELETE FROM users WHERE username LIKE $1", client.usernamePrefix+"%"); err != nil {
			t.Errorf("clean up users API fixtures: %v", err)
		}
		pool.Close()
	})
	return client
}

func newInProcessClient(t *testing.T) *testClient {
	t.Helper()
	db := newTestDatabase(t)
	tokens, err := token.New([]byte(testJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	app := router.New()
	router.RegisterAPI(app, db, tokens)
	return &testClient{
		baseURL:        "http://messenger.test/api/v1",
		db:             db,
		usernamePrefix: "it" + strconv.FormatInt(time.Now().UnixNano(), 36),
		httpClient:     &http.Client{Transport: appTransport{app}, Timeout: 10 * time.Second},
	}
}

type appTransport struct {
	app *fiber.App
}

func (transport appTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport.app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second, FailOnTimeout: true})
}

func (client *testClient) nextUsername() string {
	client.nextID++
	return fmt.Sprintf("%s_%d", client.usernamePrefix, client.nextID)
}

func (client *testClient) request(t *testing.T, method, path, token string, body any, expectedStatus int) json.RawMessage {
	t.Helper()
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), method, client.baseURL+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal("create API request")
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.httpClient.Do(req)
	if err != nil {
		t.Fatal("users API request failed; check USER_API_BASE_URL and running server")
	}
	defer res.Body.Close()
	data, err = io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != expectedStatus {
		t.Fatalf("%s %s: status = %d, want %d", method, path, res.StatusCode, expectedStatus)
	}
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") || !json.Valid(data) {
		t.Fatalf("%s %s: response must be JSON", method, path)
	}
	var document any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	assertNoPassword(t, document)
	return data
}

func assertNoPassword(t *testing.T, document any) {
	t.Helper()
	switch value := document.(type) {
	case map[string]any:
		for key, child := range value {
			name := strings.ToLower(key)
			if name == "password" || name == "password_hash" || name == "passwordhash" {
				t.Fatal("response exposes a password field")
			}
			assertNoPassword(t, child)
		}
	case []any:
		for _, child := range value {
			assertNoPassword(t, child)
		}
	}
}

func readJSON[T any](t *testing.T, data json.RawMessage) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func (client *testClient) expectError(t *testing.T, method, path, token string, body any, status int, message string) {
	t.Helper()
	got := readJSON[map[string]any](t, client.request(t, method, path, token, body, status))
	text, ok := got["error"].(string)
	if len(got) != 1 || !ok || text == "" || (message != "" && text != message) {
		t.Fatalf("%s %s: expected one error field with message %q", method, path, message)
	}
}

func (client *testClient) createUser(t *testing.T, token string, privileges int) testUser {
	t.Helper()
	username := client.nextUsername()
	body := map[string]any{
		"username":   username,
		"password":   testPassword,
		"email":      username + "@example.com",
		"privileges": privileges,
	}

	data := client.request(t, "POST", "/users", token, body, 201)
	user := readJSON[testUser](t, data)
	if user.ID <= 0 {
		t.Fatal("registration must return a positive user id")
	}
	if user.Username != username || user.Email != body["email"] {
		t.Fatal("registration must return the submitted username and email")
	}
	if user.RegisteredAt.IsZero() {
		t.Fatal("registration must include a registration timestamp")
	}

	return user
}

func (client *testClient) createAdmin(t *testing.T) testUser {
	t.Helper()
	// Первого админа создаём через обычную регистрацию и меняем права в БД.
	user := client.createUser(t, "", 0)
	execSQL(t, client.db, "UPDATE users SET privileges=1 WHERE id=$1", user.ID)
	user.Privileges = 1
	user.Token = client.login(t, user, testPassword)
	return user
}

func (client *testClient) login(t *testing.T, user testUser, password string) string {
	t.Helper()
	body := map[string]any{
		"username": user.Username,
		"password": password,
	}
	data := client.request(t, "POST", "/auth/login", "", body, 200)
	response := readJSON[loginResponse](t, data)
	if response.Token == "" {
		t.Fatal("login must return a token")
	}
	if response.ExpiresIn != 21600 {
		t.Fatal("session lifetime must be 21600 seconds")
	}
	if response.User.ID != user.ID || response.User.Username != user.Username {
		t.Fatal("login returned the wrong user")
	}
	if response.User.Email != user.Email || response.User.Privileges != user.Privileges {
		t.Fatal("login returned incorrect email or privileges")
	}

	client.checkTokenClaims(t, response.Token, user)
	return response.Token
}

func (client *testClient) checkTokenClaims(t *testing.T, token string, user testUser) {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatal("login token must be a JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal("JWT payload is not base64url")
	}
	claims := readJSON[map[string]any](t, payload)
	assertNoPassword(t, claims)
	if claims["id"] != float64(user.ID) || claims["username"] != user.Username {
		t.Fatal("JWT must contain the current user id and username")
	}
	if claims["privileges"] != float64(user.Privileges) {
		t.Fatal("JWT must contain the current user privileges")
	}
	var version int64
	if err := client.db.QueryRow(t.Context(), "SELECT password_version FROM users WHERE id=$1", user.ID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if claims["password_version"] != float64(version) {
		t.Fatal("JWT password_version does not match the database")
	}
	exp, ok := claims["exp"].(float64)
	if !ok {
		t.Fatal("JWT must contain an expiration timestamp")
	}
	remaining := time.Until(time.Unix(int64(exp), 0))
	if remaining < 6*time.Hour-time.Minute || remaining > 6*time.Hour+time.Minute {
		t.Fatal("JWT must expire in six hours")
	}
}

func userURL(id int64) string { return "/users?id=" + strconv.FormatInt(id, 10) }
