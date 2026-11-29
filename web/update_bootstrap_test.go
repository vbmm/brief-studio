package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func updateFixtureBinary(target updateTarget) []byte {
	data := make([]byte, 128)
	switch target.os {
	case "darwin":
		binary.LittleEndian.PutUint32(data[:4], 0xfeedfacf)
		cpu := uint32(0x01000007)
		if target.arch == "arm64" {
			cpu = 0x0100000c
		}
		binary.LittleEndian.PutUint32(data[4:8], cpu)
		binary.LittleEndian.PutUint32(data[12:16], 2)
	case "windows":
		copy(data, "MZ")
		binary.LittleEndian.PutUint32(data[60:64], 64)
		copy(data[64:], "PE\x00\x00")
		machine := uint16(0x8664)
		if target.arch == "arm64" {
			machine = 0xaa64
		}
		binary.LittleEndian.PutUint16(data[68:70], machine)
		binary.LittleEndian.PutUint16(data[86:88], 2)
		binary.LittleEndian.PutUint16(data[88:90], 0x20b)
	}
	return data
}

type updateFixtureEntry struct {
	name string
	mode fs.FileMode
	data []byte
}

func updateFixtureZIP(t *testing.T, entries ...updateFixtureEntry) *zip.Reader {
	t.Helper()
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		header.SetMode(entry.mode)
		file, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return reader
}

func TestStageUpdatePayloadVerifiesAndCommitsOneBinary(t *testing.T) {
	for _, target := range []updateTarget{
		{os: "darwin", arch: "arm64", binary: "Brief-Studio-Web"},
		{os: "darwin", arch: "amd64", binary: "Brief-Studio-Web"},
		{os: "windows", arch: "arm64", binary: "Brief-Studio-Web.exe"},
		{os: "windows", arch: "amd64", binary: "Brief-Studio-Web.exe"},
	} {
		t.Run(target.os+"-"+target.arch, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "updates")
			file := updateFixtureBinary(target)
			archive := updateFixtureZIP(t,
				updateFixtureEntry{"Brief-Studio-Web/" + target.binary, 0o755, file},
				updateFixtureEntry{"Brief-Studio-Web/LISEZ-MOI.txt", 0o644, []byte("documentation")},
			)
			payload, err := stageUpdatePayload(dir, target, "v0.6.0", archive)
			if err != nil {
				t.Fatal(err)
			}
			if got := readUpdatePayload(dir, "pending"); got != payload || got.Tag != "v0.6.0" {
				t.Fatalf("pending payload = %+v, want %+v", got, payload)
			}
			name, err := checkedUpdatePayload(dir, target, payload)
			if err != nil {
				t.Fatal(err)
			}
			contents, err := os.ReadFile(name)
			if err != nil || !bytes.Equal(contents, file) {
				t.Fatalf("payload differs from ZIP bytes: %v", err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 2 {
				t.Fatalf("want only binary and pending manifest, got %v (%v)", entries, err)
			}
			file[len(file)-1]++
			if err := os.WriteFile(name, file, 0o700); err != nil {
				t.Fatal(err)
			}
			if _, err := checkedUpdatePayload(dir, target, payload); err == nil {
				t.Fatal("accepted changed binary")
			}
			if _, err := stageUpdatePayload(dir, target, "v0.6.0", archive); err != nil {
				t.Fatalf("restaging repaired payload failed: %v", err)
			}
			if _, err := checkedUpdatePayload(dir, target, payload); err != nil {
				t.Fatalf("repaired payload was rejected: %v", err)
			}
		})
	}
}

func TestStageUpdatePayloadRejectsUnexpectedEntryWithoutChangingPending(t *testing.T) {
	target := updateTarget{os: "darwin", arch: "arm64", binary: "Brief-Studio-Web"}
	name := "Brief-Studio-Web/" + target.binary
	valid := updateFixtureEntry{name, 0o755, updateFixtureBinary(target)}
	wrongArch := updateFixtureEntry{name, 0o755, updateFixtureBinary(updateTarget{os: "darwin", arch: "amd64"})}
	linked := updateFixtureEntry{name, fs.ModeSymlink | 0o777, []byte("outside")}
	outside := updateFixtureEntry{"Alternate/" + target.binary, 0o755, valid.data}
	dir := filepath.Join(t.TempDir(), "updates")
	previous, err := stageUpdatePayload(dir, target, "v0.6.0", updateFixtureZIP(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		entries []updateFixtureEntry
	}{
		{"wrong architecture", []updateFixtureEntry{wrongArch}},
		{"symlink", []updateFixtureEntry{linked}},
		{"wrong file path", []updateFixtureEntry{outside}},
		{"duplicate target", []updateFixtureEntry{valid, valid}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := stageUpdatePayload(dir, target, "v0.7.0", updateFixtureZIP(t, test.entries...)); err == nil {
				t.Fatal("staging unexpected entry succeeded")
			}
			if pending := readUpdatePayload(dir, "pending"); pending != previous {
				t.Fatalf("pending payload changed: %+v", pending)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 2 {
				t.Fatalf("failed staging left temporary files: %v (%v)", entries, err)
			}
		})
	}
}

func TestUpdateStartupBannerAcrossWrites(t *testing.T) {
	const banner = "Brief Studio Web 0.6.0\n"
	out := &updateStartupOutput{writer: io.Discard, expected: banner}
	if _, err := io.WriteString(out, "Brief Studio"); err != nil || out.ready {
		t.Fatal("abbreviated banner accepted")
	}
	if _, err := io.WriteString(out, " Web 0.6.0\n"); err != nil || !out.ready {
		t.Fatal("complete banner rejected")
	}
	invalid := &updateStartupOutput{writer: io.Discard, expected: banner}
	if _, err := io.WriteString(invalid, "Something else\nBrief Studio Web 0.6.0\n"); err != nil || invalid.ready {
		t.Fatal("banner later in child output accepted")
	}
	probe := &updateStartupOutput{writer: io.Discard, expected: "0.6.0\n", exact: true}
	if _, err := io.WriteString(probe, "0.6.0\n"); err != nil || !probe.ready {
		t.Fatal("exact version probe rejected")
	}
	if _, err := io.WriteString(probe, "extra output"); err != nil || probe.ready {
		t.Fatal("accepted extra version probe output")
	}
}
