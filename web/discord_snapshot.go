package main

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"briefstudio/web/internal/engine"
	"briefstudio/web/internal/sources"
)

func (store *sourceStore) discordSnapshotPath() string {
	return filepath.Join(store.dir, "discord-snapshot.json")
}

func (store *sourceStore) localNews(provider sources.Provider, now time.Time) (engine.NewsFeed, bool) {
	if provider == sources.Discord {
		feed, status := store.localDiscord(now)
		return feed, status != nil
	}
	return store.localX(now)
}

func (store *sourceStore) localDiscord(now time.Time) (engine.NewsFeed, *xSnapshotStatus) {
	feed := engine.NewsFeed{Provider: sources.Discord}
	var snapshot sources.DiscordSnapshot
	err := readLocalJSON(store.discordSnapshotPath(), 128<<10, &snapshot)
	if errors.Is(err, fs.ErrNotExist) {
		return feed, nil
	}
	if err != nil || snapshot.Validate(now) != nil {
		feed.Failure = "Le fichier Discord local est invalide ou illisible."
		return feed, &xSnapshotStatus{Stale: true}
	}
	feed.Items = snapshot.Headlines(now)
	status := &xSnapshotStatus{
		Count: len(feed.Items), ObservedAt: snapshot.ObservedAt.UTC().Format(time.RFC3339), Stale: snapshot.Stale(now),
	}
	if status.Stale {
		feed.Failure = "Le fichier Discord a expiré. Importe un relevé récent."
	}
	if len(feed.Items) > 0 {
		status.Latest = feed.Items[0].PublishedAt.Format(time.RFC3339)
	}
	return feed, status
}

func (s *studioServer) changeDiscordSnapshot(w http.ResponseWriter, r *http.Request) {
	var incoming struct {
		sources.DiscordSnapshot
		Remove bool `json:"remove"`
	}
	if readJSON(w, r, &incoming) != nil {
		writeError(w, http.StatusBadRequest, "Importe un fichier Discord JSON de 16 Kio au maximum.")
		return
	}
	path := s.sourceSettings.discordSnapshotPath()
	if incoming.Remove {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			writeError(w, http.StatusInternalServerError, "Impossible de retirer le fichier Discord.")
			return
		}
	} else {
		if err := incoming.DiscordSnapshot.Validate(time.Now()); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := writeProfileJSON(path, incoming.DiscordSnapshot); err != nil {
			writeError(w, http.StatusInternalServerError, "Impossible d’enregistrer le fichier Discord.")
			return
		}
	}
	s.sourceStatus(w, r)
}

func discordSnapshotTemplate(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Disposition", `attachment; filename="Modele-Discord-Brief-Studio.json"`)
	writeJSON(w, http.StatusOK, sources.DiscordSnapshot{
		Schema: sources.DiscordSnapshotSchema, ObservedAt: time.Now().UTC(), Messages: []sources.DiscordSnapshotMessage{},
	})
}
