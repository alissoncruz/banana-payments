package pix

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

type MercadoPago struct {
	accessToken string
	baseURL     string
	client      *http.Client
}

func NewMercadoPago(accessToken string) *MercadoPago {
	return &MercadoPago{
		accessToken: accessToken,
		baseURL:     "https://api.mercadopago.com",
		client:      &http.Client{Timeout: 15 * time.Second},
	}
}

func (m *MercadoPago) CreatePix(input CreatePixInput) (ProviderPayment, error) {
	body := map[string]any{
		"transaction_amount": centsToAmount(input.AmountCents),
		"description":        input.Description,
		"payment_method_id":  "pix",
		"external_reference": input.ExternalRef,
		"notification_url":   input.NotificationURL,
		"date_of_expiration": input.ExpiresAt.Format("2006-01-02T15:04:05.000-07:00"),
		"payer": map[string]any{
			"email": input.PayerEmail,
		},
	}
	var payload mpPayment
	if err := m.do(http.MethodPost, "/v1/payments", input.IdempotencyKey, body, &payload); err != nil {
		return ProviderPayment{}, err
	}
	return payload.toProvider(), nil
}

func (m *MercadoPago) GetPayment(id string) (ProviderPayment, error) {
	var payload mpPayment
	if err := m.do(http.MethodGet, "/v1/payments/"+id, "", nil, &payload); err != nil {
		return ProviderPayment{}, err
	}
	return payload.toProvider(), nil
}

func (m *MercadoPago) CancelPayment(id string) error {
	return m.do(http.MethodPut, "/v1/payments/"+id, "", map[string]any{"status": "cancelled"}, nil)
}

func (m *MercadoPago) do(method, path, idempotency string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, m.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+m.accessToken)
	req.Header.Set("Content-Type", "application/json")
	if idempotency != "" {
		req.Header.Set("X-Idempotency-Key", idempotency)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("mercadopago status %d", resp.StatusCode)
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

type mpPayment struct {
	ID                 json.Number `json:"id"`
	Status             string      `json:"status"`
	TransactionAmount  float64     `json:"transaction_amount"`
	CurrencyID         string      `json:"currency_id"`
	ExternalReference  string      `json:"external_reference"`
	PointOfInteraction struct {
		TransactionData struct {
			QRCode       string `json:"qr_code"`
			QRCodeBase64 string `json:"qr_code_base64"`
		} `json:"transaction_data"`
	} `json:"point_of_interaction"`
}

func (p mpPayment) toProvider() ProviderPayment {
	return ProviderPayment{
		ID:           p.ID.String(),
		Status:       p.Status,
		AmountCents:  amountToCents(p.TransactionAmount),
		Currency:     p.CurrencyID,
		ExternalRef:  p.ExternalReference,
		QRCode:       p.PointOfInteraction.TransactionData.QRCode,
		QRCodeBase64: p.PointOfInteraction.TransactionData.QRCodeBase64,
	}
}

func centsToAmount(cents int64) float64 {
	return float64(cents) / 100
}

func amountToCents(amount float64) int64 {
	return int64(math.Round(amount * 100))
}

type HTTPNotifier struct {
	url    string
	secret string
	client *http.Client
}

func NewHTTPNotifier(url, secret string) *HTTPNotifier {
	return &HTTPNotifier{
		url:    strings.TrimRight(url, "/"),
		secret: secret,
		client: &http.Client{Timeout: 15 * time.Second},
	}
}

func (n *HTTPNotifier) Notify(charge Charge) error {
	if n.url == "" {
		return fmt.Errorf("backend notify url is empty")
	}
	payload := map[string]any{
		"charge_id":            charge.ID,
		"external_id":          charge.ExternalID,
		"status":               charge.Status,
		"amount_cents":         charge.AmountCents,
		"currency":             charge.Currency,
		"provider_payment_id":  charge.ProviderPaymentID,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	endpoint := n.url
	if !strings.HasSuffix(endpoint, "/confirm") {
		endpoint += "/confirm"
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+n.secret)
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("backend notify status %d", resp.StatusCode)
	}
	return nil
}
