package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"briefstudio/web/internal/sessionvault"
)

const (
	releasesAPI          = "https://api.github.com/repos/vbmm/brief-studio/releases/latest"
	releasesPage         = "https://github.com/vbmm/brief-studio/releases/tag/"
	releaseDownloads     = "https://github.com/vbmm/brief-studio/releases/download/"
	maxUpdateBytes       = 64 << 20
	updateCheckInterval  = 6 * time.Hour
	updatePreferenceFile = "preferences.json"
)

var (
	stableTag    = regexp.MustCompile(`^v?[0-9]{1,10}\.[0-9]{1,10}\.[0-9]{1,10}$`)
	updateDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type updateTarget struct {
	os, arch, label, architecture, binary string
}

func nativeUpdateTarget() updateTarget {
	return platformUpdateTarget(runtime.GOOS, runtime.GOARCH)
}

func platformUpdateTarget(platform, arch string) updateTarget {
	target := updateTarget{os: platform, arch: arch}
	switch arch {
	case "amd64":
		target.architecture = "x64"
	case "arm64":
		target.architecture = "ARM64"
	default:
		return updateTarget{}
	}
	switch platform {
	case "darwin":
		target.label, target.binary = "macOS", "Brief-Studio-Web"
	case "windows":
		target.label, target.binary = "Windows", "Brief-Studio-Web.exe"
	default:
		return updateTarget{}
	}
	return target
}

func (target updateTarget) archiveName(tag string) string {
	return "Brief-Studio-" + strings.TrimPrefix(tag, "v") + "-Web-" + target.label + "-" + target.architecture + ".zip"
}

type githubAsset struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

type githubRelease struct {
	Tag        string        `json:"tag_name"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	Assets     []githubAsset `json:"assets"`
}

type updateState struct {
	Automatic bool   `json:"automatic"`
	Supported bool   `json:"supported"`
	Status    string `json:"status"`
	Tag       string `json:"tag,omitempty"`
	URL       string `json:"url,omitempty"`
	Message   string `json:"message,omitempty"`
}

type updatePreferences struct {
	Disabled bool `json:"disabled"`
}

func readUpdatePreferences(dir string) updatePreferences {
	path, err := updateStorageDir(dir, false)
	if errors.Is(err, os.ErrNotExist) {
		return updatePreferences{}
	}
	if err != nil {
		return updatePreferences{Disabled: true}
	}
	data, err := sessionvault.ReadPrivateProfileFile(filepath.Join(path, updatePreferenceFile), 1024)
	if errors.Is(err, os.ErrNotExist) {
		return updatePreferences{}
	}
	var prefs updatePreferences
	if err != nil || json.Unmarshal(data, &prefs) != nil {
		return updatePreferences{Disabled: true}
	}
	return prefs
}

type updater struct {
	dir, installed string
	target         updateTarget
	client         *http.Client
	requests       chan struct{}

	mu    sync.Mutex
	state updateState
}

func newUpdater(dir, installed string, target updateTarget, supported bool) *updater {
	supported = supported && target.binary != "" && stableTag.MatchString(installed)
	u := &updater{
		dir: dir, installed: installed, target: target,
		client: &http.Client{CheckRedirect: checkUpdateRedirect}, requests: make(chan struct{}, 1),
		state: updateState{Supported: supported, Automatic: supported && !readUpdatePreferences(dir).Disabled, Status: "idle"},
	}
	if u.state.Automatic {
		pending := readUpdatePayload(dir, "pending")
		if newerVersion(pending.Tag, installed) {
			u.state.Status, u.state.Tag, u.state.URL = "ready", pending.Tag, releasesPage+pending.Tag
		}
	}
	return u
}

func checkUpdateRedirect(req *http.Request, via []*http.Request) error {
	if len(via) == 0 || len(via) > 3 || via[0].URL.Host != "github.com" ||
		!strings.HasPrefix(via[0].URL.Path, "/vbmm/brief-studio/releases/download/") ||
		req.URL.Scheme != "https" || req.URL.User != nil {
		return http.ErrUseLastResponse
	}
	switch req.URL.Host {
	case "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return nil
	default:
		return http.ErrUseLastResponse
	}
}

func (u *updater) snapshot() updateState {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.state
}

func (u *updater) visibleState() updateState {
	state := u.snapshot()
	if len(u.requests) > 0 && state.Status != "downloading" {
		state.Status = "checking"
	}
	return state
}

func (u *updater) setAutomatic(enabled bool) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.state.Supported {
		return errors.New("L’installation automatique est réservée aux ZIP Brief Studio compatibles.")
	}
	if err := writeUpdateJSON(u.dir, updatePreferenceFile, updatePreferences{Disabled: !enabled}); err != nil {
		return errors.New("Impossible d’enregistrer la préférence de mise à jour.")
	}
	u.state.Automatic = enabled
	if enabled {
		u.requestCheck()
	} else if u.state.Status == "ready" {
		u.state.Status = "available"
		u.state.Message = ""
	}
	return nil
}

func (u *updater) requestCheck() {
	select {
	case u.requests <- struct{}{}:
	default:
	}
}

func (u *updater) run(ctx context.Context) {
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if u.snapshot().Automatic {
				u.check(ctx)
			}
			timer.Reset(updateCheckInterval)
		case <-u.requests:
			u.check(ctx)
			timer.Reset(updateCheckInterval)
		}
	}
}

func (u *updater) check(ctx context.Context) {
	// Keep a previously verified update usable during an intermittent outage.
	before := u.snapshot()
	u.setStatus("checking", before.Tag, before.URL, "")
	release, err := u.latest(ctx)
	if err != nil {
		if before.Status == "ready" && u.snapshot().Automatic {
			u.setStatus("ready", before.Tag, before.URL, "")
		} else {
			u.setStatus("error", before.Tag, before.URL, "Impossible de vérifier les versions sur GitHub.")
		}
		return
	}
	if release.Draft || release.Prerelease || !newerVersion(release.Tag, u.installed) || !release.hasWebArchive(u.target) {
		u.setStatus("current", "", "", "")
		return
	}
	url := releasesPage + release.Tag
	asset, ok := release.updateAsset(u.target)
	if !u.snapshot().Automatic || !ok {
		u.setStatus("available", release.Tag, url, "")
		return
	}
	pending := readUpdatePayload(u.dir, "pending")
	if !newerVersion(release.Tag, pending.Tag) && pending.Tag != "" {
		if _, err := checkedUpdatePayload(u.dir, u.target, pending); err == nil {
			u.setStatus("ready", pending.Tag, releasesPage+pending.Tag, "")
			return
		}
	}
	u.setStatus("downloading", release.Tag, url, "")
	if err := u.download(ctx, release.Tag, asset); err != nil {
		u.setStatus("error", release.Tag, url, "Impossible de préparer la mise à jour. Tu peux réessayer ou ouvrir GitHub.")
		return
	}
	u.setStatus("ready", release.Tag, url, "")
}

func (r githubRelease) hasWebArchive(target updateTarget) bool {
	for _, asset := range r.Assets {
		if target.binary != "" && asset.Name == target.archiveName(r.Tag) {
			return true
		}
		if target.binary == "" {
			for _, os := range []string{"darwin", "windows"} {
				for _, arch := range []string{"amd64", "arm64"} {
					if asset.Name == platformUpdateTarget(os, arch).archiveName(r.Tag) {
						return true
					}
				}
			}
		}
	}
	return false
}

func (u *updater) setStatus(status, tag, url, message string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.state.Automatic && (status == "ready" || status == "downloading") {
		status, message = "available", ""
	}
	u.state.Status, u.state.Tag, u.state.URL, u.state.Message = status, tag, url, message
}

func (u *updater) latest(ctx context.Context) (githubRelease, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var release githubRelease
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesAPI, nil)
	if err != nil {
		return release, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	response, err := u.client.Do(req)
	if err != nil {
		return release, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return release, fmt.Errorf("GitHub status %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, (2<<20)+1))
	if err != nil || len(body) > 2<<20 {
		return release, errors.New("invalid GitHub release metadata")
	}
	return release, json.Unmarshal(body, &release)
}

func (r githubRelease) updateAsset(target updateTarget) (githubAsset, bool) {
	var candidate githubAsset
	if target.binary == "" {
		return candidate, false
	}
	for _, asset := range r.Assets {
		if asset.Name != target.archiveName(r.Tag) {
			continue
		}
		if candidate.Name != "" {
			return githubAsset{}, false
		}
		candidate = asset
	}
	return candidate, candidate.State == "uploaded" && candidate.Size > 0 && candidate.Size <= maxUpdateBytes &&
		strings.HasPrefix(candidate.Digest, "sha256:") && validUpdateDigest(strings.TrimPrefix(candidate.Digest, "sha256:"))
}

func (u *updater) download(ctx context.Context, tag string, asset githubAsset) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseDownloads+tag+"/"+asset.Name, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity")
	response, err := u.client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.ContentLength >= 0 && response.ContentLength != asset.Size {
		return errors.New("invalid GitHub update download")
	}
	file, err := os.CreateTemp("", "brief-studio-update-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	digest := sha256.New()
	size, err := io.Copy(io.MultiWriter(file, digest), io.LimitReader(response.Body, asset.Size+1))
	if err != nil || size != asset.Size || "sha256:"+hex.EncodeToString(digest.Sum(nil)) != asset.Digest {
		return errors.New("GitHub archive did not match its SHA-256 and size")
	}
	archive, err := zip.NewReader(file, size)
	if err != nil {
		return err
	}

	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.state.Automatic || ctx.Err() != nil {
		return nil
	}
	_, err = stageUpdatePayload(u.dir, u.target, tag, archive)
	return err
}

func (s *studioServer) updateStatus(w http.ResponseWriter, _ *http.Request) {
	if s.updater == nil {
		writeJSON(w, http.StatusOK, updateState{Status: "idle"})
		return
	}
	writeJSON(w, http.StatusOK, s.updater.visibleState())
}

func (s *studioServer) changeUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Automatic *bool `json:"automatic"`
		Check     bool  `json:"check"`
	}
	if err := readJSON(w, r, &req); err != nil || (req.Automatic != nil) == req.Check {
		writeError(w, http.StatusBadRequest, "Choisis une action de mise à jour.")
		return
	}
	if s.updater == nil {
		writeError(w, http.StatusServiceUnavailable, "La vérification des mises à jour est indisponible.")
		return
	}
	if req.Automatic != nil {
		if err := s.updater.setAutomatic(*req.Automatic); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		s.updater.requestCheck()
	}
	writeJSON(w, http.StatusOK, s.updater.visibleState())
}

func validUpdateDigest(digest string) bool {
	return updateDigest.MatchString(digest)
}

func newerVersion(newTag, currentTag string) bool {
	if !stableTag.MatchString(newTag) || !stableTag.MatchString(currentTag) {
		return false
	}
	newParts := strings.Split(strings.TrimPrefix(newTag, "v"), ".")
	currentParts := strings.Split(strings.TrimPrefix(currentTag, "v"), ".")
	order := 0
	for i := range newParts {
		next, err := strconv.ParseUint(newParts[i], 10, 32)
		current, oldErr := strconv.ParseUint(currentParts[i], 10, 32)
		if err != nil || oldErr != nil {
			return false
		}
		if order == 0 && next != current {
			order = -1
			if next > current {
				order = 1
			}
		}
	}
	return order > 0
}
