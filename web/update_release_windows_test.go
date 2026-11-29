package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"briefstudio/web/internal/engine"
	"briefstudio/web/internal/sessionvault"
)

func TestWindowsPackagedUpdate(t *testing.T) {
	releasePath := os.Getenv("BRIEF_RELEASE_ZIP")
	candidatePath := os.Getenv("BRIEF_CANDIDATE_ZIP")
	if releasePath == "" && candidatePath == "" {
		t.Skip("requires the release and update candidate Windows ZIPs")
	}
	if releasePath == "" || candidatePath == "" {
		t.Fatal("both BRIEF_RELEASE_ZIP and BRIEF_CANDIDATE_ZIP are required")
	}

	target := nativeUpdateTarget()
	releaseZIP, releaseVersion := readWindowsUpdateZIP(t, releasePath, target)
	candidateZIP, candidateVersion := readWindowsUpdateZIP(t, candidatePath, target)
	if !newerVersion(candidateVersion, releaseVersion) {
		t.Fatal("candidate archive must be a newer version than the release archive")
	}
	launcher := extractWindowsReleaseLauncher(t, releaseZIP, releaseVersion, target)

	t.Run("activate and retain the updated version", func(t *testing.T) {
		appData, profile, updateDir := windowsReleaseProfile(t, target)
		const channel = "123456789012345678"
		const fixtureToken = "test-only-windows-release-token"
		assertStartupState := func(app *windowsReleaseApp, version string, guideComplete, notesUnread bool) {
			t.Helper()
			var state struct {
				OnboardingComplete *bool              `json:"onboardingComplete"`
				ReleaseNotes       *releaseNotesState `json:"releaseNotes"`
			}
			app.api(t, http.MethodGet, "/api/state", nil, http.StatusOK, &state)
			if state.OnboardingComplete == nil || *state.OnboardingComplete != guideComplete {
				t.Fatalf("unexpected onboarding state for %s, want complete=%v", version, guideComplete)
			}
			if state.ReleaseNotes == nil || state.ReleaseNotes.Version != version ||
				state.ReleaseNotes.Unread != notesUnread || len(state.ReleaseNotes.Highlights) == 0 {
				t.Fatalf("unexpected release notes for %s, want unread=%v: %+v", version, notesUnread, state.ReleaseNotes)
			}
		}
		original := startWindowsReleaseApp(t, launcher, appData, profile, releaseVersion)
		assertStartupState(original, releaseVersion, false, false)
		var preference updateState
		original.api(t, http.MethodGet, "/api/update", nil, http.StatusOK, &preference)
		if !preference.Supported || !preference.Automatic {
			t.Fatal("the release ZIP did not enable updates for the standard Windows profile")
		}
		original.api(t, http.MethodPost, "/api/onboarding", struct{}{}, http.StatusNoContent, nil)
		var sources map[string]sourceStatus
		original.api(t, http.MethodPost, "/api/sources/discord", sourceChange{
			Target: channel, Token: fixtureToken, Persistent: true,
		}, http.StatusOK, &sources)
		assertWindowsDiscordState(t, sources["discord"], channel)
		archive, err := openLibrary(profile)
		if err != nil {
			t.Fatal(err)
		}
		brief := engine.Sample()
		briefID, err := archive.save(brief)
		if err != nil {
			t.Fatal(err)
		}
		original.stop()

		pending := stageWindowsReleaseUpdate(t, updateDir, target, candidateZIP, releaseVersion, candidateVersion)
		updated := startWindowsReleaseApp(t, launcher, appData, profile, candidateVersion)
		if active := readUpdatePayload(updateDir, "active"); active != pending {
			t.Fatal("the newly started update was not marked active")
		}
		if pending := readUpdatePayload(updateDir, "pending"); pending.valid() {
			t.Fatal("pending state remained after activation")
		}

		assertStartupState(updated, candidateVersion, true, true)
		page, err := updated.client.Get(updated.base + "/")
		if err != nil {
			t.Fatal(err)
		}
		html, err := io.ReadAll(io.LimitReader(page.Body, 1<<20))
		_ = page.Body.Close()
		if err != nil || page.StatusCode != http.StatusOK || !bytes.Contains(html, []byte(`<dialog id="release-news"`)) {
			t.Fatalf("the updated app did not serve its release notes dialog, HTTP %d: %v", page.StatusCode, err)
		}
		assertSavedProfile := func(app *windowsReleaseApp) {
			t.Helper()
			var preserved engine.Document
			app.api(t, http.MethodGet, "/api/briefs/"+briefID, nil, http.StatusOK, &preserved)
			if preserved.Schema != brief.Schema || preserved.Title != brief.Title || preserved.Text != brief.Text {
				t.Fatal("the update changed the saved brief")
			}
			var restoredSources map[string]sourceStatus
			app.api(t, http.MethodGet, "/api/sources", nil, http.StatusOK, &restoredSources)
			assertWindowsDiscordState(t, restoredSources["discord"], channel)
		}
		assertSavedProfile(updated)
		updated.api(t, http.MethodPost, "/api/release-notes/seen", map[string]string{"version": candidateVersion}, http.StatusNoContent, nil)

		updated.api(t, http.MethodPost, "/api/update", map[string]bool{"automatic": false}, http.StatusOK, &preference)
		if !preference.Supported || preference.Automatic {
			t.Fatal("scheduled update preference was not disabled")
		}
		updated.stop()
		restarted := startWindowsReleaseApp(t, launcher, appData, profile, candidateVersion)
		assertStartupState(restarted, candidateVersion, true, false)
		restarted.api(t, http.MethodGet, "/api/update", nil, http.StatusOK, &preference)
		if !preference.Supported || preference.Automatic {
			t.Fatal("the disabled update preference did not survive restart")
		}
		assertSavedProfile(restarted)
		restarted.stop()
	})

	t.Run("roll back a package with the wrong version", func(t *testing.T) {
		appData, profile, updateDir := windowsReleaseProfile(t, target)
		if err := os.MkdirAll(profile, 0o700); err != nil {
			t.Fatal(err)
		}
		// Advertise the SHA-valid release archive at the new version. The
		// original launcher must reject it and keep serving the existing version.
		failed := stageWindowsReleaseUpdate(t, updateDir, target, releaseZIP, releaseVersion, candidateVersion)
		app := startWindowsReleaseApp(t, launcher, appData, profile, releaseVersion)
		if readUpdatePayload(updateDir, "rejected") != failed ||
			readUpdatePayload(updateDir, "active").valid() || readUpdatePayload(updateDir, "pending").valid() {
			t.Fatal("the incompatible update was not cleared and marked rejected")
		}
		var sample engine.Document
		app.api(t, http.MethodGet, "/api/sample", nil, http.StatusOK, &sample)
		if sample.Schema != engine.Sample().Schema {
			t.Fatal("the fallback launcher did not serve the sample brief")
		}
		app.stop()
	})
}

func readWindowsUpdateZIP(t *testing.T, path string, target updateTarget) ([]byte, string) {
	t.Helper()
	name := filepath.Base(path)
	version, prefix := strings.CutPrefix(name, "Brief-Studio-")
	version, suffix := strings.CutSuffix(version, "-Web-"+target.label+"-"+target.architecture+".zip")
	if !filepath.IsAbs(path) || !prefix || !suffix || !stableTag.MatchString(version) || name != target.archiveName(version) {
		t.Fatalf("expected an absolute path to a Brief Studio %s archive", target.architecture)
	}
	archive, err := readLimited(path, maxUpdateBytes)
	if err != nil {
		t.Fatalf("reading %s: %v", name, err)
	}
	return archive, version
}

func extractWindowsReleaseLauncher(t *testing.T, payload []byte, version string, target updateTarget) string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the same archive entry and PE validation the updater uses.
	profile := t.TempDir()
	updateDir := filepath.Join(profile, "validation")
	staged, err := stageUpdatePayload(updateDir, target, "v"+version, archive)
	if err != nil {
		t.Fatal(err)
	}
	binary, err := checkedUpdatePayload(updateDir, target, staged)
	if err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(t.TempDir(), target.binary)
	if err := os.Rename(binary, launcher); err != nil {
		t.Fatal(err)
	}
	return launcher
}

func windowsReleaseProfile(t *testing.T, target updateTarget) (appData, profile, updateDir string) {
	t.Helper()
	appData, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	profile = filepath.Join(appData, "Brief Studio Web")
	return appData, profile, filepath.Join(profile, "updates-"+target.os+"-"+target.arch)
}

func stageWindowsReleaseUpdate(t *testing.T, updateDir string, target updateTarget, archive []byte, releaseVersion, candidateVersion string) updatePayload {
	t.Helper()
	tag := "v" + candidateVersion
	asset := githubAsset{
		Name: target.archiveName(tag), State: "uploaded", Size: int64(len(archive)),
		Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(archive)),
	}
	metadata, err := json.Marshal(githubRelease{Tag: tag, Assets: []githubAsset{asset}})
	if err != nil {
		t.Fatal(err)
	}
	u := newUpdater(updateDir, releaseVersion, target, true)
	u.client.Transport = updateTransport(func(req *http.Request) (*http.Response, error) {
		var body []byte
		switch req.URL.String() {
		case releasesAPI:
			body = metadata
		case releaseDownloads + tag + "/" + asset.Name:
			body = archive
		default:
			return nil, fmt.Errorf("unexpected update destination")
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	u.check(context.Background())
	if state := u.snapshot(); state.Status != "ready" || state.Tag != tag {
		t.Fatalf("update was not ready after archive verification: %+v", state)
	}
	if pending := readUpdatePayload(updateDir, "pending"); pending.Tag == tag {
		return pending
	}
	t.Fatal("verified update was not persisted")
	return updatePayload{}
}

func assertWindowsDiscordState(t *testing.T, source sourceStatus, channel string) {
	t.Helper()
	if source.Target != channel || !source.Configured || !source.Persistent || !source.VaultAvailable {
		t.Fatalf("the Windows vault could not restore the saved source: %+v", source)
	}
}

var windowsReleaseBootURL = regexp.MustCompile(`(?m)^(http://127\.0\.0\.1:[0-9]+)/#key=([A-Za-z0-9_-]{43})\r?$\n`)

type windowsReleaseBootOutput struct {
	prefix []byte
	ready  chan []string
	found  bool
}

func (out *windowsReleaseBootOutput) Write(p []byte) (int, error) {
	if !out.found && len(out.prefix) < 4096 {
		out.prefix = append(out.prefix, p[:min(len(p), 4096-len(out.prefix))]...)
		if parts := windowsReleaseBootURL.FindStringSubmatch(string(out.prefix)); parts != nil {
			out.found = true
			out.ready <- parts
			out.prefix = nil
		}
	}
	return len(p), nil
}

type windowsReleaseApp struct {
	base   string
	client *http.Client
	stop   func()
}

func startWindowsReleaseApp(t *testing.T, launcher, appData, profile, wantVersion string) *windowsReleaseApp {
	t.Helper()
	cmd := exec.Command(launcher, "--no-browser")
	// Keep the packaged process isolated, including its periodic GitHub check.
	proxy := "http://127.0.0.1:1"
	cmd.Env = append(os.Environ(), "LOCALAPPDATA="+appData, "HTTP_PROXY="+proxy, "HTTPS_PROXY="+proxy, "NO_PROXY=127.0.0.1")
	boot := &windowsReleaseBootOutput{ready: make(chan []string, 1)}
	cmd.Stdout = boot
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	exited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(exited)
	}()
	stop := sync.OnceFunc(func() {
		select {
		case <-exited:
			return
		default:
		}
		// The launcher keeps the upgraded process attached. Stop the owned
		// process tree so Windows releases the profile lock before the next run.
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		taskkill := filepath.Join(os.Getenv("SystemRoot"), "System32", "taskkill.exe")
		kill := exec.CommandContext(ctx, taskkill, "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
		if err := kill.Run(); err != nil {
			select {
			case <-exited:
			default:
				_ = cmd.Process.Kill()
				t.Errorf("could not stop the Windows launcher process tree: %v", err)
			}
		}
		select {
		case <-exited:
		case <-ctx.Done():
			t.Error("Windows launcher did not exit after stopping")
			return
		}
		for {
			_, lock, err := sessionvault.OpenAll(profile)
			if lock != nil {
				_ = lock.Close()
				return
			}
			select {
			case <-ctx.Done():
				t.Errorf("Windows did not release the test profile: %v", err)
				return
			case <-time.After(25 * time.Millisecond):
			}
		}
	})
	t.Cleanup(stop)

	var addr []string
	select {
	case addr = <-boot.ready:
	case <-exited:
		t.Fatalf("Windows launcher exited during startup: %v, %s", waitErr, stderr.String())
	case <-time.After(18 * time.Second):
		t.Fatal("Windows launcher did not print a local address")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	app := &windowsReleaseApp{base: addr[1], client: &http.Client{Jar: jar, Timeout: 4 * time.Second}, stop: stop}
	app.api(t, http.MethodPost, "/api/bootstrap", map[string]string{"key": addr[2]}, http.StatusNoContent, nil)
	var state struct {
		Version string `json:"version"`
	}
	app.api(t, http.MethodGet, "/api/state", nil, http.StatusOK, &state)
	if state.Version != wantVersion {
		t.Fatalf("launcher served %q, want %q", state.Version, wantVersion)
	}
	return app
}

func (app *windowsReleaseApp) api(t *testing.T, method, path string, input any, status int, output any) {
	t.Helper()
	var body io.Reader
	if input != nil {
		payload, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, app.base+path, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", app.base)
	req.Header.Set("X-BriefStudio-Request", "1")
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := app.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != status {
		t.Fatalf("%s %s returned %d, want %d", method, path, resp.StatusCode, status)
	}
	if output != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(output); err != nil {
			t.Fatalf("decoding %s %s: %v", method, path, err)
		}
	}
}
