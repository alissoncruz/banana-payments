package pix

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

type API struct {
	service *Service
	secret  string
	webhook string
	store   Store
}

func NewAPI(service *Service, store Store, internalSecret, webhookSecret string) *API {
	return &API{service: service, store: store, secret: internalSecret, webhook: webhookSecret}
}

func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", a.health)
	mux.HandleFunc("POST /internal/charges", a.createCharge)
	mux.HandleFunc("GET /internal/charges/{id}", a.getCharge)
	mux.HandleFunc("POST /internal/charges/{id}/cancel", a.cancelCharge)
	mux.HandleFunc("POST /webhooks/mercadopago", a.webhookMercadoPago)
	return mux
}

func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	if err := a.store.Ping(); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func (a *API) createCharge(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var input CreateChargeInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	charge, err := a.service.CreateCharge(input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, charge.Response())
}

func (a *API) getCharge(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	charge, err := a.service.GetCharge(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, charge.Response())
}

func (a *API) cancelCharge(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	charge, err := a.service.CancelCharge(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, charge.Response())
}

func (a *API) webhookMercadoPago(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	dataID := r.URL.Query().Get("data.id")
	if dataID == "" {
		dataID = r.URL.Query().Get("id")
	}
	if dataID == "" {
		var payload struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &payload)
		dataID = payload.Data.ID
	}
	if err := ValidateWebhookSignature(r.Header.Get("x-signature"), r.Header.Get("x-request-id"), dataID, a.webhook); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid signature")
		return
	}
	if dataID == "" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if _, err := a.service.HandleProviderPayment(dataID); err != nil && err != ErrNotFound {
		writeError(w, http.StatusInternalServerError, "processing failed")
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (a *API) authorized(r *http.Request) bool {
	header := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || a.secret == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(a.secret)) == 1
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case err == ErrNotFound:
		writeError(w, http.StatusNotFound, "not found")
	case unwrapIs(err, ErrInvalidInput):
		writeError(w, http.StatusBadRequest, err.Error())
	case unwrapIs(err, ErrProvider):
		writeError(w, http.StatusBadGateway, "provider error")
	default:
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func unwrapIs(err, target error) bool {
	return err == target || strings.Contains(err.Error(), target.Error())
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
