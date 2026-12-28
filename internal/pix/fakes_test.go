package pix

import (
	"fmt"
	"sync"
	"time"
)

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time { return c.now }

type fakeProvider struct {
	mu       sync.Mutex
	payments map[string]ProviderPayment
	nextID   int
}

func newFakeProvider() *fakeProvider {
	return &fakeProvider{payments: map[string]ProviderPayment{}}
}

func (p *fakeProvider) CreatePix(input CreatePixInput) (ProviderPayment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextID++
	id := fmt.Sprintf("%d", 1000+p.nextID)
	payment := ProviderPayment{
		ID:           id,
		Status:       "pending",
		AmountCents:  input.AmountCents,
		Currency:     "BRL",
		ExternalRef:  input.ExternalRef,
		QRCode:       "000201PIX" + id,
		QRCodeBase64: "cXIt" + id,
	}
	p.payments[id] = payment
	return payment, nil
}

func (p *fakeProvider) GetPayment(id string) (ProviderPayment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	payment, ok := p.payments[id]
	if !ok {
		return ProviderPayment{}, fmt.Errorf("payment not found")
	}
	return payment, nil
}

func (p *fakeProvider) CancelPayment(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	payment, ok := p.payments[id]
	if !ok {
		return fmt.Errorf("payment not found")
	}
	payment.Status = "cancelled"
	p.payments[id] = payment
	return nil
}

func (p *fakeProvider) approve(id string, amountCents int64, currency string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	payment := p.payments[id]
	payment.Status = "approved"
	if amountCents > 0 {
		payment.AmountCents = amountCents
	}
	if currency != "" {
		payment.Currency = currency
	}
	p.payments[id] = payment
}

type fakeNotifier struct {
	mu     sync.Mutex
	calls  []Charge
	fail   bool
}

func (n *fakeNotifier) Notify(charge Charge) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.fail {
		return fmt.Errorf("backend unavailable")
	}
	n.calls = append(n.calls, charge)
	return nil
}

func (n *fakeNotifier) count() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.calls)
}
