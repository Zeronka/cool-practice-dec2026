package handlers

import (
	"bytes"
	"encoding/json"
	"strconv"

	"github.com/gofiber/fiber/v3"
)

func readJSON(c fiber.Ctx, input any) error {
	body := bytes.TrimSpace(c.Body())
	if len(body) == 0 || body[0] != '{' {
		return fiber.NewError(400, "invalid JSON body")
	}
	if err := json.Unmarshal(body, input); err != nil {
		return fiber.NewError(400, "invalid JSON body")
	}
	return nil
}

func queryID(c fiber.Ctx, name string) (int64, error) {
	value := c.Query(name)
	if value == "" {
		return 0, fiber.NewError(400, "missing required parameter: "+name)
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, fiber.NewError(400, "invalid parameter: "+name)
	}
	return id, nil
}
