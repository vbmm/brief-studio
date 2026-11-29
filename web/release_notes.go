package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const releaseReceiptFile = "release-notice.json"

type releaseNotesState struct {
	Version    string   `json:"version"`
	Highlights []string `json:"highlights"`
	Unread     bool     `json:"unread"`
	URL        string   `json:"url"`
}

type releaseReceipt struct {
	Version string `json:"version"`
	Unread  bool   `json:"unread"`
}

type releaseNotice struct {
	state releaseNotesState
	path  string
}

func newReleaseNotice(installed string) *releaseNotice {
	installed = strings.TrimPrefix(installed, "v")
	highlights := []string{"Retrouve le détail de cette version dans les notes de publication sur GitHub."}
	switch installed {
	case "0.6.0":
		highlights = []string{
			"Une interface façon gazette avec les thèmes clair et sombre du système.",
			"Le dernier brief s’ouvre directement. La bibliothèque est filtrable et les observations NQ et ES sont datées.",
			"Un guide de démarrage, des options de rédaction regroupées et un export HTML hors ligne assorti.",
		}
	case "0.6.1":
		highlights = []string{
			"Le guide Discord détaille l’accès à Stoic, le salon public analysis et les étapes pour connecter un bot ou importer des messages.",
			"Le guide X explique comment ajouter les titres de Walter avec l’API X, Bird sur Mac ou un fichier JSON.",
		}
	case "0.6.2":
		highlights = []string{
			"L’essentiel présente les observations NQ et ES et les repères du calendrier avant le brief complet.",
			"Le brouillon Claude ou Gemini sans clé se reprend depuis le même onglet jusqu’à son expiration.",
		}
	case "0.6.3":
		highlights = []string{
			"Lance un brief avec tes derniers réglages et retrouve-les depuis Modifier.",
			"Le guide ouvre directement le parcours du premier brief ou une édition d’exemple.",
			"Dans Sources, sélectionne le salon public analysis de Stoic ou ajoute Walter (@Deitaone) en un clic.",
		}
	}
	return &releaseNotice{state: releaseNotesState{
		Version: installed, Highlights: highlights, URL: strings.TrimSuffix(releasesPage, "/tag/"),
	}}
}

// load runs at startup with the profile lock held. The receipt records the
// newest version opened with this profile, including whether its notes are read.
func (n *releaseNotice) load(profileDir string, existingProfile bool) error {
	if !stableTag.MatchString(n.state.Version) {
		return nil
	}
	path := filepath.Join(profileDir, releaseReceiptFile)
	var receipt releaseReceipt
	err := readLocalJSON(path, 1024, &receipt)
	if err == nil {
		switch {
		case receipt.Version == n.state.Version:
			n.path = path
			n.state.Unread = receipt.Unread
			return nil
		case newerVersion(receipt.Version, n.state.Version):
			// A temporary rollback must not overwrite the newer receipt.
			return nil
		case newerVersion(n.state.Version, receipt.Version):
			n.state.Unread = true
		default:
			return errors.New("version locale invalide")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		n.state.Unread = existingProfile
	} else {
		return err
	}
	n.path = path
	return writeProfileJSON(path, releaseReceipt{Version: n.state.Version, Unread: n.state.Unread})
}

func (s *studioServer) markReleaseNotesSeen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version string `json:"version"`
	}
	if readJSON(w, r, &req) != nil {
		writeError(w, http.StatusBadRequest, "Demande de lecture invalide.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	notice := s.releaseNotice
	if notice == nil || req.Version != notice.state.Version {
		writeError(w, http.StatusBadRequest, "Ces nouveautés ne correspondent pas à la version ouverte.")
		return
	}
	if notice.state.Unread {
		if err := writeProfileJSON(notice.path, releaseReceipt{Version: notice.state.Version}); err != nil {
			writeError(w, http.StatusInternalServerError, "Les nouveautés n’ont pas pu être marquées comme lues.")
			return
		}
		notice.state.Unread = false
	}
	w.WriteHeader(http.StatusNoContent)
}
