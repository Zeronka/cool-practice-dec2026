package repository

import (
	"context"
	"errors"
	"fmt"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/schemas"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const userColumns = "id, username, password, email, registered_at, privileges, password_version"

func scanUser(row pgx.Row) (models.User, error) {
	var user models.User
	err := row.Scan(
		&user.ID,
		&user.Username,
		&user.PasswordHash,
		&user.Email,
		&user.RegisteredAt,
		&user.Privileges,
		&user.PasswordVersion,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.User{}, exceptions.ErrUserNotFound
	}
	var pgError *pgconn.PgError
	if errors.As(err, &pgError) && pgError.Code == "23505" {
		switch pgError.ConstraintName {
		case "users_username_key":
			return models.User{}, exceptions.ErrUsernameTaken
		case "users_email_key":
			return models.User{}, exceptions.ErrEmailTaken
		}
	}
	return user, err
}

func (repository *UserRepository) FindByID(ctx context.Context, userID int64) (models.User, error) {
	query := "SELECT " + userColumns + " FROM users WHERE id = $1"
	return scanUser(repository.db.QueryRow(ctx, query, userID))
}

func (repository *UserRepository) FindByUsername(ctx context.Context, username string) (models.User, error) {
	query := "SELECT " + userColumns + " FROM users WHERE username = $1"
	return scanUser(repository.db.QueryRow(ctx, query, username))
}

func (repository *UserRepository) GetAll(ctx context.Context) ([]models.User, error) {
	rows, err := repository.db.Query(ctx, "SELECT "+userColumns+" FROM users ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := make([]models.User, 0)
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (repository *UserRepository) Create(ctx context.Context, input schemas.CreateUser, hash string, privileges int) (models.User, error) {
	query := `INSERT INTO users (username, password, email, privileges)
		VALUES ($1, $2, $3, $4) RETURNING ` + userColumns
	return scanUser(repository.db.QueryRow(ctx, query, *input.Username, hash, *input.Email, privileges))
}

func (repository *UserRepository) Update(ctx context.Context, userID int64, input schemas.UpdateUser, hash *string, privileges *int) (models.User, error) {
	query := `
		UPDATE users SET
			username = COALESCE($2, username),
			email = COALESCE($3, email),
			password = COALESCE($4, password),
			privileges = COALESCE($5, privileges),
			password_version = password_version + CASE WHEN $4::text IS NULL THEN 0 ELSE 1 END
		WHERE id = $1
		RETURNING ` + userColumns
	return scanUser(repository.db.QueryRow(ctx, query, userID, input.Username, input.Email, hash, privileges))
}

func (repository *UserRepository) Delete(ctx context.Context, userID int64) error {
	tx, err := repository.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())

	var id int64
	err = tx.QueryRow(ctx, "SELECT id FROM users WHERE id = $1 FOR UPDATE", userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return exceptions.ErrUserNotFound
	}
	if err != nil {
		return err
	}

	rows, err := tx.Query(ctx, `SELECT c.id FROM chats c
		JOIN chat_members m ON m.chat_id = c.id
		WHERE m.user_id = $1 AND c.type = 'private'
		ORDER BY c.id FOR UPDATE OF c`, userID)
	if err != nil {
		return err
	}
	chatIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}

	for _, query := range []string{
		"DELETE FROM messages WHERE user_id = $1",
		"DELETE FROM chat_members WHERE user_id = $1",
	} {
		if _, err := tx.Exec(ctx, query, userID); err != nil {
			return fmt.Errorf("delete user data: %w", err)
		}
	}
	if err := CleanupPrivateChats(ctx, tx, chatIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM chats WHERE owner_id = $1", userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM users WHERE id = $1", userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
