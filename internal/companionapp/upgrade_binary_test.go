package companionapp

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testReleaseArchive(t *testing.T, binary []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: BinaryName, Mode: 0o755, Size: int64(len(binary))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(binary); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInstallReleaseBinary_ReplacesVerifiedBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("running binaries cannot be replaced on Windows")
	}
	clearVerifyAttestation(t)
	version := "0.58.0"
	newBinary := []byte("#!/bin/sh\nprintf 'agnostic-ai version 0.58.0\\n'\n")
	archive := testReleaseArchive(t, newBinary)
	asset := fmt.Sprintf("%s_%s_%s.tar.gz", BinaryName, runtime.GOOS, runtime.GOARCH)
	sum := sha256.Sum256(archive)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v" + version + "/checksums.txt":
			_, _ = fmt.Fprintf(w, "%x  %s\n", sum, asset)
		case "/v" + version + "/" + asset:
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), BinaryName)
	if err := os.WriteFile(path, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := installVerifiedRelease(io.Discard, path, version, server.URL, server.Client(), skipProvenance); err != nil {
		t.Fatalf("install release binary: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, newBinary) {
		t.Errorf("installed binary does not match release archive")
	}
}

func TestInstallReleaseBinary_LeavesOriginalOnVerificationFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("running binaries cannot be replaced on Windows")
	}
	clearVerifyAttestation(t)
	version := "0.58.0"
	asset := fmt.Sprintf("%s_%s_%s.tar.gz", BinaryName, runtime.GOOS, runtime.GOARCH)
	archive := testReleaseArchive(t, []byte("#!/bin/sh\nprintf 'agnostic-ai version 0.57.0\\n'\n"))
	sum := sha256.Sum256(archive)
	cases := []struct {
		name      string
		checksums string
		wantError string
	}{
		{"checksum mismatch", fmt.Sprintf("%064x  %s\n", 0, asset), "checksum mismatch"},
		{"missing checksum", "", "is missing"},
		{"version mismatch", fmt.Sprintf("%x  %s\n", sum, asset), "expected"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v" + version + "/checksums.txt":
					_, _ = io.WriteString(w, tc.checksums)
				case "/v" + version + "/" + asset:
					_, _ = w.Write(archive)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			path := filepath.Join(t.TempDir(), BinaryName)
			old := []byte("old binary")
			if err := os.WriteFile(path, old, 0o755); err != nil {
				t.Fatal(err)
			}
			err := installVerifiedRelease(io.Discard, path, version, server.URL, server.Client(), skipProvenance)
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("error = %v, want %q", err, tc.wantError)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, old) {
				t.Errorf("installed binary changed after failed verification")
			}
		})
	}
}

func TestVerifyReleaseBinary_StopsWhenTheContextIsCanceled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake binary is a shell script")
	}
	path := filepath.Join(t.TempDir(), BinaryName)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nsleep 10\nprintf 'agnostic-ai version 0.58.0\\n'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	err := verifyReleaseBinary(ctx, path, "0.58.0")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("verifyReleaseBinary error = %v, want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("verifyReleaseBinary waited %s after the context was canceled", elapsed)
	}
}
