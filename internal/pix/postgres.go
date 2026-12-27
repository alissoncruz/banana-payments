package pix

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS pix.charges (
  id TEXT PRIMARY KEY,
  external_id TEXT NOT NULL,
  amount_cents BIGINT NOT NULL,
  currency TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  payer_email TEXT NOT NULL,
  status TEXT NOT NULL,
  qr_code TEXT NOT NULL DEFAULT '',
  qr_code_base64 TEXT NOT NULL DEFAULT '',
  provider_payment_id TEXT NOT NULL DEFAULT '',
  expires_at TIMESTAMPTZ NOT NULL,
  notified_at TIMESTAMPTZ,
  notify_attempts INT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS charges_external_id_idx ON pix.charges (external_id, created_at DESC);
CREATE INDEX IF NOT EXISTS charges_provider_payment_id_idx ON pix.charges (provider_payment_id);
CREATE INDEX IF NOT EXISTS charges_status_idx ON pix.charges (status);
`

type PostgresStore struct {
	pool *pgxpool.Pool
}

func OpenPostgres(ctx context.Context, databaseURL string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	store := &PostgresStore{pool: pool}
	if err := store.Ping(); err != nil {
		pool.Close()
		return nil, err
	}
	if err := store.ensureSchema(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return store, nil
}

func (s *PostgresStore) ensureSchema(ctx context.Context) error {
	var schemaExists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'pix')`).Scan(&schemaExists); err != nil {
		return err
	}
	if !schemaExists {
		if _, err := s.pool.Exec(ctx, `CREATE SCHEMA pix`); err != nil {
			return fmt.Errorf("create pix schema: %w", err)
		}
	}
	if _, err := s.pool.Exec(ctx, schemaSQL); err != nil {
		return err
	}
	return nil
}

func (s *PostgresStore) Close() { s.pool.Close() }

func (s *PostgresStore) Ping() error {
	return s.pool.Ping(context.Background())
}

func (s *PostgresStore) Insert(charge Charge) error {
	_, err := s.pool.Exec(context.Background(), `
INSERT INTO pix.charges (
  id, external_id, amount_cents, currency, description, payer_email, status,
  qr_code, qr_code_base64, provider_payment_id, expires_at, notified_at,
  notify_attempts, created_at, updated_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		charge.ID, charge.ExternalID, charge.AmountCents, charge.Currency, charge.Description,
		charge.PayerEmail, charge.Status, charge.QRCode, charge.QRCodeBase64, charge.ProviderPaymentID,
		charge.ExpiresAt, charge.NotifiedAt, charge.NotifyAttempts, charge.CreatedAt, charge.UpdatedAt)
	return err
}

func (s *PostgresStore) Update(charge Charge) error {
	tag, err := s.pool.Exec(context.Background(), `
UPDATE pix.charges SET
  status=$2, qr_code=$3, qr_code_base64=$4, provider_payment_id=$5, expires_at=$6,
  notified_at=$7, notify_attempts=$8, updated_at=$9
WHERE id=$1`,
		charge.ID, charge.Status, charge.QRCode, charge.QRCodeBase64, charge.ProviderPaymentID,
		charge.ExpiresAt, charge.NotifiedAt, charge.NotifyAttempts, charge.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) Get(id string) (Charge, error) {
	return s.scanOne(`SELECT `+chargeColumns+` FROM pix.charges WHERE id=$1`, id)
}

func (s *PostgresStore) GetByExternalID(externalID string) (Charge, error) {
	return s.scanOne(`SELECT `+chargeColumns+` FROM pix.charges WHERE external_id=$1 ORDER BY created_at DESC LIMIT 1`, externalID)
}

func (s *PostgresStore) GetByProviderPaymentID(providerID string) (Charge, error) {
	return s.scanOne(`SELECT `+chargeColumns+` FROM pix.charges WHERE provider_payment_id=$1`, providerID)
}

func (s *PostgresStore) ListPending() ([]Charge, error) {
	return s.scanMany(`SELECT `+chargeColumns+` FROM pix.charges WHERE status=$1`, StatusPending)
}

func (s *PostgresStore) ListUnnotifiedPaid() ([]Charge, error) {
	return s.scanMany(`SELECT `+chargeColumns+` FROM pix.charges WHERE notified_at IS NULL AND status IN ($1,$2,$3)`, StatusPaid, StatusLate, StatusMismatch)
}

const chargeColumns = `id, external_id, amount_cents, currency, description, payer_email, status, qr_code, qr_code_base64, provider_payment_id, expires_at, notified_at, notify_attempts, created_at, updated_at`

func (s *PostgresStore) scanOne(query string, args ...any) (Charge, error) {
	row := s.pool.QueryRow(context.Background(), query, args...)
	charge, err := scanCharge(row)
	if err == pgx.ErrNoRows {
		return Charge{}, ErrNotFound
	}
	return charge, err
}

func (s *PostgresStore) scanMany(query string, args ...any) ([]Charge, error) {
	rows, err := s.pool.Query(context.Background(), query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Charge
	for rows.Next() {
		charge, err := scanCharge(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, charge)
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanCharge(row scanner) (Charge, error) {
	var charge Charge
	var notified *time.Time
	err := row.Scan(
		&charge.ID, &charge.ExternalID, &charge.AmountCents, &charge.Currency, &charge.Description,
		&charge.PayerEmail, &charge.Status, &charge.QRCode, &charge.QRCodeBase64, &charge.ProviderPaymentID,
		&charge.ExpiresAt, &notified, &charge.NotifyAttempts, &charge.CreatedAt, &charge.UpdatedAt,
	)
	if err != nil {
		return Charge{}, err
	}
	charge.NotifiedAt = notified
	return charge, nil
}

func EnsureSchema(ctx context.Context, databaseURL string) error {
	store, err := OpenPostgres(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("open postgres: %w", err)
	}
	store.Close()
	return nil
}
