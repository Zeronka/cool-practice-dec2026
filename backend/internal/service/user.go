package service

import (
	"context"
	"encoding/json"
	"errors"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/password"
	"cool-practice/backend/internal/repository"
	"cool-practice/backend/internal/schemas"
	"cool-practice/backend/internal/token"
	"cool-practice/backend/internal/validation"
)

type UserService struct {
	users  *repository.UserRepository
	tokens *token.Manager
}

func NewUserService(users *repository.UserRepository, tokens *token.Manager) *UserService {
	return &UserService{users: users, tokens: tokens}
}

func required(value *string, field string) error {
	if value == nil || *value == "" {
		return exceptions.Invalid("missing required field: " + field)
	}
	return nil
}

func validateUserFields(username, plainPassword, email *string) error {
	checks := []struct {
		value    *string
		validate func(string) error
	}{
		{username, validation.Username},
		{plainPassword, validation.Password},
		{email, validation.Email},
	}
	for _, check := range checks {
		if check.value != nil {
			if err := check.validate(*check.value); err != nil {
				return exceptions.Invalid(err.Error())
			}
		}
	}
	return nil
}

func requestedPrivileges(raw json.RawMessage, actor models.AuthUser) (*int, error) {
	if actor.Privileges != 1 || len(raw) == 0 {
		return nil, nil
	}
	var privileges *int
	if err := json.Unmarshal(raw, &privileges); err != nil || privileges == nil {
		return nil, exceptions.Invalid("privileges must be 0 or 1")
	}
	if *privileges != 0 && *privileges != 1 {
		return nil, exceptions.Invalid("privileges must be 0 or 1")
	}
	return privileges, nil
}

func (service *UserService) Create(ctx context.Context, input schemas.CreateUser, actor models.AuthUser) (models.User, error) {
	for _, field := range []struct {
		value *string
		name  string
	}{
		{input.Username, "username"}, {input.Password, "password"}, {input.Email, "email"},
	} {
		if err := required(field.value, field.name); err != nil {
			return models.User{}, err
		}
	}
	if err := validateUserFields(input.Username, input.Password, input.Email); err != nil {
		return models.User{}, err
	}
	privileges, err := requestedPrivileges(input.Privileges, actor)
	if err != nil {
		return models.User{}, err
	}
	role := 0
	if privileges != nil {
		role = *privileges
	}
	hash, err := password.Hash(*input.Password)
	if err != nil {
		return models.User{}, err
	}
	return service.users.Create(ctx, input, hash, role)
}

func (service *UserService) Login(ctx context.Context, input schemas.LoginUser) (models.User, string, error) {
	if err := required(input.Username, "username"); err != nil {
		return models.User{}, "", err
	}
	if err := required(input.Password, "password"); err != nil {
		return models.User{}, "", err
	}
	user, err := service.users.FindByUsername(ctx, *input.Username)
	if errors.Is(err, exceptions.ErrUserNotFound) {
		return models.User{}, "", exceptions.ErrInvalidCredentials
	}
	if err != nil {
		return models.User{}, "", err
	}
	if !password.Matches(user.PasswordHash, *input.Password) {
		return models.User{}, "", exceptions.ErrInvalidCredentials
	}
	signed, err := service.IssueToken(user)
	return user, signed, err
}

func (service *UserService) IssueToken(user models.User) (string, error) {
	return service.tokens.Issue(schemas.TokenClaims{
		ID: user.ID, Username: user.Username, Privileges: user.Privileges,
		PasswordVersion: user.PasswordVersion,
	})
}

func (service *UserService) GetAll(ctx context.Context) ([]models.User, error) {
	return service.users.GetAll(ctx)
}

func (service *UserService) GetByID(ctx context.Context, userID int64) (models.User, error) {
	return service.users.FindByID(ctx, userID)
}

func (service *UserService) Update(ctx context.Context, userID int64, input schemas.UpdateUser, actor models.AuthUser) (models.User, error) {
	if actor.ID != userID && actor.Privileges != 1 {
		return models.User{}, exceptions.ErrForbidden
	}
	if err := validateUserFields(input.Username, input.Password, input.Email); err != nil {
		return models.User{}, err
	}
	privileges, err := requestedPrivileges(input.Privileges, actor)
	if err != nil {
		return models.User{}, err
	}
	var hash *string
	if input.Password != nil {
		value, err := password.Hash(*input.Password)
		if err != nil {
			return models.User{}, err
		}
		hash = &value
	}
	return service.users.Update(ctx, userID, input, hash, privileges)
}

func (service *UserService) Delete(ctx context.Context, userID int64, actor models.AuthUser) error {
	if actor.ID != userID && actor.Privileges != 1 {
		return exceptions.ErrForbidden
	}
	return service.users.Delete(ctx, userID)
}
