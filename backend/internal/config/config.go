// Package config читает настройки приложения из переменных окружения.
package config

import "os"

type Config struct {
	// Port — порт HTTP-сервера; по умолчанию 3000 (vite-прокси фронтенда и docker-compose).
	Port string
	// JWTSecret — ключ подписи JWT (JWT_SECRET); значения по умолчанию нет,
	// длину проверяет token.New.
	JWTSecret   string
	DatabaseURL string
}

// Load читает переменные окружения. Go не читает .env сам: docker compose
// передаёт переменные контейнеру, локально их выставляет оболочка.
func Load() Config {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}
	return Config{
		Port:        port,
		JWTSecret:   os.Getenv("JWT_SECRET"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
	}
}
