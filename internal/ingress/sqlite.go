package ingress

import (
	"context"
	"database/sql"
)

// SQLiteRepository implements ingress.Repository using SQLite.
type SQLiteRepository struct {
	db *sql.DB
}

// NewSQLiteRepository creates a new SQLite repository for ingress domains.
func NewSQLiteRepository(db *sql.DB) *SQLiteRepository {
	return &SQLiteRepository{db: db}
}

const domainSelectCols = "d.id, d.project_id, COALESCE(p.name, ''), d.service_id, COALESCE(s.name, ''), d.target_container, d.hostname, d.container_port, d.tls, d.https_redirect, d.path_prefix, d.strip_path_prefix, d.websocket, d.cors, d.hsts, d.basic_auth, d.basic_auth_user, d.basic_auth_pass, d.dns_status, COALESCE(d.dns_provider_id, ''), COALESCE(d.dns_record_id, ''), COALESCE(d.dns_proxied, 0), COALESCE(d.maintenance_enabled, 0), COALESCE(d.maintenance_html, ''), d.created_at"

const domainFromJoin = " FROM domains d LEFT JOIN services s ON s.id = d.service_id LEFT JOIN projects p ON p.id = d.project_id"

func (r *SQLiteRepository) List(ctx context.Context, projectID string) ([]Domain, error) {
	var query string
	var args []interface{}
	if projectID != "" {
		query = "SELECT " + domainSelectCols + domainFromJoin + " WHERE d.project_id = ? ORDER BY d.created_at DESC"
		args = append(args, projectID)
	} else {
		query = "SELECT " + domainSelectCols + domainFromJoin + " ORDER BY d.created_at DESC"
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Domain
	for rows.Next() {
		var d Domain
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.ProjectName, &d.ServiceID, &d.ServiceName, &d.TargetContainer, &d.Hostname, &d.ContainerPort, &d.TLS, &d.HTTPSRedirect, &d.PathPrefix, &d.StripPathPrefix, &d.WebSocket, &d.CORS, &d.HSTS, &d.BasicAuth, &d.BasicAuthUser, &d.BasicAuthPass, &d.DNSStatus, &d.DNSProviderID, &d.DNSRecordID, &d.DNSProxied, &d.MaintenanceEnabled, &d.MaintenanceHTML, &d.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, d)
	}
	if list == nil {
		list = []Domain{}
	}
	return list, rows.Err()
}

func (r *SQLiteRepository) Get(ctx context.Context, id string) (*Domain, error) {
	var d Domain
	err := r.db.QueryRowContext(ctx,
		"SELECT "+domainSelectCols+domainFromJoin+" WHERE d.id = ?", id).
		Scan(&d.ID, &d.ProjectID, &d.ProjectName, &d.ServiceID, &d.ServiceName, &d.TargetContainer, &d.Hostname, &d.ContainerPort, &d.TLS, &d.HTTPSRedirect, &d.PathPrefix, &d.StripPathPrefix, &d.WebSocket, &d.CORS, &d.HSTS, &d.BasicAuth, &d.BasicAuthUser, &d.BasicAuthPass, &d.DNSStatus, &d.DNSProviderID, &d.DNSRecordID, &d.DNSProxied, &d.MaintenanceEnabled, &d.MaintenanceHTML, &d.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *SQLiteRepository) Create(ctx context.Context, d Domain) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO domains (id, project_id, service_id, target_container, hostname, container_port, tls, https_redirect, path_prefix, strip_path_prefix, websocket, cors, hsts, basic_auth, basic_auth_user, basic_auth_pass, dns_status, dns_provider_id, dns_record_id, dns_proxied, maintenance_enabled, maintenance_html)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.ProjectID, d.ServiceID, d.TargetContainer, d.Hostname, d.ContainerPort, d.TLS, d.HTTPSRedirect, d.PathPrefix, d.StripPathPrefix, d.WebSocket, d.CORS, d.HSTS, d.BasicAuth, d.BasicAuthUser, d.BasicAuthPass, d.DNSStatus, d.DNSProviderID, d.DNSRecordID, d.DNSProxied, d.MaintenanceEnabled, d.MaintenanceHTML,
	)
	return err
}

func (r *SQLiteRepository) Update(ctx context.Context, d Domain) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE domains SET
			project_id = ?, service_id = ?, target_container = ?, hostname = ?, container_port = ?,
			tls = ?, https_redirect = ?, path_prefix = ?, strip_path_prefix = ?,
			websocket = ?, cors = ?, hsts = ?, basic_auth = ?, basic_auth_user = ?,
			basic_auth_pass = ?, dns_status = ?, dns_provider_id = ?, dns_record_id = ?, dns_proxied = ?,
			maintenance_enabled = ?, maintenance_html = ?
		 WHERE id = ?`,
		d.ProjectID, d.ServiceID, d.TargetContainer, d.Hostname, d.ContainerPort,
		d.TLS, d.HTTPSRedirect, d.PathPrefix, d.StripPathPrefix,
		d.WebSocket, d.CORS, d.HSTS, d.BasicAuth, d.BasicAuthUser,
		d.BasicAuthPass, d.DNSStatus, d.DNSProviderID, d.DNSRecordID, d.DNSProxied,
		d.MaintenanceEnabled, d.MaintenanceHTML, d.ID,
	)
	return err
}

func (r *SQLiteRepository) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM domains WHERE id = ?", id)
	return err
}
