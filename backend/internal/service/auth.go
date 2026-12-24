package service

import (
	"context"
	"errors"
	"fmt"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/schemas"
)

// TokenVerifier проверяет подпись, разрешённый алгоритм и обязательный exp
// до возврата данных токена.
type TokenVerifier interface {
	Verify(ctx context.Context, token string) (schemas.TokenClaims, error)
}

type UserRepository interface {
	GetByID(ctx context.Context, userID int64) (models.AuthUser, error)
}

type AuthService struct {
	tokens TokenVerifier
	users  UserRepository
}

func NewAuthService(tokens TokenVerifier, users UserRepository) *AuthService {
	if tokens == nil || users == nil {
		panic("auth service requires a token verifier and user repository")
	}

	return &AuthService{tokens: tokens, users: users}
}

func (service *AuthService) GetCurrentUser(ctx context.Context, token string) (models.AuthUser, error) {
	claims, err := service.tokens.Verify(ctx, token)
	if err != nil {
		return models.AuthUser{}, exceptions.ErrUnauthorized
	}
	if claims.ID <= 0 || claims.PasswordVersion <= 0 {
		return models.AuthUser{}, exceptions.ErrUnauthorized
	}

	user, err := service.users.GetByID(ctx, claims.ID)
	if errors.Is(err, exceptions.ErrUserNotFound) {
		return models.AuthUser{}, exceptions.ErrUnauthorized
	}
	if err != nil {
		return models.AuthUser{}, fmt.Errorf("get current user: %w", err)
	}

	if user.ID != claims.ID || user.PasswordVersion != claims.PasswordVersion {
		return models.AuthUser{}, exceptions.ErrUnauthorized
	}

	// Имя и права берём из БД: они могли измениться после выпуска JWT.
	return user, nil
}
