package main

import (
	"embed"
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
	"syscall"
	"time"

	"motel/internal/config"
	"motel/internal/crypto"
	"motel/internal/db"
	"motel/internal/handler"
	"motel/internal/his"
	"motel/internal/singleinstance"
)

// AppVersion is injected at build time via -ldflags "-X main.AppVersion=v1.0.8".
var AppVersion = "v1.0.8"

//go:embed web/*
var embeddedWeb embed.FS

func main() {
	noWindow := flag.Bool("no-window", false, "รันเฉพาะเซิร์ฟเวอร์โดยไม่เปิดหน้าต่าง Desktop")
	seedCount := flag.Int("seed", 0, "เพิ่มข้อมูลตัวอย่าง N รายการลงฐานข้อมูลแล้วจบการทำงาน")
	flag.Parse()

	if logFile, err := os.OpenFile("monk-stay.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644); err == nil {
		log.SetOutput(logFile)
		defer logFile.Close()
	}

	cfg := config.Load()
	cfg.AppVersion = AppVersion
	dbKey := crypto.DeriveKey(cfg.BackupUser, cfg.BackupPass)

	if *seedCount > 0 {
		store, err := db.OpenEncrypted(cfg.DBPath, dbKey)
		if err != nil {
			log.Fatalf("failed to open encrypted sqlite (%s): %v", cfg.DBPath, err)
		}
		if err := store.SeedSampleData(*seedCount); err != nil {
			store.Close()
			log.Fatalf("seed failed: %v", err)
		}
		store.Close()
		log.Printf("seeded %d sample records into %s", *seedCount, cfg.DBPath)
		return
	}

	localURL := fmt.Sprintf("http://localhost:%s", cfg.Port)
	addr := ":" + cfg.Port
	activeURLFile := filepath.Join(os.TempDir(), "monk-stay-active.url")

	releaseLock, alreadyRunning, lockErr := singleinstance.Acquire("Local\\MotelMonkStaySingleInstanceMutex")
	if lockErr == nil && alreadyRunning {
		targetURL := localURL
		if raw, rErr := os.ReadFile(activeURLFile); rErr == nil {
			if u := string(bytesTrimSpace(raw)); u != "" {
				targetURL = u
			}
		}
		if !*noWindow && isServerAlive(targetURL+"/login") {
			log.Printf("พบ monk-stay.exe ทำงานอยู่แล้วที่ %s กำลังเปิดหน้าต่างแอป...", targetURL)
			openDesktopWindow(targetURL)
		}
		return
	}
	if releaseLock != nil {
		defer releaseLock()
	}

	// If another instance is already listening on this port, open the window to it and exit.
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if !*noWindow && isServerAlive(localURL+"/login") {
			log.Printf("พบเซิร์ฟเวอร์ทำงานอยู่แล้วที่ %s กำลังเปิดหน้าต่างแอป...", localURL)
			openDesktopWindow(localURL)
			return
		}
		log.Fatalf("ไม่สามารถเปิดพอร์ต %s: %v", cfg.Port, err)
	}
	_ = os.WriteFile(activeURLFile, []byte(localURL), 0644)
	defer os.Remove(activeURLFile)

	store, err := db.OpenEncrypted(cfg.DBPath, dbKey)
	if err != nil {
		ln.Close()
		log.Fatalf("failed to open encrypted sqlite (%s): %v", cfg.DBPath, err)
	}
	defer store.Close()

	// Ensure clean encrypted flush on SIGINT/SIGTERM.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		_ = store.Close()
		os.Exit(0)
	}()

	webSub, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		ln.Close()
		log.Fatalf("failed to load embedded web assets: %v", err)
	}

	sessions := his.NewSessionStore(cfg.HISBaseURL)
	srv, err := handler.NewServer(store, sessions, webSub, cfg)
	if err != nil {
		ln.Close()
		log.Fatalf("failed to initialize server: %v", err)
	}

	log.Printf("ระบบฝากนอนพระภิกษุ (หอสงฆ์อาพาธ) พร้อมใช้งานที่:")
	log.Printf("  - เครื่องนี้: %s", localURL)
	for _, ip := range localLANIPs() {
		log.Printf("  - วง LAN : http://%s:%s", ip, cfg.Port)
	}
	log.Printf("ฐานข้อมูล SQLite: %s | HIS Proxy: %s", cfg.DBPath, cfg.HISBaseURL)

	if !*noWindow {
		go func() {
			time.Sleep(250 * time.Millisecond)
			openDesktopWindow(localURL)
		}()
	}

	if err := http.Serve(ln, srv.Routes()); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func isServerAlive(checkURL string) bool {
	client := &http.Client{Timeout: 1200 * time.Millisecond}
	resp, err := client.Get(checkURL)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func openDesktopWindow(targetURL string) {
	if runtime.GOOS != "windows" {
		return
	}

	profileDir := filepath.Join(os.TempDir(), "monk-stay-edge-app")
	if edgePath := findEdgeExecutable(); edgePath != "" {
		cmd := exec.Command(
			edgePath,
			"--app="+targetURL,
			"--window-size=1320,860",
			"--user-data-dir="+profileDir,
			"--no-first-run",
			"--no-default-browser-check",
		)
		if err := cmd.Start(); err == nil {
			return
		}
	}

	if chromePath := findChromeExecutable(); chromePath != "" {
		cmd := exec.Command(
			chromePath,
			"--app="+targetURL,
			"--window-size=1320,860",
			"--user-data-dir="+filepath.Join(os.TempDir(), "monk-stay-chrome-app"),
		)
		if err := cmd.Start(); err == nil {
			return
		}
	}

	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL).Start()
}

func findEdgeExecutable() string {
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("LocalAppData"), "Microsoft", "Edge", "Application", "msedge.exe"),
	}
	for _, p := range candidates {
		if p != "" {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	if p, err := exec.LookPath("msedge.exe"); err == nil {
		return p
	}
	return ""
}

func findChromeExecutable() string {
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
	}
	for _, p := range candidates {
		if p != "" {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	if p, err := exec.LookPath("chrome.exe"); err == nil {
		return p
	}
	return ""
}

func localLANIPs() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var ips []string
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() {
			continue
		}
		if v4 := ipNet.IP.To4(); v4 != nil {
			ips = append(ips, v4.String())
		}
	}
	return ips
}

func bytesTrimSpace(b []byte) []byte {
	start := 0
	for start < len(b) && (b[start] == ' ' || b[start] == '\t' || b[start] == '\r' || b[start] == '\n') {
		start++
	}
	end := len(b)
	for end > start && (b[end-1] == ' ' || b[end-1] == '\t' || b[end-1] == '\r' || b[end-1] == '\n') {
		end--
	}
	return b[start:end]
}
