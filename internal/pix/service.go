package pix

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

type Service struct {
	store      Store
	provider   Provider
	notifier   Notifier
	clock      Clock
	expiration time.Duration
	notifyURL  string
}

func NewService(store Store, provider Provider, notifier Notifier, expiration time.Duration, publicBaseURL string) *Service {
	if expiration <= 0 {
		expiration = 30 * time.Minute
	}
	return &Service{
		store:      store,
		provider:   provider,
		notifier:   notifier,
		clock:      realClock{},
		expiration: expiration,
		notifyURL:  strings.TrimRight(publicBaseURL, "/") + "/webhooks/mercadopago",
	}
}

func (s *Service) WithClock(clock Clock) *Service {
	s.clock = clock
	return s
}

func (s *Service) CreateCharge(input CreateChargeInput) (Charge, error) {
	if err := validateCreate(input); err != nil {
		return Charge{}, err
	}
	now := s.clock.Now()
	if existing, err := s.store.GetByExternalID(input.ExternalID); err == nil {
		existing = s.refreshExpiry(existing, now)
		if existing.Status == StatusPending && existing.AmountCents == input.AmountCents && existing.Currency == input.Currency {
			return existing, nil
		}
		if existing.Status == StatusPending {
			if _, cancelErr := s.CancelCharge(existing.ID); cancelErr != nil {
				return Charge{}, cancelErr
			}
		}
		if existing.Status == StatusPaid {
			return existing, nil
		}
	} else if err != ErrNotFound {
		return Charge{}, err
	}

	id, err := newID("chg")
	if err != nil {
		return Charge{}, err
	}
	expiresAt := now.Add(s.expiration)
	created, err := s.provider.CreatePix(CreatePixInput{
		AmountCents:     input.AmountCents,
		Description:     input.Description,
		PayerEmail:      input.PayerEmail,
		ExternalRef:     id,
		ExpiresAt:       expiresAt,
		NotificationURL: s.notifyURL,
		IdempotencyKey:  id,
	})
	if err != nil {
		return Charge{}, fmt.Errorf("%w: %v", ErrProvider, err)
	}
	charge := Charge{
		ID:                id,
		ExternalID:        input.ExternalID,
		AmountCents:       input.AmountCents,
		Currency:          strings.ToUpper(input.Currency),
		Description:       input.Description,
		PayerEmail:        input.PayerEmail,
		Status:            StatusPending,
		QRCode:            created.QRCode,
		QRCodeBase64:      created.QRCodeBase64,
		ProviderPaymentID: created.ID,
		ExpiresAt:         expiresAt,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := s.store.Insert(charge); err != nil {
		return Charge{}, err
	}
	return charge, nil
}

func (s *Service) GetCharge(id string) (Charge, error) {
	charge, err := s.store.Get(id)
	if err != nil {
		return Charge{}, err
	}
	return s.refreshExpiry(charge, s.clock.Now()), nil
}

func (s *Service) CancelCharge(id string) (Charge, error) {
	charge, err := s.store.Get(id)
	if err != nil {
		return Charge{}, err
	}
	if charge.Status != StatusPending {
		return charge, nil
	}
	if charge.ProviderPaymentID != "" {
		_ = s.provider.CancelPayment(charge.ProviderPaymentID)
	}
	charge.Status = StatusCancelled
	charge.UpdatedAt = s.clock.Now()
	if err := s.store.Update(charge); err != nil {
		return Charge{}, err
	}
	return charge, nil
}

func (s *Service) HandleProviderPayment(providerPaymentID string) (Charge, error) {
	payment, err := s.provider.GetPayment(providerPaymentID)
	if err != nil {
		return Charge{}, fmt.Errorf("%w: %v", ErrProvider, err)
	}
	charge, err := s.store.GetByProviderPaymentID(providerPaymentID)
	if err != nil && payment.ExternalRef != "" {
		charge, err = s.store.Get(payment.ExternalRef)
	}
	if err != nil {
		return Charge{}, err
	}
	now := s.clock.Now()
	charge = s.refreshExpiry(charge, now)

	if payment.Status != "approved" {
		return charge, nil
	}
	if charge.Status == StatusPaid || charge.Status == StatusLate {
		return s.notifyIfNeeded(charge)
	}

	amountOK := payment.AmountCents == charge.AmountCents
	currencyOK := strings.EqualFold(payment.Currency, charge.Currency)
	idOK := payment.ID == charge.ProviderPaymentID || payment.ExternalRef == charge.ID
	if !amountOK || !currencyOK || !idOK {
		charge.Status = StatusMismatch
		charge.UpdatedAt = now
		if err := s.store.Update(charge); err != nil {
			return Charge{}, err
		}
		return s.notifyIfNeeded(charge)
	}
	if charge.Status == StatusExpired || charge.Status == StatusCancelled || now.After(charge.ExpiresAt) {
		charge.Status = StatusLate
	} else {
		charge.Status = StatusPaid
	}
	charge.UpdatedAt = now
	if err := s.store.Update(charge); err != nil {
		return Charge{}, err
	}
	return s.notifyIfNeeded(charge)
}

func (s *Service) Reconcile() error {
	now := s.clock.Now()
	pending, err := s.store.ListPending()
	if err != nil {
		return err
	}
	for _, charge := range pending {
		charge = s.refreshExpiry(charge, now)
		if charge.Status != StatusPending || charge.ProviderPaymentID == "" {
			continue
		}
		if _, err := s.HandleProviderPayment(charge.ProviderPaymentID); err != nil {
			continue
		}
	}
	unnotified, err := s.store.ListUnnotifiedPaid()
	if err != nil {
		return err
	}
	for _, charge := range unnotified {
		_, _ = s.notifyIfNeeded(charge)
	}
	return nil
}

func (s *Service) notifyIfNeeded(charge Charge) (Charge, error) {
	if charge.NotifiedAt != nil {
		return charge, nil
	}
	if s.notifier == nil {
		return charge, nil
	}
	charge.NotifyAttempts++
	if err := s.notifier.Notify(charge); err != nil {
		charge.UpdatedAt = s.clock.Now()
		_ = s.store.Update(charge)
		return charge, err
	}
	now := s.clock.Now()
	charge.NotifiedAt = &now
	charge.UpdatedAt = now
	if err := s.store.Update(charge); err != nil {
		return Charge{}, err
	}
	return charge, nil
}

func (s *Service) refreshExpiry(charge Charge, now time.Time) Charge {
	if charge.Status == StatusPending && !now.Before(charge.ExpiresAt) {
		charge.Status = StatusExpired
		charge.UpdatedAt = now
		_ = s.store.Update(charge)
	}
	return charge
}

func validateCreate(input CreateChargeInput) error {
	if strings.TrimSpace(input.ExternalID) == "" {
		return fmt.Errorf("%w: external_id is required", ErrInvalidInput)
	}
	if input.AmountCents <= 0 {
		return fmt.Errorf("%w: amount_cents must be positive", ErrInvalidInput)
	}
	if strings.ToUpper(strings.TrimSpace(input.Currency)) != "BRL" {
		return fmt.Errorf("%w: currency must be BRL", ErrInvalidInput)
	}
	if strings.TrimSpace(input.PayerEmail) == "" {
		return fmt.Errorf("%w: payer_email is required", ErrInvalidInput)
	}
	return nil
}

func newID(prefix string) (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(buf[:]), nil
}
