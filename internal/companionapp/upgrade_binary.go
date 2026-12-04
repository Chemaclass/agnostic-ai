package companionapp

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	maxReleaseArchive   = 64 << 20
	maxReleaseBinary    = 128 << 20
	maxChecksumsFile    = 1 << 20
	windowsInstallerURL = "https://raw.githubusercontent.com/" + RepoOwner + "/" + RepoName + "/main/scripts/install.ps1"
)

func StandalonePlatformError(goos string) error {
	if goos == "windows" {
		return fmt.Errorf("standalone binary updates on Windows require the installer: irm %s | iex", windowsInstallerURL)
	}
	if goos != "darwin" && goos != "linux" {
		return fmt.Errorf("standalone binary updates are unsupported on %s", goos)
	}
	return nil
}

func InstallReleaseBinary(out io.Writer, path, version, baseURL string, client *http.Client) error {
	return installVerifiedRelease(out, path, version, baseURL, client, ghProvenance)
}

func installVerifiedRelease(out io.Writer, path, version, baseURL string, client *http.Client, verify provenanceCheck) error {
	if app, bundled := companionAppForCommand(path); bundled {
		return fmt.Errorf("%s: use Check for updates in the companion circle's right-click menu to update the app and its bundled CLI together", app)
	}
	if err := StandalonePlatformError(runtime.GOOS); err != nil {
		return err
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return fmt.Errorf("no release binary for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	current, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if !current.Mode().IsRegular() {
		return fmt.Errorf("%s: installed binary is not a regular file", path)
	}

	asset := fmt.Sprintf("%s_%s_%s.tar.gz", BinaryName, runtime.GOOS, runtime.GOARCH)
	checksums, err := downloadReleaseAsset(client, releaseAssetURL(baseURL, version, "checksums.txt"), maxChecksumsFile)
	if err != nil {
		return UpdateError("download-failed", fmt.Errorf("checksums.txt: %w", err))
	}
	want, err := releaseChecksum(checksums, asset)
	if err != nil {
		return err
	}
	archive, err := downloadReleaseAsset(client, releaseAssetURL(baseURL, version, asset), maxReleaseArchive)
	if err != nil {
		return UpdateError("download-failed", fmt.Errorf("%s: %w", asset, err))
	}
	got := sha256.Sum256(archive)
	if got != want {
		return UpdateError("checksum-mismatch", fmt.Errorf("%s: checksum mismatch", asset))
	}
	if err := CheckReleaseProvenance(out, archive, asset, version, verify); err != nil {
		return err
	}

	staged, err := os.CreateTemp(filepath.Dir(path), ".agnostic-ai-update-*")
	if err != nil {
		return fmt.Errorf("%s: stage update: %w", path, err)
	}
	defer func() { _ = os.Remove(staged.Name()) }()
	if err := extractReleaseFile(staged, archive, BinaryName); err != nil {
		_ = staged.Close()
		return fmt.Errorf("%s: %w", asset, err)
	}
	if err := staged.Chmod(0o755); err != nil {
		_ = staged.Close()
		return fmt.Errorf("%s: set executable mode: %w", staged.Name(), err)
	}
	if err := staged.Close(); err != nil {
		return fmt.Errorf("%s: close staged binary: %w", staged.Name(), err)
	}
	if err := verifyReleaseBinary(context.Background(), staged.Name(), version); err != nil {
		return err
	}
	if err := os.Rename(staged.Name(), path); err != nil {
		return fmt.Errorf("%s: replace binary: %w", path, err)
	}
	return nil
}

func releaseAssetURL(baseURL, version, asset string) string {
	return strings.TrimRight(baseURL, "/") + "/" + url.PathEscape("v"+version) + "/" + asset
}

func downloadReleaseAsset(client *http.Client, assetURL string, limit int64) ([]byte, error) {
	return downloadReleaseAssetContext(context.Background(), client, assetURL, limit)
}

func downloadReleaseAssetContext(ctx context.Context, client *http.Client, assetURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return nil, releaseAssetMissing{"download: " + resp.Status}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("download exceeds %d bytes", limit)
	}
	return data, nil
}

func releaseChecksum(data []byte, asset string) ([sha256.Size]byte, error) {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[len(fields)-1] != asset {
			continue
		}
		if len(fields) != 2 {
			return [sha256.Size]byte{}, UpdateError("checksum-list-invalid", fmt.Errorf("checksums.txt: invalid checksum for %s", asset))
		}
		decoded, err := hex.DecodeString(fields[0])
		if err != nil || len(decoded) != sha256.Size {
			return [sha256.Size]byte{}, UpdateError("checksum-list-invalid", fmt.Errorf("checksums.txt: invalid checksum for %s", asset))
		}
		var sum [sha256.Size]byte
		copy(sum[:], decoded)
		return sum, nil
	}
	return [sha256.Size]byte{}, releaseAssetMissing{fmt.Sprintf("checksums.txt: %s is missing", asset)}
}

// releaseAssetMissing is a release that does not publish the asset asked
// for, as opposed to one that could not be reached or did not verify.
type releaseAssetMissing struct{ message string }

func (e releaseAssetMissing) Error() string { return e.message }

// extractReleaseFile copies the file called name out of a release archive.
func extractReleaseFile(dst io.Writer, archive []byte, name string) error {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			return fmt.Errorf("archive has no %s binary", name)
		}
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		if header.Name != name && header.Name != "./"+name {
			continue
		}
		// Both '0' and NUL mark regular files in tar archives.
		if header.Typeflag != tar.TypeReg && header.Typeflag != 0 {
			return fmt.Errorf("archive %s is not a regular file", name)
		}
		if header.Size <= 0 || header.Size > maxReleaseBinary {
			return fmt.Errorf("archive %s has invalid size", name)
		}
		if _, err := io.CopyN(dst, tr, header.Size); err != nil {
			return fmt.Errorf("extract %s: %w", name, err)
		}
		return nil
	}
}

func verifyReleaseBinary(ctx context.Context, path, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return fmt.Errorf("%s: verify version: %w", path, err)
	}
	want := BinaryName + " version " + version
	if strings.TrimSpace(string(output)) != want {
		return UpdateError("version-mismatch", fmt.Errorf("%s: expected %q, got %q", path, want, strings.TrimSpace(string(output))))
	}
	return nil
}
