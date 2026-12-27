package pix

import (
	"fmt"
	"sync"
)

type MemoryStore struct {
	mu      sync.Mutex
	byID    map[string]Charge
	failing bool
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{byID: map[string]Charge{}}
}

func (s *MemoryStore) Insert(charge Charge) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byID[charge.ID]; ok {
		return fmt.Errorf("charge already exists")
	}
	s.byID[charge.ID] = charge
	return nil
}

func (s *MemoryStore) Update(charge Charge) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byID[charge.ID]; !ok {
		return fmt.Errorf("charge not found")
	}
	s.byID[charge.ID] = charge
	return nil
}

func (s *MemoryStore) Get(id string) (Charge, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	charge, ok := s.byID[id]
	if !ok {
		return Charge{}, ErrNotFound
	}
	return charge, nil
}

func (s *MemoryStore) GetByExternalID(externalID string) (Charge, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var found Charge
	var ok bool
	for _, charge := range s.byID {
		if charge.ExternalID != externalID {
			continue
		}
		if !ok || charge.CreatedAt.After(found.CreatedAt) {
			found = charge
			ok = true
		}
	}
	if !ok {
		return Charge{}, ErrNotFound
	}
	return found, nil
}

func (s *MemoryStore) GetByProviderPaymentID(providerID string) (Charge, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, charge := range s.byID {
		if charge.ProviderPaymentID == providerID {
			return charge, nil
		}
	}
	return Charge{}, ErrNotFound
}

func (s *MemoryStore) ListPending() ([]Charge, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Charge
	for _, charge := range s.byID {
		if charge.Status == StatusPending {
			out = append(out, charge)
		}
	}
	return out, nil
}

func (s *MemoryStore) ListUnnotifiedPaid() ([]Charge, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Charge
	for _, charge := range s.byID {
		if (charge.Status == StatusPaid || charge.Status == StatusLate || charge.Status == StatusMismatch) && charge.NotifiedAt == nil {
			out = append(out, charge)
		}
	}
	return out, nil
}

func (s *MemoryStore) Ping() error {
	if s.failing {
		return fmt.Errorf("store unavailable")
	}
	return nil
}
