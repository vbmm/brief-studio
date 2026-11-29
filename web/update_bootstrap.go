package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"briefstudio/web/internal/sessionvault"
)

const updateProfileInUseExit = 73

var errUpdatePayloadRejected = errors.New("cette version n’a pas démarré sur cet ordinateur")

type updatePayload struct {
	Tag    string `json:"tag"`
	Digest string `json:"digest"`
}

func (p updatePayload) valid() bool {
	// Three uint32 version components and an optional leading v.
	return len(p.Tag) <= 33 && stableTag.MatchString(p.Tag) && validUpdateDigest(p.Digest)
}

func (p updatePayload) path(dir string, target updateTarget) string {
	ext := filepath.Ext(target.binary)
	return filepath.Join(dir, strings.TrimSuffix(target.binary, ext)+"-"+strings.TrimPrefix(p.Tag, "v")+"-"+p.Digest+ext)
}

func updateStorageDir(dir string, create bool) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	profile, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	profileInfo, err := os.Stat(profile)
	if err != nil {
		return "", err
	}
	if !profileInfo.IsDir() || runtime.GOOS != "windows" && profileInfo.Mode().Perm()&0o022 != 0 {
		return "", errors.New("dossier de profil de mise à jour invalide")
	}
	path := filepath.Join(profile, filepath.Base(abs))
	if create {
		if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return "", errors.New("dossier de mise à jour invalide")
	}
	return path, nil
}

func writeUpdateJSON(dir, name string, value any) error {
	path, err := updateStorageDir(dir, true)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(path, ".metadata-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := errors.Join(json.NewEncoder(file).Encode(value), file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(path, name))
}

func readUpdatePayload(dir, slot string) updatePayload {
	path, err := updateStorageDir(dir, false)
	if err != nil {
		return updatePayload{}
	}
	data, err := sessionvault.ReadPrivateProfileFile(filepath.Join(path, slot+".json"), 1<<10)
	var payload updatePayload
	if err != nil || json.Unmarshal(data, &payload) != nil || !payload.valid() {
		return updatePayload{}
	}
	return payload
}

func stageUpdatePayload(dir string, target updateTarget, tag string, archive *zip.Reader) (updatePayload, error) {
	var payload updatePayload
	if len(tag) > 33 || !stableTag.MatchString(tag) || target.binary == "" {
		return payload, errors.New("cible de mise à jour invalide")
	}
	var entry *zip.File
	for _, file := range archive.File {
		if file.Name != "Brief-Studio-Web/"+target.binary {
			continue
		}
		if entry != nil || !file.Mode().IsRegular() || file.UncompressedSize64 == 0 || file.UncompressedSize64 > maxUpdateBytes {
			return payload, errors.New("exécutable inattendu dans le ZIP de mise à jour")
		}
		entry = file
	}
	if entry == nil {
		return payload, errors.New("exécutable absent du ZIP de mise à jour")
	}
	path, err := updateStorageDir(dir, true)
	if err != nil {
		return payload, err
	}
	src, err := entry.Open()
	if err != nil {
		return payload, err
	}
	defer src.Close()
	file, err := os.CreateTemp(path, ".payload-*")
	if err != nil {
		return payload, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	digest := sha256.New()
	count, err := io.Copy(io.MultiWriter(file, digest), io.LimitReader(src, maxUpdateBytes+1))
	if err != nil || count > maxUpdateBytes || uint64(count) != entry.UncompressedSize64 {
		return payload, errors.New("copie incomplète de l’exécutable de mise à jour")
	}
	if !matchesUpdateTarget(file, target) {
		return payload, errors.New("l’exécutable de mise à jour ne correspond pas à cet ordinateur")
	}
	if err := errors.Join(file.Chmod(0o700), file.Sync(), file.Close()); err != nil {
		return payload, err
	}
	payload = updatePayload{Tag: tag, Digest: hex.EncodeToString(digest.Sum(nil))}
	if payload == readUpdatePayload(path, "rejected") {
		return updatePayload{}, errUpdatePayloadRejected
	}
	// Content-addressed filenames keep the running executable in place, including on Windows.
	if _, err := checkedUpdatePayload(path, target, payload); err != nil {
		if err := os.Rename(file.Name(), payload.path(path, target)); err != nil {
			return updatePayload{}, err
		}
	}
	if err := writeUpdateJSON(path, "pending.json", payload); err != nil {
		return updatePayload{}, err
	}
	return payload, nil
}

// Inspect only the bounded architecture headers. The ZIP was already authenticated
// before extraction, and the extracted binary digest is verified again on launch.
func matchesUpdateTarget(src io.ReaderAt, target updateTarget) bool {
	var header [64]byte
	if _, err := src.ReadAt(header[:], 0); err != nil {
		return false
	}
	switch target.os {
	case "darwin":
		const machO64 = 0xfeedfacf
		const machOExecute = 2
		cpu := binary.LittleEndian.Uint32(header[4:8])
		return binary.LittleEndian.Uint32(header[:4]) == machO64 &&
			binary.LittleEndian.Uint32(header[12:16]) == machOExecute &&
			((target.arch == "amd64" && cpu == 0x01000007) || (target.arch == "arm64" && cpu == 0x0100000c))
	case "windows":
		if string(header[:2]) != "MZ" {
			return false
		}
		offset := int64(binary.LittleEndian.Uint32(header[60:64]))
		if offset < int64(len(header)) || offset > maxUpdateBytes-26 {
			return false
		}
		var pe [26]byte
		if _, err := src.ReadAt(pe[:], offset); err != nil {
			return false
		}
		machine := binary.LittleEndian.Uint16(pe[4:6])
		characteristics := binary.LittleEndian.Uint16(pe[22:24])
		return string(pe[:4]) == "PE\x00\x00" && binary.LittleEndian.Uint16(pe[24:26]) == 0x20b &&
			characteristics&0x0002 != 0 && characteristics&0x2000 == 0 &&
			((target.arch == "amd64" && machine == 0x8664) || (target.arch == "arm64" && machine == 0xaa64))
	default:
		return false
	}
}

func checkedUpdatePayload(dir string, target updateTarget, payload updatePayload) (string, error) {
	if !payload.valid() || target.binary == "" {
		return "", errors.New("métadonnées de mise à jour invalides")
	}
	path, err := updateStorageDir(dir, false)
	if err != nil {
		return "", err
	}
	name := payload.path(path, target)
	before, err := os.Lstat(name)
	if err != nil {
		return "", err
	}
	if !before.Mode().IsRegular() || before.Size() < 1 || before.Size() > maxUpdateBytes ||
		runtime.GOOS != "windows" && before.Mode().Perm() != 0o700 {
		return "", errors.New("fichier de mise à jour invalide")
	}
	file, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) || !matchesUpdateTarget(file, target) {
		return "", errors.New("exécutable de mise à jour invalide")
	}
	digest := sha256.New()
	count, err := io.Copy(digest, io.LimitReader(file, maxUpdateBytes+1))
	if err != nil || count != before.Size() || hex.EncodeToString(digest.Sum(nil)) != payload.Digest {
		return "", errors.New("empreinte de l’exécutable de mise à jour invalide")
	}
	return name, nil
}

// The original launcher remains in the extracted folder. It dispatches to one
// verified executable in the profile, without replacing a running executable.
func launchUpdatedBinary(dir string, target updateTarget, installed string, allowPending bool, args []string) (bool, error) {
	active := readUpdatePayload(dir, "active")
	pending := readUpdatePayload(dir, "pending")
	if allowPending && newerVersion(pending.Tag, installed) && (!active.valid() || newerVersion(pending.Tag, active.Tag)) {
		name, verified := checkedUpdatePayload(dir, target, pending)
		if verified == nil {
			if handled, err := runUpdatePayload(name, pending.Tag, args); handled {
				return true, err
			}
		}
		rejectFailedUpdate(dir, "pending", pending, verified == nil)
		fmt.Fprintln(os.Stderr, "La mise à jour préparée n’a pas pu démarrer. Brief Studio ouvre la version précédente.")
	}
	if newerVersion(active.Tag, installed) {
		name, verified := checkedUpdatePayload(dir, target, active)
		if verified == nil {
			if handled, err := runUpdatePayload(name, active.Tag, args); handled {
				return true, err
			}
		}
		rejectFailedUpdate(dir, "active", active, verified == nil)
		fmt.Fprintln(os.Stderr, "La version locale mise à jour n’a pas pu démarrer. Brief Studio ouvre la version du lanceur.")
	}
	return false, nil
}

func rejectFailedUpdate(dir, slot string, failed updatePayload, remember bool) {
	// Another launch may have successfully promoted the same update meanwhile.
	_, lock, _ := sessionvault.OpenAll(filepath.Dir(dir))
	if lock == nil {
		return
	}
	defer lock.Close()
	if readUpdatePayload(dir, slot) != failed {
		return
	}
	// An older active fallback must not displace the record of a newer failed candidate.
	rejected := readUpdatePayload(dir, "rejected")
	if remember && !newerVersion(rejected.Tag, failed.Tag) && writeUpdateJSON(dir, "rejected.json", failed) != nil {
		return
	}
	_ = os.Remove(filepath.Join(dir, slot+".json"))
}

func runUpdatePayload(name, tag string, args []string) (bool, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	expectedVersion := strings.TrimPrefix(tag, "v") + "\n"
	probeContext, cancel := context.WithTimeout(ctx, 8*time.Second)
	probeOutput := &updateStartupOutput{writer: io.Discard, expected: expectedVersion, exact: true}
	probe := exec.CommandContext(probeContext, name, "--version")
	probe.Stdout = probeOutput
	probe.WaitDelay = 2 * time.Second
	probeErr := probe.Run()
	cancel()
	if ctx.Err() != nil {
		return true, nil
	}
	if probeErr != nil || !probeOutput.ready {
		return false, nil
	}
	cmd := exec.Command(name, append([]string{"--update-payload"}, args...)...)
	output := &updateStartupOutput{writer: os.Stdout, expected: "Brief Studio Web " + expectedVersion}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, output, os.Stderr
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return false, nil
	}
	finished := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			// Windows delivers console interrupts to both attached processes.
			if runtime.GOOS != "windows" {
				_ = cmd.Process.Signal(os.Interrupt)
			}
		case <-finished:
		}
	}()
	err := cmd.Wait()
	close(finished)
	if ctx.Err() != nil {
		return true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == updateProfileInUseExit {
		return true, sessionvault.ErrInUse
	}
	if !output.ready {
		return false, nil
	}
	return true, err
}

type updateStartupOutput struct {
	writer   io.Writer
	expected string
	prefix   string
	exact    bool
	ready    bool
}

func (out *updateStartupOutput) Write(p []byte) (int, error) {
	remaining := len(out.expected) - len(out.prefix)
	if remaining > 0 {
		out.prefix += string(p[:min(remaining, len(p))])
		out.ready = out.prefix == out.expected
	}
	if out.exact && len(p) > remaining {
		out.ready = false
	}
	return out.writer.Write(p)
}

// The update is accepted only from the expected executable after the app
// initialized the protected profile and the local server is ready to start.
func promoteUpdatePayload(dir string, target updateTarget, installed string) error {
	pending := readUpdatePayload(dir, "pending")
	if !pending.valid() || strings.TrimPrefix(pending.Tag, "v") != installed {
		return nil
	}
	executable, err := os.Executable()
	if err != nil || filepath.Base(executable) != filepath.Base(pending.path(dir, target)) {
		return nil
	}
	name, err := checkedUpdatePayload(dir, target, pending)
	if err != nil {
		return err
	}
	executableInfo, err := os.Stat(executable)
	if err != nil {
		return err
	}
	binaryInfo, err := os.Stat(name)
	if err != nil || !os.SameFile(executableInfo, binaryInfo) {
		return errors.New("l’exécutable ouvert diffère de la mise à jour préparée")
	}
	if err := writeUpdateJSON(dir, "active.json", pending); err != nil {
		return err
	}
	return os.Remove(filepath.Join(filepath.Dir(name), "pending.json"))
}
