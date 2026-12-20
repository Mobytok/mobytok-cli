package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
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
	"runtime"
	"strings"
	"time"
)

const Repo = "Mobytok/mobytok-cli"

type release struct {
	TagName string  `json:"tag_name"`
	Assets  []asset `json:"assets"`
}

type asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func SelfUpdate(ctx context.Context, currentVersion string) error {
	client := &http.Client{Timeout: 60 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+Repo+"/releases/latest", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to check latest release (%d)", resp.StatusCode)
	}
	var rel release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return err
	}
	if rel.TagName == "" {
		return errors.New("latest release has no tag")
	}
	if rel.TagName == currentVersion {
		fmt.Printf("mt is already up to date (%s).\n", currentVersion)
		return nil
	}

	ext := "tar.gz"
	if runtime.GOOS == "windows" {
		ext = "zip"
	}
	wantAsset := fmt.Sprintf("mt_%s_%s_%s.%s", strings.TrimPrefix(rel.TagName, "v"), runtime.GOOS, runtime.GOARCH, ext)
	var archiveURL, checksumURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case wantAsset:
			archiveURL = a.BrowserDownloadURL
		case "checksums.txt":
			checksumURL = a.BrowserDownloadURL
		}
	}
	if archiveURL == "" || checksumURL == "" {
		return fmt.Errorf("release %s missing %s or checksums.txt", rel.TagName, wantAsset)
	}

	checksums, err := downloadBytes(ctx, client, checksumURL)
	if err != nil {
		return err
	}
	expectedHash, err := findChecksum(checksums, wantAsset)
	if err != nil {
		return err
	}
	archiveBytes, err := downloadBytes(ctx, client, archiveURL)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(archiveBytes)
	actualHash := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actualHash, expectedHash) {
		return fmt.Errorf("checksum mismatch for %s", wantAsset)
	}

	binName := "mt"
	if runtime.GOOS == "windows" {
		binName = "mt.exe"
	}
	binBytes, err := extractBinary(archiveBytes, ext, binName)
	if err != nil {
		return err
	}

	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	tmpPath := filepath.Join(filepath.Dir(exePath), ".mt.update.tmp")
	if err := os.WriteFile(tmpPath, binBytes, 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	fmt.Printf("Updated mt %s -> %s\n", currentVersion, rel.TagName)
	return nil
}

func downloadBytes(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s failed (%d)", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func findChecksum(data []byte, filename string) (string, error) {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == filename {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("checksum not found for %s", filename)
}

func extractBinary(archive []byte, ext, name string) ([]byte, error) {
	if ext == "zip" {
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if filepath.Base(f.Name) == name {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(rc)
			}
		}
		return nil, fmt.Errorf("%s not found in zip", name)
	}
	gr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if filepath.Base(hdr.Name) == name {
			return io.ReadAll(tr)
		}
	}
	return nil, fmt.Errorf("%s not found in tar.gz", name)
}
