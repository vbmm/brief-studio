package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"briefstudio/web/internal/engine"
)

type knowledgeEntry struct {
	ID     string    `json:"id"`
	Title  string    `json:"title"`
	Cutoff time.Time `json:"cutoff"`
}

type knowledgeIndex struct {
	Snapshots    int              `json:"snapshots"`
	LatestCutoff *time.Time       `json:"latestCutoff,omitempty"`
	Recent       []knowledgeEntry `json:"recent"`
}

func (l library) evidenceIndex(cutoff time.Time) (knowledgeIndex, error) {
	out := knowledgeIndex{Recent: []knowledgeEntry{}}
	files, err := os.ReadDir(l.dir)
	if err != nil {
		return out, err
	}
	for _, file := range files {
		id, matched := strings.CutSuffix(file.Name(), ".json")
		if !matched || !file.Type().IsRegular() || !briefID.MatchString(id) {
			continue
		}
		doc, err := l.get(id)
		if err != nil || doc.Context == nil || doc.Context.Schema != engine.ContextSchema {
			continue
		}
		at := doc.Context.Cutoff
		finished, err := time.Parse(time.RFC3339Nano, doc.GeneratedAt)
		if err != nil || at.IsZero() || at.After(finished) || !finished.Before(cutoff) {
			continue
		}
		out.Snapshots++
		out.Recent = append(out.Recent, knowledgeEntry{id, doc.Title, at})
	}
	slices.SortStableFunc(out.Recent, func(a, b knowledgeEntry) int { return b.Cutoff.Compare(a.Cutoff) })
	if len(out.Recent) != 0 {
		out.LatestCutoff = &out.Recent[0].Cutoff
		out.Recent = out.Recent[:min(len(out.Recent), 6)]
	}
	return out, nil
}

func (l library) priorEvidence(cutoff time.Time) []engine.ContextFact {
	index, err := l.evidenceIndex(cutoff)
	if err != nil || len(index.Recent) == 0 || index.Recent[0].Cutoff.Before(cutoff.AddDate(0, 0, -7)) {
		return nil
	}
	previous, err := l.get(index.Recent[0].ID)
	if err != nil || previous.Context == nil {
		return nil
	}
	snapshot := previous.Context
	facts := make([]engine.ContextFact, 0, len(snapshot.Facts)+2)
	for _, symbol := range []string{"NQ", "ES"} {
		instrument := snapshot.Instruments[symbol]
		if quote := instrument.Quote; quote != nil && quote.Price > 0 && !quote.ObservedAt.IsZero() &&
			!quote.ObservedAt.After(snapshot.Cutoff) && (quote.Status == "fresh" || quote.Status == "last_observation") {
			facts = append(facts, engine.ContextFact{
				Kind: "quote", Label: "Dernière cotation du brief précédent", Unit: "pts", Instrument: symbol,
				Value: quote.Price, ObservedAt: quote.ObservedAt, URL: instrument.Source.URL,
			})
		}
	}
	// Only factual observations from that snapshot. Never feed model
	// conclusions, personal notes, or private Discord excerpts back as facts.
	for _, fact := range snapshot.Facts {
		if !fact.ObservedAt.IsZero() && fact.ObservedAt.Before(snapshot.Cutoff) {
			facts = append(facts, fact)
		}
	}
	return facts
}

func (s *studioServer) knowledgeStatus(w http.ResponseWriter, _ *http.Request) {
	out, err := s.library.evidenceIndex(time.Now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "L’historique du contexte local est indisponible.")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func readLocalJSON(path string, maxBytes int64, target any) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("fichier local invalide")
	}
	body, err := readLimited(path, maxBytes)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("fin JSON invalide")
	}
	return nil
}

type onboardingState struct {
	Complete bool `json:"complete"`
}

func readOnboarding(dir string) bool {
	var state onboardingState
	return readLocalJSON(filepath.Join(dir, "onboarding.json"), 1024, &state) == nil && state.Complete
}

func (s *studioServer) finishOnboarding(w http.ResponseWriter, r *http.Request) {
	if readJSON(w, r, &struct{}{}) != nil {
		writeError(w, http.StatusBadRequest, "Choix de démarrage invalide.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.onboardingComplete {
		path := filepath.Join(filepath.Dir(s.library.dir), "onboarding.json")
		if err := writeProfileJSON(path, onboardingState{Complete: true}); err != nil {
			writeError(w, http.StatusInternalServerError, "Le guide n’a pas pu être marqué comme lu.")
			return
		}
		s.onboardingComplete = true
	}
	w.WriteHeader(http.StatusNoContent)
}
