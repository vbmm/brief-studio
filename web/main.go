package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"briefstudio/web/internal/chatgpt"
	"briefstudio/web/internal/engine"
	"briefstudio/web/internal/modelapi"
	"briefstudio/web/internal/modelkeys"
	"briefstudio/web/internal/schedule"
	"briefstudio/web/internal/sessionvault"
	"briefstudio/web/internal/sources"
)

var (
	version     = "0.6.3"
	autoUpdates = "" // Enabled by the release packager.
)

//go:embed ui/*
var webAssets embed.FS

func main() {
	if err := run(); err != nil {
		log.Print(err)
		if errors.Is(err, sessionvault.ErrInUse) {
			os.Exit(updateProfileInUseExit)
		}
		os.Exit(1)
	}
}

func run() error {
	dataDir := flag.String("data-dir", "", "dossier des briefs locaux")
	noBrowser := flag.Bool("no-browser", false, "afficher le lien sans ouvrir de navigateur")
	showVersion := flag.Bool("version", false, "afficher la version installée")
	skipUpdates := flag.Bool("skip-updates", false, "lancer la version du ZIP sans mise à jour pour ce démarrage")
	updatePayload := flag.Bool("update-payload", false, "démarrage du binaire de mise à jour")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return nil
	}
	defaultProfile := standardProfileDir()
	if *dataDir == "" {
		if defaultProfile == "" {
			return errors.New("impossible de trouver le dossier utilisateur")
		}
		*dataDir = defaultProfile
	}
	target := nativeUpdateTarget()
	updateDir := filepath.Join(*dataDir, "updates-"+target.os+"-"+target.arch)
	vaults, lock, vaultErr := sessionvault.OpenAll(*dataDir)
	if errors.Is(vaultErr, sessionvault.ErrInUse) {
		return vaultErr
	}
	managedUpdates := autoUpdates == "on" && !*skipUpdates && target.binary != ""
	// Windows updates run only from the normal per-user profile, where the OS
	// sets the directory ACL. An arbitrary profile may be a shared directory.
	if managedUpdates && runtime.GOOS == "windows" {
		resolved, err := filepath.EvalSymlinks(*dataDir)
		managedUpdates = err == nil && strings.EqualFold(filepath.Clean(*dataDir), defaultProfile) && strings.EqualFold(resolved, defaultProfile)
	}
	if managedUpdates && lock != nil && !*updatePayload &&
		(newerVersion(readUpdatePayload(updateDir, "active").Tag, version) ||
			!readUpdatePreferences(updateDir).Disabled && newerVersion(readUpdatePayload(updateDir, "pending").Tag, version)) {
		_ = lock.Close()
		if handled, err := launchUpdatedBinary(updateDir, target, version, !readUpdatePreferences(updateDir).Disabled, os.Args[1:]); handled {
			return err
		}
		vaults, lock, vaultErr = sessionvault.OpenAll(*dataDir)
		if errors.Is(vaultErr, sessionvault.ErrInUse) {
			return vaultErr
		}
	}
	if lock != nil {
		defer lock.Close()
	}
	previousHost, _ := readLimited(filepath.Join(*dataDir, "host-id"), 128)
	existingProfile := hostUUID.MatchString(strings.TrimSpace(string(previousHost)))
	archive, err := openLibrary(*dataDir)
	if err != nil {
		return fmt.Errorf("ouvrir la bibliothèque locale : %w", err)
	}
	assets, err := fs.Sub(webAssets, "ui")
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("ouvrir la boucle locale : %w", err)
	}
	defer listener.Close()
	keys, _ := modelkeys.Open(vaults.ModelKeys)
	release := newReleaseNotice(version)
	if lock != nil {
		if err := release.load(*dataDir, existingProfile); err != nil {
			log.Print("Le suivi des nouveautés n’a pas pu être ouvert.")
		}
	}
	app := &studioServer{
		origin: "http://" + listener.Addr().String(), host: listener.Addr().String(),
		bootKey: randomKey(), browserKey: randomKey(), cookieName: fmt.Sprintf("brief_studio_%d", listener.Addr().(*net.TCPAddr).Port),
		library: archive, client: chatgpt.New(), assets: assets,
		sourceSettings: openSourceStoreWithVault(*dataDir, vaults.Discord, vaults.X), fetchSource: sources.New().Fetch,
		sessionStore: vaults.Session, fetchPublicGEX: sources.FetchPublicGEX,
		onboardingComplete: readOnboarding(*dataDir), fetchMacro: engine.FetchPublicMacro,
		releaseNotice: release,
		modelAPI:      modelapi.New(), modelKeys: keys,
		updater: newUpdater(updateDir, version, target, managedUpdates && lock != nil),
	}
	app.session, err = app.client.RestoreSession(archive.hostID, vaults.Session)
	if vaultErr != nil || err != nil {
		app.storageWarning = sessionvault.ErrUnavailable.Error()
	}
	if bird := sources.FindBird(); bird != nil {
		app.refreshBird = bird.Refresh
	}
	if lock != nil {
		app.generationPreferencesPath = filepath.Join(*dataDir, generationPreferencesFile)
		app.lastGeneration = readGenerationPreferences(app.generationPreferencesPath)
		app.schedule, err = schedule.Open(filepath.Join(*dataDir, "schedule.json"), time.Now())
		if err != nil {
			log.Print("Le fichier de planification locale n’a pas pu être ouvert.")
		}
	}
	server := &http.Server{
		Handler: app.handler(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 160 * time.Second,
		IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	shutdown, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	updatesDone := make(chan struct{})
	go func() {
		defer close(updatesDone)
		app.updater.run(shutdown)
	}()
	defer func() {
		stop()
		<-updatesDone
	}()
	if app.schedule != nil {
		scheduleDone := make(chan struct{})
		go func() {
			defer close(scheduleDone)
			app.schedule.Run(shutdown, app.runScheduledBrief)
		}()
		defer func() {
			stop()
			<-scheduleDone
		}()
	}
	go func() {
		<-shutdown.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if server.Shutdown(ctx) != nil {
			_ = server.Close()
		}
	}()
	if managedUpdates && lock != nil && *updatePayload {
		promoteUpdatePayload(updateDir, target, version)
	}
	entry := app.origin + "/#key=" + app.bootKey
	fmt.Printf("Brief Studio Web %s\nOuvre ce lien dans ton navigateur :\n%s\nFerme cette fenêtre ou appuie sur Ctrl+C pour arrêter l’app.\n", version, entry)
	if !*noBrowser {
		go func() {
			if err := openBrowser(entry); err != nil {
				fmt.Println("Ouvre le lien affiché si ton navigateur ne s’est pas ouvert.")
			}
		}()
	}
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func standardProfileDir() string {
	if runtime.GOOS == "windows" && os.Getenv("LOCALAPPDATA") != "" {
		base := os.Getenv("LOCALAPPDATA")
		if !filepath.IsAbs(base) {
			return ""
		}
		return filepath.Join(base, "Brief Studio Web")
	}
	base, err := os.UserConfigDir()
	if err != nil || !filepath.IsAbs(base) {
		return ""
	}
	return filepath.Join(base, "Brief Studio Web")
}

func openBrowser(localURL string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("/usr/bin/open", localURL).Run()
	case "windows":
		return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", localURL).Run()
	default:
		return exec.Command("xdg-open", localURL).Run()
	}
}

func randomKey() string {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		panic("le système ne peut pas générer de clé locale")
	}
	return base64.RawURLEncoding.EncodeToString(key[:])
}
