package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"briefstudio/web/internal/chatgpt"
	"briefstudio/web/internal/modelapi"
)

const chatGPT modelapi.Provider = "chatgpt"

var errModelKeyRequired = errors.New("Ajoute une clé API pour ce fournisseur dans Connexions IA.")

type modelAPI interface {
	Models(context.Context, modelapi.Provider, string) ([]modelapi.Model, error)
	Respond(context.Context, modelapi.Provider, string, string, string) (string, error)
}

type modelKeyStatus struct {
	Configured bool `json:"configured"`
}

type modelConnection struct {
	provider modelapi.Provider
	session  *chatgpt.Session
	key      string
	owner    string
}

func parseModelProvider(raw string) (modelapi.Provider, bool) {
	if raw == "" || raw == string(chatGPT) {
		return chatGPT, true
	}
	provider := modelapi.Provider(raw)
	return provider, provider.Valid()
}

// The caller holds s.mu while selecting the account for an operation.
func (s *studioServer) modelConnection(provider modelapi.Provider) modelConnection {
	connection := modelConnection{provider: provider}
	if provider == chatGPT {
		connection.session = s.session
		connection.owner = s.session.ScheduleOwner()
	} else if s.modelKeys != nil && provider.Valid() {
		connection.key, connection.owner = s.modelKeys.Get(provider)
	}
	return connection
}

func (connection modelConnection) accessError() error {
	if connection.provider != chatGPT {
		if connection.key == "" {
			return errModelKeyRequired
		}
		return nil
	}
	if connection.session == nil {
		return chatgpt.ErrSignedOut
	}
	profile, connected, _ := connection.session.Status()
	if !connected {
		return chatgpt.ErrSessionExpired
	}
	if !profile.CanUsePlan {
		return chatgpt.ErrPlanNotGranted
	}
	return nil
}

func (s *studioServer) recacheModels(provider modelapi.Provider, models []modelapi.Model) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.models == nil {
		s.models = make(map[modelapi.Provider][]modelapi.Model)
	}
	s.models[provider] = models
}

// loadModels refreshes the catalog for the selected account only. The caller
// holds the operation slot so consent and credentials cannot change mid-call.
func (s *studioServer) loadModels(ctx context.Context, connection modelConnection) ([]modelapi.Model, error) {
	if err := connection.accessError(); err != nil {
		return nil, err
	}
	var models []modelapi.Model
	var err error
	if connection.provider == chatGPT {
		var catalog []chatgpt.Model
		catalog, err = s.client.Models(ctx, connection.session)
		for _, entry := range catalog {
			models = append(models, modelapi.Model{ID: entry.ID, DisplayName: entry.DisplayName})
		}
	} else {
		models, err = s.modelAPI.Models(ctx, connection.provider, connection.key)
	}
	if err != nil {
		s.recacheModels(connection.provider, nil)
		return nil, err
	}
	if models == nil {
		models = []modelapi.Model{}
	}
	s.recacheModels(connection.provider, models)
	return models, nil
}

func (s *studioServer) listModels(w http.ResponseWriter, r *http.Request) {
	provider, valid := parseModelProvider(r.URL.Query().Get("provider"))
	if !valid {
		writeError(w, http.StatusBadRequest, "Choisis un fournisseur IA pris en charge.")
		return
	}
	if _, ok := s.takeOperation(w, localOperation); !ok {
		return
	}
	defer s.releaseOperation()
	s.mu.Lock()
	connection := s.modelConnection(provider)
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	models, err := s.loadModels(ctx, connection)
	if err != nil {
		writeModelError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, models)
}

func (s *studioServer) changeModelKey(w http.ResponseWriter, r *http.Request) {
	provider := modelapi.Provider(r.PathValue("provider"))
	if !provider.Valid() {
		writeError(w, http.StatusNotFound, "Fournisseur IA inconnu.")
		return
	}
	var req struct {
		Key *string `json:"key"`
	}
	if readJSON(w, r, &req) != nil || req.Key == nil {
		writeError(w, http.StatusBadRequest, "Indique la clé API à enregistrer ou à retirer.")
		return
	}
	if s.modelKeys == nil || !s.modelKeys.Available() {
		writeError(w, http.StatusServiceUnavailable, "Le coffre système pour les clés API est indisponible.")
		return
	}
	if _, ok := s.takeOperation(w, localOperation); !ok {
		return
	}
	defer s.releaseOperation()

	key := strings.TrimSpace(*req.Key)
	if key == "" && *req.Key != "" {
		writeError(w, http.StatusBadRequest, "Saisis une clé API valide.")
		return
	}
	if key == "" {
		if err := s.modelKeys.Remove(provider); err != nil {
			writeError(w, http.StatusInternalServerError, "Impossible de retirer la clé du coffre système.")
			return
		}
		s.recacheModels(provider, nil)
		s.state(w, r)
		return
	}
	if !modelapi.ValidKey(key) {
		writeError(w, http.StatusBadRequest, "Saisis une clé API valide.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	// Check the key without making a billable generation request. Leave the
	// previous key and catalogue active until the replacement is durably saved.
	models, err := s.modelAPI.Models(ctx, provider, key)
	if err != nil {
		writeModelError(w, err)
		return
	}
	if len(models) == 0 {
		writeError(w, http.StatusBadRequest, "Aucun modèle de texte compatible pour cette clé API.")
		return
	}
	if err := s.modelKeys.Set(provider, key); err != nil {
		writeError(w, http.StatusInternalServerError, "Impossible d’enregistrer la clé dans le coffre système.")
		return
	}
	s.recacheModels(provider, models)
	s.state(w, r)
}

func (s *studioServer) analyzer(connection modelConnection, model string) func(context.Context, string) (string, error) {
	if connection.provider == chatGPT {
		return func(ctx context.Context, input string) (string, error) {
			return s.client.Respond(ctx, connection.session, model, input)
		}
	}
	return func(ctx context.Context, input string) (string, error) {
		return s.modelAPI.Respond(ctx, connection.provider, connection.key, model, input)
	}
}
