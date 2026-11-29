package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

type updateTransport func(*http.Request) (*http.Response, error)

func (transport updateTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func fakeUpdateArchive(t *testing.T, target updateTarget) []byte {
	t.Helper()
	var header [128]byte
	put16, put32 := binary.LittleEndian.PutUint16, binary.LittleEndian.PutUint32
	if target.os == "darwin" {
		put32(header[:4], 0xfeedfacf)
		put32(header[12:16], 2)
		cpu := uint32(0x01000007)
		if target.arch == "arm64" {
			cpu = 0x0100000c
		}
		put32(header[4:8], cpu)
	} else {
		copy(header[:2], "MZ")
		put32(header[60:64], 64)
		copy(header[64:68], "PE\x00\x00")
		machine := uint16(0x8664)
		if target.arch == "arm64" {
			machine = 0xaa64
		}
		put16(header[68:70], machine)
		put16(header[86:88], 2)
		put16(header[88:90], 0x20b)
	}
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	entry, err := writer.Create("Brief-Studio-Web/" + target.binary)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(header[:]); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUpdaterVerifiesTargetAndGitHubDigestBeforeStaging(t *testing.T) {
	target := nativeUpdateTarget()
	if target.binary == "" {
		t.Skip("automatic updates require a supported platform")
	}
	const tag = "v0.5.2"
	archive := fakeUpdateArchive(t, target)
	valid := githubAsset{target.archiveName(tag), "uploaded", int64(len(archive)), fmt.Sprintf("sha256:%x", sha256.Sum256(archive))}
	wrongDigest := valid
	wrongDigest.Digest = "sha256:" + strings.Repeat("0", 64)
	wrongPlatform := valid
	wrongPlatform.Name = "Brief-Studio-0.5.2-Web-Other-x64.zip"
	unverified := valid
	unverified.Digest = ""
	cases := []struct {
		name, status string
		prerelease   bool
		disabled     bool
		asset        githubAsset
		downloads    int
	}{
		{"valid", "ready", false, false, valid, 1},
		{"invalid digest", "error", false, false, wrongDigest, 1},
		{"no digest", "available", false, false, unverified, 0},
		{"wrong platform", "current", false, false, wrongPlatform, 0},
		{"prerelease", "current", true, false, valid, 0},
		{"paused", "available", false, true, valid, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "updates")
			u := newUpdater(dir, "0.5.1", target, true)
			if tc.disabled {
				if err := u.setAutomatic(false); err != nil {
					t.Fatal(err)
				}
			}
			release := githubRelease{Tag: tag, Assets: []githubAsset{tc.asset}, Prerelease: tc.prerelease}
			meta, err := json.Marshal(release)
			if err != nil {
				t.Fatal(err)
			}
			downloads := 0
			u.client.Transport = updateTransport(func(req *http.Request) (*http.Response, error) {
				body := meta
				switch req.URL.String() {
				case releasesAPI:
				case releaseDownloads + tag + "/" + valid.Name:
					downloads++
					body = archive
				default:
					t.Fatalf("unexpected update destination %s", req.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}, nil
			})
			u.check(context.Background())
			if state := u.snapshot(); state.Status != tc.status || downloads != tc.downloads {
				t.Fatalf("got %+v and %d downloads", state, downloads)
			}
			pending := readUpdatePayload(dir, "pending")
			if (pending.Tag == tag) != (tc.status == "ready") {
				t.Fatalf("unexpected pending record %+v", pending)
			}
			if tc.disabled && newUpdater(dir, "0.5.1", target, true).snapshot().Automatic {
				t.Fatal("opt-out did not survive restart")
			}
		})
	}
}

func TestUpdateRoutesUseLocalSessionAndQueueManualCheck(t *testing.T) {
	s := testServer(t)
	s.updater = newUpdater(filepath.Join(t.TempDir(), "updates"), "0.5.1", nativeUpdateTarget(), false)
	router := s.handler()
	req := httptest.NewRequest(http.MethodPost, s.origin+"/api/update", strings.NewReader(`{"check":true}`))
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized || len(s.updater.requests) != 0 {
		t.Fatalf("unauthenticated update request got %d", res.Code)
	}
	req = httptest.NewRequest(http.MethodPost, s.origin+"/api/update", strings.NewReader(`{"check":true}`))
	req.AddCookie(&http.Cookie{Name: s.cookieName, Value: s.browserKey})
	req.Header.Set("Origin", s.origin)
	req.Header.Set("X-BriefStudio-Request", "1")
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	var state updateState
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &state) != nil || state.Status != "checking" || len(s.updater.requests) != 1 {
		t.Fatalf("manual check response: %d %s", res.Code, res.Body)
	}
}

func TestStableUpdateVersionAndRedirectBoundaries(t *testing.T) {
	for _, tag := range []string{"v0.5.1", "v0.5.0", "v1.0.0-rc.1", "2.9999999999.0", "2.0.9999999999", "v1.0.0/../../latest"} {
		if newerVersion(tag, "0.5.1") {
			t.Errorf("accepted unsupported or non-newer version %q", tag)
		}
	}
	if !newerVersion("v0.10.0", "0.9.7") {
		t.Error("version comparison is not numeric")
	}
	from := httptest.NewRequest(http.MethodGet, releaseDownloads+"v0.5.2/asset.zip", nil)
	for _, test := range []struct {
		target string
		allow  bool
	}{
		{"https://release-assets.githubusercontent.com/asset?signature=opaque", true},
		{"https://objects.githubusercontent.com/asset", true},
		{"http://release-assets.githubusercontent.com/asset", false},
		{"https://release-assets.githubusercontent.com:8443/asset", false},
		{"https://release-assets.githubusercontent.com.example/asset", false},
		{"https://example.com/asset", false},
	} {
		to := httptest.NewRequest(http.MethodGet, test.target, nil)
		if allowed := checkUpdateRedirect(to, []*http.Request{from}) == nil; allowed != test.allow {
			t.Errorf("redirect to %s allowed=%v", test.target, allowed)
		}
	}
}
