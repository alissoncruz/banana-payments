package pix

import "time"

const (
	StatusPending   = "pending"
	StatusPaid      = "paid"
	StatusExpired   = "expired"
	StatusCancelled = "cancelled"
	StatusMismatch  = "mismatch"
	StatusLate      = "late"
)

type Charge struct {
	ID                 string
	ExternalID         string
	AmountCents        int64
	Currency           string
	Description        string
	PayerEmail         string
	Status             string
	QRCode             string
	QRCodeBase64       string
	ProviderPaymentID  string
	ExpiresAt          time.Time
	NotifiedAt         *time.Time
	NotifyAttempts     int
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type CreateChargeInput struct {
	ExternalID  string `json:"external_id"`
	AmountCents int64  `json:"amount_cents"`
	Currency    string `json:"currency"`
	Description string `json:"description"`
	PayerEmail  string `json:"payer_email"`
}

type ChargeResponse struct {
	ID                string    `json:"id"`
	ExternalID        string    `json:"external_id"`
	AmountCents       int64     `json:"amount_cents"`
	Currency          string    `json:"currency"`
	Status            string    `json:"status"`
	QRCode            string    `json:"qr_code"`
	QRCodeBase64      string    `json:"qr_code_base64"`
	ProviderPaymentID string    `json:"provider_payment_id"`
	ExpiresAt         time.Time `json:"expires_at"`
}

func (c Charge) Response() ChargeResponse {
	return ChargeResponse{
		ID:                c.ID,
		ExternalID:        c.ExternalID,
		AmountCents:       c.AmountCents,
		Currency:          c.Currency,
		Status:            c.Status,
		QRCode:            c.QRCode,
		QRCodeBase64:      c.QRCodeBase64,
		ProviderPaymentID: c.ProviderPaymentID,
		ExpiresAt:         c.ExpiresAt.UTC(),
	}
}

type ProviderPayment struct {
	ID            string
	Status        string
	AmountCents   int64
	Currency      string
	ExternalRef   string
	QRCode        string
	QRCodeBase64  string
}

type Provider interface {
	CreatePix(input CreatePixInput) (ProviderPayment, error)
	GetPayment(id string) (ProviderPayment, error)
	CancelPayment(id string) error
}

type CreatePixInput struct {
	AmountCents    int64
	Description    string
	PayerEmail     string
	ExternalRef    string
	ExpiresAt      time.Time
	NotificationURL string
	IdempotencyKey string
}

type Store interface {
	Insert(charge Charge) error
	Update(charge Charge) error
	Get(id string) (Charge, error)
	GetByExternalID(externalID string) (Charge, error)
	GetByProviderPaymentID(providerID string) (Charge, error)
	ListPending() ([]Charge, error)
	ListUnnotifiedPaid() ([]Charge, error)
	Ping() error
}

type Notifier interface {
	Notify(charge Charge) error
}

type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now().UTC() }
