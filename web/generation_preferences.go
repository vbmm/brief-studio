package main

import (
	"log"
	"net/http"
	"strings"
	"time"

	"briefstudio/web/internal/engine"
	"briefstudio/web/internal/modelapi"
)

const generationPreferencesFile = "last-generation.json"
const manualWriter = "manual"

type generationPreferences struct {
	Provider string         `json:"provider"`
	Model    string         `json:"model,omitempty"`
	GEXMode  engine.GEXMode `json:"gexMode"`
}

func selectedGeneration(provider, model string, gexMode engine.GEXMode) generationPreferences {
	if gexMode == "" {
		gexMode = engine.WithoutGEX
	}
	return generationPreferences{Provider: provider, Model: model, GEXMode: gexMode}
}

func (p generationPreferences) valid() bool {
	if p.GEXMode == "" || !p.GEXMode.Valid() {
		return false
	}
	if p.Provider == manualWriter {
		return p.Model == ""
	}
	_, valid := parseModelProvider(p.Provider)
	return p.Provider != "" && valid && strings.TrimSpace(p.Model) != "" && len(p.Model) < 160
}

func readGenerationPreferences(path string) *generationPreferences {
	var prefs generationPreferences
	if readLocalJSON(path, 1024, &prefs) != nil || !prefs.valid() {
		return nil
	}
	return &prefs
}

func (s *studioServer) rememberGeneration(prefs generationPreferences) {
	if !prefs.valid() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generationPreferencesPath != "" {
		if err := writeProfileJSON(s.generationPreferencesPath, prefs); err != nil {
			log.Print("Les réglages du dernier brief n’ont pas pu être enregistrés.")
		}
	}
	s.lastGeneration = &prefs
}

// The caller holds the local operation slot. Recheck the choice shown by the
// browser before anything that could spend money or replace an active draft.
func (s *studioServer) checkQuickGeneration(w http.ResponseWriter, selected generationPreferences, recap bool, now time.Time) bool {
	s.mu.Lock()
	draftActive := s.manual != nil && now.Before(s.manual.expires)
	sameSettings := s.lastGeneration != nil && selected == *s.lastGeneration
	s.mu.Unlock()
	switch {
	case draftActive:
		writeError(w, http.StatusConflict, "Un brouillon est en cours. Reprends-le dans l’onglet où le prompt a été préparé.")
	case recap != engine.MarketClosed(now):
		writeError(w, http.StatusConflict, "La séance a changé. Vérifie la nouvelle action proposée puis relance-la.")
	case !recap && !sameSettings:
		writeError(w, http.StatusConflict, "Les réglages du dernier brief ont changé. Vérifie les réglages affichés puis relance le brief.")
	case recap && selected != selectedGeneration(string(chatGPT), "", engine.WithoutGEX):
		writeError(w, http.StatusBadRequest, "La synthèse rapide se prépare sans GEX.")
	default:
		return true
	}
	return false
}

// The caller holds s.mu. A fresh catalogue is still required at invocation.
func (s *studioServer) quickModelBlock(p *generationPreferences) string {
	if p == nil || p.Provider == manualWriter {
		return ""
	}
	provider := modelapi.Provider(p.Provider)
	if s.modelConnection(provider).accessError() != nil {
		return "connection"
	}
	if models := s.models[provider]; models != nil && !modelAvailable(models, p.Model) {
		return "model"
	}
	return ""
}

func (s *studioServer) hasFreshImportedGEX(now time.Time) bool {
	if s.sourceSettings == nil {
		return false
	}
	snapshot, err := s.sourceSettings.readMarketSnapshot(now)
	status := marketState(snapshot, now).Snapshot
	return err == nil && status != nil && status.Fresh && len(status.Gamma) != 0
}
