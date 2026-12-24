package router_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"testing"

	"cool-practice/backend/internal/router"

	"github.com/gofiber/fiber/v3"
)

const testPath = "/api/v1/test"

func TestHealthRoutes(t *testing.T) {
	app := router.New()
	for _, path := range []string{"/health", "/api/v1/health"} {
		response, err := app.Test(httptest.NewRequest("GET", path, nil))
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]string
		err = json.NewDecoder(response.Body).Decode(&body)
		response.Body.Close()
		if err != nil || response.StatusCode != 200 || body["status"] != "ok" {
			t.Fatalf("health route %s returned an invalid response", path)
		}
	}
}

func TestRouteIsServed(t *testing.T) {
	app := router.New()
	app.Get(testPath, func(c fiber.Ctx) error { return c.SendString("ok") })

	res, err := app.Test(httptest.NewRequest("GET", testPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || string(body) != "ok" {
		t.Fatalf("route response = %d %q, want 200 %q", res.StatusCode, body, "ok")
	}
}

func TestErrorsUseSingleFormat(t *testing.T) {
	ok := func(c fiber.Ctx) error { return c.SendStatus(fiber.StatusOK) }

	tests := []struct {
		name       string
		method     string
		handler    fiber.Handler // nil — маршрут не зарегистрирован
		wantStatus int
		wantError  string
	}{
		{
			name:       "unknown route",
			method:     "GET",
			wantStatus: 404,
			wantError:  "Not Found",
		},
		{
			name:       "wrong method",
			method:     "POST",
			handler:    ok,
			wantStatus: 405,
			wantError:  "Method Not Allowed",
		},
		{
			name:       "api error",
			method:     "GET",
			handler:    func(fiber.Ctx) error { return fiber.NewError(409, "username already taken") },
			wantStatus: 409,
			wantError:  "username already taken",
		},
		{
			name:   "internal error",
			method: "GET",
			handler: func(fiber.Ctx) error {
				return errors.New(`pq: password authentication failed for user "messenger"`)
			},
			wantStatus: 500,
			wantError:  "internal server error",
		},
		{
			name:       "internal api error",
			method:     "GET",
			handler:    func(fiber.Ctx) error { return fiber.NewError(500, "database at 10.0.0.5 is down") },
			wantStatus: 500,
			wantError:  "internal server error",
		},
		{
			name:       "panic",
			method:     "GET",
			handler:    func(fiber.Ctx) error { panic("index out of range") },
			wantStatus: 500,
			wantError:  "internal server error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := router.New()
			if tt.handler != nil {
				app.Get(testPath, tt.handler)
			}

			res, err := app.Test(httptest.NewRequest(tt.method, testPath, nil))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()

			var body map[string]string
			if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != tt.wantStatus {
				t.Errorf("status = %d, want %d", res.StatusCode, tt.wantStatus)
			}
			if len(body) != 1 || body["error"] != tt.wantError {
				t.Errorf("error response = %v, want only %q", body, tt.wantError)
			}
		})
	}
}
