package dns

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/ijon6k/gopod/pkg/crypto"
)

// SQLiteRepository implements dns.Repository backed by SQLite.
type SQLiteRepository struct {
	db *sql.DB
}

// NewSQLiteRepository creates a SQLiteRepository for DNS providers.
func NewSQLiteRepository(db *sql.DB) *SQLiteRepository {
	return &SQLiteRepository{db: db}
}

func scanProvider(row interface{ Scan(...any) error }) (*DNSProvider, error) {
	var p DNSProvider
	var credsEnc, cfgJSON string
	if err := row.Scan(&p.ID, &p.Name, &p.ProviderType, &credsEnc, &cfgJSON, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if credsEnc != "" {
		dec, err := crypto.Decrypt(credsEnc)
		if err != nil {
			return nil, fmt.Errorf("decrypt dns provider credentials: %w", err)
		}
		if dec != "" {
			_ = json.Unmarshal([]byte(dec), &p.Credentials)
		}
	}
	p.HasCredentials = len(p.Credentials) > 0
	if cfgJSON != "" && cfgJSON != "{}" {
		_ = json.Unmarshal([]byte(cfgJSON), &p.Config)
	}
	return &p, nil
}

func (r *SQLiteRepository) List(ctx context.Context) ([]DNSProvider, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT id, name, provider_type, COALESCE(credentials_encrypted, ''), COALESCE(config_json, '{}'), created_at, updated_at FROM dns_providers ORDER BY created_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []DNSProvider
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	if out == nil {
		out = []DNSProvider{}
	}
	return out, rows.Err()
}

func (r *SQLiteRepository) Get(ctx context.Context, id string) (*DNSProvider, error) {
	row := r.db.QueryRowContext(ctx, "SELECT id, name, provider_type, COALESCE(credentials_encrypted, ''), COALESCE(config_json, '{}'), created_at, updated_at FROM dns_providers WHERE id = ?", id)
	p, err := scanProvider(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return p, err
}

func (r *SQLiteRepository) Create(ctx context.Context, p DNSProvider) error {
	credsJSON, _ := json.Marshal(p.Credentials)
	credsEnc, err := crypto.Encrypt(string(credsJSON))
	if err != nil {
		return fmt.Errorf("encrypt dns credentials: %w", err)
	}
	cfgJSON, _ := json.Marshal(p.Config)
	if len(p.Config) == 0 {
		cfgJSON = []byte("{}")
	}
	_, err = r.db.ExecContext(ctx,
		`INSERT INTO dns_providers (id, name, provider_type, credentials_encrypted, config_json, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		p.ID, p.Name, p.ProviderType, credsEnc, string(cfgJSON),
	)
	return err
}

func (r *SQLiteRepository) Update(ctx context.Context, p DNSProvider) error {
	credsJSON, _ := json.Marshal(p.Credentials)
	credsEnc, err := crypto.Encrypt(string(credsJSON))
	if err != nil {
		return fmt.Errorf("encrypt dns credentials: %w", err)
	}
	cfgJSON, _ := json.Marshal(p.Config)
	if len(p.Config) == 0 {
		cfgJSON = []byte("{}")
	}
	_, err = r.db.ExecContext(ctx,
		`UPDATE dns_providers SET name = ?, provider_type = ?, credentials_encrypted = ?, config_json = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		p.Name, p.ProviderType, credsEnc, string(cfgJSON), p.ID,
	)
	return err
}

func (r *SQLiteRepository) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM dns_providers WHERE id = ?", id)
	return err
}
