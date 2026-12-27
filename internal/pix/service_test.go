package pix

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func setup(t *testing.T) (*Service, *MemoryStore, *fakeProvider, *fakeNotifier, *fakeClock) {
	t.Helper()
	store := NewMemoryStore()
	provider := newFakeProvider()
	notifier := &fakeNotifier{}
	clock := &fakeClock{now: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)}
	service := NewService(store, provider, notifier, 30*time.Minute, "https://pix.example").WithClock(clock)
	return service, store, provider, notifier, clock
}

func TestCreateCharge(t *testing.T) {
	service, _, _, _, _ := setup(t)
	charge, err := service.CreateCharge(CreateChargeInput{
		ExternalID:  "cart_1",
		AmountCents: 4200,
		Currency:    "BRL",
		Description: "Pedido Lua Delivery",
		PayerEmail:  "cliente@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if charge.Status != StatusPending {
		t.Fatalf("status = %s", charge.Status)
	}
	if charge.QRCode == "" || charge.QRCodeBase64 == "" {
		t.Fatal("expected pix qr data")
	}
	if charge.AmountCents != 4200 {
		t.Fatalf("amount = %d", charge.AmountCents)
	}
}

func TestInvalidWebhookSignature(t *testing.T) {
	service, store, _, _, _ := setup(t)
	api := NewAPI(service, store, "internal-secret", "webhook-secret")
	req := httptest.NewRequest(http.MethodPost, "/webhooks/mercadopago?data.id=1001", bytes.NewReader([]byte(`{"data":{"id":"1001"}}`)))
	req.Header.Set("x-signature", "ts=1700000000,v1=deadbeef")
	req.Header.Set("x-request-id", "req-1")
	rec := httptest.NewRecorder()
	api.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestAmountMismatchDoesNotMarkPaid(t *testing.T) {
	service, _, provider, notifier, _ := setup(t)
	charge, err := service.CreateCharge(CreateChargeInput{
		ExternalID:  "cart_2",
		AmountCents: 5000,
		Currency:    "BRL",
		PayerEmail:  "cliente@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	provider.approve(charge.ProviderPaymentID, 100, "BRL")
	updated, err := service.HandleProviderPayment(charge.ProviderPaymentID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != StatusMismatch {
		t.Fatalf("status = %s", updated.Status)
	}
	if notifier.count() != 1 {
		t.Fatalf("notify calls = %d", notifier.count())
	}
}

func TestChargeExpires(t *testing.T) {
	service, _, _, _, clock := setup(t)
	charge, err := service.CreateCharge(CreateChargeInput{
		ExternalID:  "cart_3",
		AmountCents: 1500,
		Currency:    "BRL",
		PayerEmail:  "cliente@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	clock.now = clock.now.Add(31 * time.Minute)
	got, err := service.GetCharge(charge.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusExpired {
		t.Fatalf("status = %s", got.Status)
	}
}

func TestRepeatedWebhookKeepsSingleNotification(t *testing.T) {
	service, store, provider, notifier, _ := setup(t)
	charge, err := service.CreateCharge(CreateChargeInput{
		ExternalID:  "cart_4",
		AmountCents: 3200,
		Currency:    "BRL",
		PayerEmail:  "cliente@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	provider.approve(charge.ProviderPaymentID, 3200, "BRL")

	secret := "webhook-secret"
	api := NewAPI(service, store, "internal-secret", secret)
	body := []byte(`{"type":"payment","data":{"id":"` + charge.ProviderPaymentID + `"}}`)
	for i := 0; i < 2; i++ {
		ts := "1700000000"
		reqID := "req-repeat"
		sig := SignWebhook(charge.ProviderPaymentID, reqID, ts, secret)
		req := httptest.NewRequest(http.MethodPost, "/webhooks/mercadopago?data.id="+charge.ProviderPaymentID, bytes.NewReader(body))
		req.Header.Set("x-signature", "ts="+ts+",v1="+sig)
		req.Header.Set("x-request-id", reqID)
		rec := httptest.NewRecorder()
		api.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
		}
	}
	got, err := service.GetCharge(charge.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusPaid {
		t.Fatalf("status = %s", got.Status)
	}
	if notifier.count() != 1 {
		t.Fatalf("notify calls = %d", notifier.count())
	}
}

func TestCreateChargeRequiresAuth(t *testing.T) {
	service, store, _, _, _ := setup(t)
	api := NewAPI(service, store, "internal-secret", "webhook-secret")
	payload, _ := json.Marshal(CreateChargeInput{
		ExternalID:  "cart_5",
		AmountCents: 1000,
		Currency:    "BRL",
		PayerEmail:  "cliente@example.com",
	})
	req := httptest.NewRequest(http.MethodPost, "/internal/charges", bytes.NewReader(payload))
	rec := httptest.NewRecorder()
	api.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestExpiredChargeCanBeRecreated(t *testing.T) {
	service, _, _, _, clock := setup(t)
	first, err := service.CreateCharge(CreateChargeInput{
		ExternalID:  "cart_7",
		AmountCents: 1800,
		Currency:    "BRL",
		PayerEmail:  "cliente@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	clock.now = clock.now.Add(31 * time.Minute)
	second, err := service.CreateCharge(CreateChargeInput{
		ExternalID:  "cart_7",
		AmountCents: 1800,
		Currency:    "BRL",
		PayerEmail:  "cliente@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.ID == first.ID {
		t.Fatal("expected a new charge after expiration")
	}
	if second.Status != StatusPending {
		t.Fatalf("status = %s", second.Status)
	}
}

func TestCartChangeCancelsPreviousCharge(t *testing.T) {
	service, _, _, _, _ := setup(t)
	first, err := service.CreateCharge(CreateChargeInput{
		ExternalID:  "cart_6",
		AmountCents: 2000,
		Currency:    "BRL",
		PayerEmail:  "cliente@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.CreateCharge(CreateChargeInput{
		ExternalID:  "cart_6",
		AmountCents: 3500,
		Currency:    "BRL",
		PayerEmail:  "cliente@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.ID == first.ID {
		t.Fatal("expected a new charge after amount change")
	}
	old, err := service.GetCharge(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if old.Status != StatusCancelled {
		t.Fatalf("old status = %s", old.Status)
	}
}
