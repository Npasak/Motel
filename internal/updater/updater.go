package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	GitHubRepo        = "Npasak/Motel"
	ExpectedAssetName = "Motel_x64_ReadyToUse.zip"
	ExeFileName       = "monk-stay.exe"
)

// Status represents the latest release check result and update capability.
type Status struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	UpdateAvailable bool   `json:"update_available"`
	CanAutoUpdate   bool   `json:"can_auto_update"`
	Arch            string `json:"arch"`
	ReleaseURL      string `json:"release_url"`
	ReleaseNotes    string `json:"release_notes"`
	AssetURL        string `json:"asset_url,omitempty"`
	AssetSize       int64  `json:"asset_size,omitempty"`
	CheckedAt       string `json:"checked_at,omitempty"`
	CheckError      string `json:"check_error,omitempty"`
}

type githubRelease struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
	Body    string `json:"body"`
	Draft   bool   `json:"draft"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
	} `json:"assets"`
}

// CanSelfUpdate returns true only on Windows x64 where GitHub x64 releases apply.
func CanSelfUpdate() bool {
	return runtime.GOOS == "windows" && runtime.GOARCH == "amd64"
}

// CompareSemver compares two semantic version strings (e.g. "v1.0.1" vs "v1.0.2").
// Returns -1 if a < b, 0 if a == b, and 1 if a > b.
func CompareSemver(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func parseSemver(v string) [3]int {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		n, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err == nil && n >= 0 {
			out[i] = n
		}
	}
	return out
}

// CheckLatest queries GitHub Releases API for the latest published release.
// It uses a short timeout and returns CheckError instead of failing hard when offline.
func CheckLatest(ctx context.Context, currentVersion string) Status {
	status := Status{
		CurrentVersion: currentVersion,
		CanAutoUpdate:  CanSelfUpdate(),
		Arch:           runtime.GOARCH,
		CheckedAt:      time.Now().Format(time.RFC3339),
	}

	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", GitHubRepo)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, apiURL, nil)
	if err != nil {
		status.CheckError = err.Error()
		return status
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Motel-AutoUpdater/1.0")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		status.CheckError = "ไม่สามารถเชื่อมต่อ GitHub เพื่อตรวจสอบอัปเดตได้"
		return status
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		status.CheckError = fmt.Sprintf("GitHub ตอบกลับสถานะ %d", resp.StatusCode)
		return status
	}

	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rel); err != nil {
		status.CheckError = "อ่านข้อมูลเวอร์ชันจาก GitHub ไม่สำเร็จ"
		return status
	}

	status.LatestVersion = strings.TrimSpace(rel.TagName)
	status.ReleaseURL = strings.TrimSpace(rel.HTMLURL)
	status.ReleaseNotes = strings.TrimSpace(rel.Body)

	for _, asset := range rel.Assets {
		if strings.EqualFold(strings.TrimSpace(asset.Name), ExpectedAssetName) {
			status.AssetURL = strings.TrimSpace(asset.BrowserDownloadURL)
			status.AssetSize = asset.Size
			break
		}
	}

	if status.LatestVersion != "" && CompareSemver(currentVersion, status.LatestVersion) < 0 && status.AssetURL != "" {
		status.UpdateAvailable = true
	}
	return status
}

// ExtractExeFromZip extracts only monk-stay.exe from the release zip into destPath,
// ensuring database and backup files are never touched.
func ExtractExeFromZip(zipBytes []byte, destPath string) error {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return fmt.Errorf("เปิดไฟล์ zip ไม่สำเร็จ: %w", err)
	}

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		normalized := strings.ReplaceAll(f.Name, "\\", "/")
		base := filepath.Base(normalized)
		if !strings.EqualFold(base, ExeFileName) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("อ่าน %s จาก zip ไม่สำเร็จ: %w", ExeFileName, err)
		}
		defer rc.Close()

		tmpPath := destPath + ".tmp"
		out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
		if err != nil {
			return fmt.Errorf("สร้างไฟล์ %s ไม่สำเร็จ: %w", tmpPath, err)
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, 200<<20))
		closeErr := out.Close()
		if copyErr != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("เขียน %s ไม่สำเร็จ: %w", ExeFileName, copyErr)
		}
		if closeErr != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("ปิดไฟล์ %s ไม่สำเร็จ: %w", tmpPath, closeErr)
		}
		if n == 0 {
			_ = os.Remove(tmpPath)
			return errors.New("ไฟล์ monk-stay.exe ใน zip ว่างเปล่า")
		}
		if err := os.Rename(tmpPath, destPath); err != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("ย้ายไฟล์ %s ไม่สำเร็จ: %w", destPath, err)
		}
		return nil
	}

	return fmt.Errorf("ไม่พบไฟล์ %s ภายในแพ็กเกจอัปเดต", ExeFileName)
}

// DownloadAndStage downloads the release zip, creates a pre-update encrypted backup,
// extracts monk-stay.new.exe alongside exePath, and returns the path to a %TEMP% swap script.
func DownloadAndStage(ctx context.Context, assetURL, exePath string, backupFn func() (string, error)) (string, error) {
	if !CanSelfUpdate() {
		return "", fmt.Errorf("ระบบอัปเดตอัตโนมัติรองรับเฉพาะ Windows x64 (เครื่องนี้เป็น %s/%s)", runtime.GOOS, runtime.GOARCH)
	}
	if strings.TrimSpace(assetURL) == "" {
		return "", errors.New("ไม่พบลิงก์ดาวน์โหลดแพ็กเกจอัปเดต")
	}

	dlCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, assetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Motel-AutoUpdater/1.0")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("ดาวน์โหลดแพ็กเกจอัปเดตไม่สำเร็จ: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ดาวน์โหลดอัปเดตไม่สำเร็จ (HTTP %d)", resp.StatusCode)
	}

	zipBytes, err := io.ReadAll(io.LimitReader(resp.Body, 150<<20))
	if err != nil {
		return "", fmt.Errorf("อ่านไฟล์แพ็กเกจไม่สำเร็จ: %w", err)
	}

	if backupFn != nil {
		if _, err := backupFn(); err != nil {
			return "", fmt.Errorf("สำรองฐานข้อมูลก่อนอัปเดตไม่สำเร็จ: %w", err)
		}
	}

	exeDir := filepath.Dir(exePath)
	newExePath := filepath.Join(exeDir, "monk-stay.new.exe")
	if err := ExtractExeFromZip(zipBytes, newExePath); err != nil {
		return "", err
	}

	cmdPath := filepath.Join(os.TempDir(), fmt.Sprintf("motel_updater_%d.cmd", os.Getpid()))
	oldExePath := filepath.Join(exeDir, "monk-stay.old.exe")
	script := fmt.Sprintf(`@echo off
setlocal
ping -n 3 127.0.0.1 >nul
taskkill /F /IM monk-stay.exe >nul 2>&1
ping -n 2 127.0.0.1 >nul
set /a tries=0
:waitloop
set /a tries+=1
if exist "%s" del /f /q "%s" >nul 2>&1
move /y "%s" "%s" >nul 2>&1
if errorlevel 1 (
    if %%tries%% GEQ 15 goto fail
    ping -n 2 127.0.0.1 >nul
    goto waitloop
)
move /y "%s" "%s" >nul 2>&1
if errorlevel 1 (
    move /y "%s" "%s" >nul 2>&1
    goto fail
)
start "" /D "%s" "%s"
:fail
del "%%~f0" >nul 2>&1
`, oldExePath, oldExePath, exePath, oldExePath, newExePath, exePath, oldExePath, exePath, exeDir, exePath)

	if err := os.WriteFile(cmdPath, []byte(script), 0700); err != nil {
		return "", fmt.Errorf("สร้างสคริปต์สลับเวอร์ชันไม่สำเร็จ: %w", err)
	}
	return cmdPath, nil
}

// LaunchSwapScript starts the detached Windows .cmd updater script.
func LaunchSwapScript(cmdPath string) error {
	cmd := exec.Command("cmd.exe", "/C", cmdPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x00000008 | 0x00000200, // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	}
	return cmd.Start()
}
