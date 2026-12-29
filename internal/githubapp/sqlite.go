package githubapp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/ijon6k/gopod/pkg/crypto"
)

// Repository persists GitHub App integrations.
type Repository interface {
	List(ctx context.Context) ([]GitHubApp, error)
	Get(ctx context.Context, id string) (*GitHubApp, error)
	GetByAppID(ctx context.Context, appID int64) (*GitHubApp, error)
	GetByInstallationID(ctx context.Context, installationID int64) (*GitHubApp, error)
	Create(ctx context.Context, app GitHubApp) error
	UpdateInstallation(ctx context.Context, id string, installationID int64, ownerLogin, ownerType string) error
	Delete(ctx context.Context, id string) error
}

// StateStore optionally persists one-time manifest CSRF states so setup flows
// survive process/container restarts.
type StateStore interface {
	SaveState(ctx context.Context, state string, expiresAt time.Time) error
	ConsumeState(ctx context.Context, state string) (bool, error)
}

// SQLiteRepository implements Repository backed by SQLite with AES-GCM secret encryption.
type SQLiteRepository struct {
	db *sql.DB
}

// NewSQLiteRepository constructs a new SQLiteRepository.
func NewSQLiteRepository(db *sql.DB) *SQLiteRepository {
	return &SQLiteRepository{db: db}
}

const selectCols = "id, name, slug, app_id, client_id, client_secret_enc, webhook_secret_enc, private_key_enc, installation_id, html_url, owner_login, owner_type, created_at, updated_at"

func scanApp(scan func(dest ...any) error) (GitHubApp, error) {
	var app GitHubApp
	var clientSecretEnc, webhookSecretEnc, privateKeyEnc string
	if err := scan(
		&app.ID, &app.Name, &app.Slug, &app.AppID, &app.ClientID,
		&clientSecretEnc, &webhookSecretEnc, &privateKeyEnc,
		&app.InstallationID, &app.HTMLURL, &app.OwnerLogin, &app.OwnerType,
		&app.CreatedAt, &app.UpdatedAt,
	); err != nil {
		return app, err
	}

	if clientSecretEnc != "" {
		if dec, err := crypto.Decrypt(clientSecretEnc); err == nil {
			app.ClientSecret = dec
		} else {
			app.SecretError = true
		}
	}
	if webhookSecretEnc != "" {
		app.HasWebhookSecret = true
		if dec, err := crypto.Decrypt(webhookSecretEnc); err == nil {
			app.WebhookSecret = dec
		} else {
			log.Printf("[WARN] failed to decrypt webhook_secret for github app %s: %v", app.ID, err)
			app.SecretError = true
		}
	}
	if privateKeyEnc != "" {
		app.HasPrivateKey = true
		if dec, err := crypto.Decrypt(privateKeyEnc); err == nil {
			app.PrivateKey = dec
		} else {
			log.Printf("[WARN] failed to decrypt private_key for github app %s: %v", app.ID, err)
			app.SecretError = true
		}
	}
	app.Connected = app.AppID > 0 && app.InstallationID > 0 && app.HasPrivateKey && !app.SecretError
	if app.Slug != "" {
		app.InstallURL = fmt.Sprintf("https://github.com/apps/%s/installations/new", app.Slug)
	}
	return app, nil
}

func (r *SQLiteRepository) List(ctx context.Context) ([]GitHubApp, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT "+selectCols+" FROM github_apps ORDER BY created_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []GitHubApp
	for rows.Next() {
		app, err := scanApp(rows.Scan)
		if err != nil {
			return nil, err
		}
		list = append(list, app)
	}
	if list == nil {
		list = []GitHubApp{}
	}
	return list, rows.Err()
}

func (r *SQLiteRepository) Get(ctx context.Context, id string) (*GitHubApp, error) {
	row := r.db.QueryRowContext(ctx, "SELECT "+selectCols+" FROM github_apps WHERE id = ?", id)
	app, err := scanApp(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &app, nil
}

func (r *SQLiteRepository) GetByAppID(ctx context.Context, appID int64) (*GitHubApp, error) {
	row := r.db.QueryRowContext(ctx, "SELECT "+selectCols+" FROM github_apps WHERE app_id = ? LIMIT 1", appID)
	app, err := scanApp(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &app, nil
}

func (r *SQLiteRepository) GetByInstallationID(ctx context.Context, installationID int64) (*GitHubApp, error) {
	row := r.db.QueryRowContext(ctx, "SELECT "+selectCols+" FROM github_apps WHERE installation_id = ? LIMIT 1", installationID)
	app, err := scanApp(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &app, nil
}

func (r *SQLiteRepository) Create(ctx context.Context, app GitHubApp) error {
	encClientSecret, err := crypto.Encrypt(app.ClientSecret)
	if err != nil {
		return fmt.Errorf("encrypt client_secret: %w", err)
	}
	encWebhookSecret, err := crypto.Encrypt(app.WebhookSecret)
	if err != nil {
		return fmt.Errorf("encrypt webhook_secret: %w", err)
	}
	encPrivateKey, err := crypto.Encrypt(app.PrivateKey)
	if err != nil {
		return fmt.Errorf("encrypt private_key: %w", err)
	}
	now := time.Now().UTC()
	if app.CreatedAt.IsZero() {
		app.CreatedAt = now
	}
	if app.UpdatedAt.IsZero() {
		app.UpdatedAt = now
	}
	_, err = r.db.ExecContext(ctx,
		`INSERT INTO github_apps (
			id, name, slug, app_id, client_id, client_secret_enc, webhook_secret_enc,
			private_key_enc, installation_id, html_url, owner_login, owner_type, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		app.ID, app.Name, app.Slug, app.AppID, app.ClientID, encClientSecret, encWebhookSecret,
		encPrivateKey, app.InstallationID, app.HTMLURL, app.OwnerLogin, app.OwnerType, app.CreatedAt, app.UpdatedAt,
	)
	return err
}

func (r *SQLiteRepository) UpdateInstallation(ctx context.Context, id string, installationID int64, ownerLogin, ownerType string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE github_apps SET
			installation_id = ?,
			owner_login = CASE WHEN ? != '' THEN ? ELSE owner_login END,
			owner_type = CASE WHEN ? != '' THEN ? ELSE owner_type END,
			updated_at = ?
		WHERE id = ?`,
		installationID, ownerLogin, ownerLogin, ownerType, ownerType, time.Now().UTC(), id,
	)
	return err
}

func (r *SQLiteRepository) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM github_apps WHERE id = ?", id)
	return err
}

// SaveState persists a one-time GitHub App manifest CSRF state and prunes expired rows.
func (r *SQLiteRepository) SaveState(ctx context.Context, state string, expiresAt time.Time) error {
	now := time.Now().UTC()
	_, _ = r.db.ExecContext(ctx, "DELETE FROM github_app_states WHERE expires_at <= ?", now)
	_, err := r.db.ExecContext(ctx,
		"INSERT OR REPLACE INTO github_app_states (state, expires_at) VALUES (?, ?)",
		state, expiresAt.UTC(),
	)
	return err
}

// ConsumeState atomically validates and deletes a one-time manifest CSRF state.
func (r *SQLiteRepository) ConsumeState(ctx context.Context, state string) (bool, error) {
	now := time.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	var expiresAt time.Time
	err = tx.QueryRowContext(ctx, "SELECT expires_at FROM github_app_states WHERE state = ?", state).Scan(&expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return false, nil
	}
	if err != nil {
		_ = tx.Rollback()
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM github_app_states WHERE state = ?", state); err != nil {
		_ = tx.Rollback()
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return now.Before(expiresAt), nil
}
