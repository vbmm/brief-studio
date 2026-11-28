package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"briefstudio/web/internal/engine"
	"briefstudio/web/internal/modelapi"
	"briefstudio/web/internal/schedule"
)

type scheduleSettings struct {
	Enabled      bool   `json:"enabled"`
	Time         string `json:"time"`
	TimeZone     string `json:"timeZone"`
	WeekdaysOnly bool   `json:"weekdaysOnly"`
	Model        string `json:"model"`
	Provider     string `json:"provider"`
	GEXMode      string `json:"gexMode"`
}

func (s *studioServer) scheduleState(w http.ResponseWriter, _ *http.Request) {
	if s.schedule == nil {
		writeError(w, http.StatusServiceUnavailable, "La planification est indisponible dans ce profil.")
		return
	}
	state := s.schedule.State()
	config := state.Config
	provider, _ := parseModelProvider(config.Provider)
	s.mu.Lock()
	owner := s.modelConnection(provider).owner
	available := make([]modelapi.Provider, 0, 3)
	for _, candidate := range []modelapi.Provider{chatGPT, modelapi.Claude, modelapi.Gemini} {
		if s.modelConnection(candidate).owner != "" {
			available = append(available, candidate)
		}
	}
	s.mu.Unlock()
	authorized := owner != "" && owner == config.Owner
	response := struct {
		Config             scheduleSettings    `json:"config"`
		Last               *schedule.Result    `json:"last,omitempty"`
		Next               string              `json:"next,omitempty"`
		CanEnable          bool                `json:"canEnable"`
		NeedsConsent       bool                `json:"needsConsent"`
		AvailableProviders []modelapi.Provider `json:"availableProviders"`
	}{
		Config: scheduleSettings{
			Enabled: config.Enabled, Time: config.Time, TimeZone: config.TimeZone,
			WeekdaysOnly: config.WeekdaysOnly, Model: config.Model, Provider: config.Provider, GEXMode: config.GEXMode,
		},
		Last: state.Last, CanEnable: len(available) > 0, NeedsConsent: config.Enabled && !authorized,
		AvailableProviders: available,
	}
	if next := state.Next(time.Now()); authorized && !next.IsZero() {
		response.Next = next.Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *studioServer) changeSchedule(w http.ResponseWriter, r *http.Request) {
	if s.schedule == nil {
		writeError(w, http.StatusServiceUnavailable, "La planification est indisponible dans ce profil.")
		return
	}
	var req struct {
		scheduleSettings
		Consent bool `json:"consent"`
	}
	if readJSON(w, r, &req) != nil {
		writeError(w, http.StatusBadRequest, "Réglages de planification invalides.")
		return
	}
	if !req.Enabled {
		s.mu.Lock()
		err := s.schedule.Update(schedule.Config{}, time.Now())
		s.mu.Unlock()
		if err != nil {
			writeScheduleError(w, err)
			return
		}
		s.scheduleState(w, r)
		return
	}
	provider, valid := parseModelProvider(req.Provider)
	if !valid {
		writeError(w, http.StatusBadRequest, "Choisis un fournisseur IA pris en charge.")
		return
	}
	if !req.Consent {
		message := "Autorise l’utilisation automatique de ton forfait ChatGPT pour activer la planification."
		if provider != chatGPT {
			message = "Autorise l’utilisation automatique de cette clé API pour activer la planification."
		}
		writeError(w, http.StatusBadRequest, message)
		return
	}
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, "Une opération est en cours. Réessaie une fois terminée.")
		return
	}
	connection := s.modelConnection(provider)
	owner := connection.owner
	if owner == "" {
		s.mu.Unlock()
		if err := connection.accessError(); err != nil {
			writeModelError(w, err)
		} else {
			writeError(w, http.StatusUnauthorized, "Rétablis ce compte pour activer la planification.")
		}
		return
	}
	if !modelAvailable(s.models[provider], req.Model) {
		s.mu.Unlock()
		writeError(w, http.StatusBadRequest, "Choisis un modèle disponible pour ton compte.")
		return
	}
	if provider == chatGPT {
		// Keep ChatGPT schedules readable in versions that predate this field.
		req.Provider = ""
	}
	err := s.schedule.Update(schedule.Config{
		Enabled: true, Time: req.Time, TimeZone: req.TimeZone, WeekdaysOnly: req.WeekdaysOnly,
		Model: req.Model, Provider: req.Provider, GEXMode: req.GEXMode, Owner: owner,
	}, time.Now())
	s.mu.Unlock()
	if err != nil {
		writeScheduleError(w, err)
		return
	}
	s.scheduleState(w, r)
}

func writeScheduleError(w http.ResponseWriter, err error) {
	if errors.Is(err, schedule.ErrInvalidConfig) {
		writeError(w, http.StatusBadRequest, "Vérifie l’heure, le fuseau horaire et le mode GEX.")
		return
	}
	writeError(w, http.StatusInternalServerError, "Impossible d’enregistrer la planification sur cet ordinateur.")
}

func (s *studioServer) runScheduledBrief(ctx context.Context, config schedule.Config) schedule.Result {
	provider, valid := parseModelProvider(config.Provider)
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return schedule.Result{Status: "blocked", Message: "Une autre opération était déjà en cours."}
	}
	connection := s.modelConnection(provider)
	if !valid || !config.Enabled || config.Owner == "" || config.Owner != connection.owner {
		s.mu.Unlock()
		return schedule.Result{Status: "blocked", Message: "Rétablis le fournisseur IA choisi et confirme la planification."}
	}
	s.busy = true
	s.mu.Unlock()
	defer s.releaseOperation()

	modelsCtx, cancelModels := context.WithTimeout(ctx, 45*time.Second)
	models, err := s.loadModels(modelsCtx, connection)
	cancelModels()
	if err != nil {
		return schedule.Result{Status: "failed", Message: err.Error()}
	}
	if !modelAvailable(models, config.Model) {
		return schedule.Result{Status: "blocked", Message: "Le modèle planifié est indisponible pour ce fournisseur."}
	}
	briefCtx, cancelBrief := context.WithTimeout(ctx, 145*time.Second)
	defer cancelBrief()
	req := briefRequest{Model: config.Model, GEXMode: engine.GEXMode(config.GEXMode)}
	id, _, err := s.buildAndSaveBrief(briefCtx, req, s.analyzer(connection, config.Model))
	if err != nil {
		return schedule.Result{Status: "failed", Message: err.Error()}
	}
	return schedule.Result{Status: "success", BriefID: id, Message: "Brief NQ/ES enregistré."}
}
