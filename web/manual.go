package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"briefstudio/web/internal/engine"
)

type manualDraft struct {
	reference string
	expires   time.Time
	finish    func(string, time.Time) (engine.Document, error)
	settings  generationPreferences
}

func (s *studioServer) prepareManual(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note      string         `json:"note"`
		SourceURL string         `json:"sourceURL"`
		GEXMode   engine.GEXMode `json:"gexMode"`
		Quick     bool           `json:"quick,omitempty"`
	}
	if readJSON(w, r, &req) != nil || !req.GEXMode.Valid() {
		writeError(w, http.StatusBadRequest, "Réglages du prompt invalides.")
		return
	}
	if _, ok := s.takeOperation(w, localOperation); !ok {
		return
	}
	defer s.releaseOperation()
	settings := selectedGeneration(manualWriter, "", req.GEXMode)
	if req.Quick {
		if req.Note != "" || req.SourceURL != "" {
			writeError(w, http.StatusBadRequest, "Ajoute une note ou un lien depuis le formulaire du brief.")
			return
		}
		if !s.checkQuickGeneration(w, settings, false, time.Now()) {
			return
		}
	}
	if engine.MarketClosed(time.Now()) {
		writeError(w, http.StatusConflict, engine.ErrManualMarketClosed.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	input, err := s.generationSources(ctx, req.GEXMode)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	reference := randomKey()
	prepared, err := engine.PrepareManual(ctx, req.Note, req.SourceURL, reference, input)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, engine.ErrManualMarketClosed) || errors.Is(err, engine.ErrManualExpired) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	if r.Context().Err() != nil {
		return
	}
	expires := prepared.ExpiresAt()
	s.mu.Lock()
	s.manual = &manualDraft{reference: reference, expires: expires, finish: prepared.Finish, settings: settings}
	s.mu.Unlock()
	time.AfterFunc(time.Until(expires), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.manual != nil && s.manual.reference == reference {
			s.manual = nil
		}
	})
	writeJSON(w, http.StatusOK, struct {
		Reference string    `json:"reference"`
		Prompt    string    `json:"prompt"`
		ExpiresAt time.Time `json:"expiresAt"`
	}{reference, prepared.Prompt(), expires})
}

func (s *studioServer) finishManual(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reference string `json:"reference"`
		Reply     string `json:"reply"`
	}
	if readJSON(w, r, &req) != nil || req.Reference == "" || len(req.Reference) > 128 {
		writeError(w, http.StatusBadRequest, "Demande d’import de réponse invalide.")
		return
	}
	if _, ok := s.takeOperation(w, localOperation); !ok {
		return
	}
	defer s.releaseOperation()

	now := time.Now()
	s.mu.Lock()
	draft := s.manual
	if draft != nil && !now.Before(draft.expires) {
		s.manual = nil
		draft = nil
	}
	s.mu.Unlock()
	if draft == nil || !sameSecret(draft.reference, req.Reference) {
		writeError(w, http.StatusGone, engine.ErrManualExpired.Error())
		return
	}
	doc, err := draft.finish(req.Reply, now)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, engine.ErrManualExpired) || errors.Is(err, engine.ErrManualMarketClosed) {
			status = http.StatusGone
		}
		writeError(w, status, err.Error())
		return
	}
	id, err := s.saveBrief(r.Context(), doc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.mu.Lock()
	s.manual = nil
	s.mu.Unlock()
	s.rememberGeneration(draft.settings)
	writeCreatedBrief(w, id, doc)
}
