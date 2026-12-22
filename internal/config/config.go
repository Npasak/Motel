package config

import (
	"os"
	"strings"
)

// Config holds runtime settings for the local LAN server.
type Config struct {
	AppVersion     string
	Port           string
	DBPath         string
	HISBaseURL     string
	BackupDir      string
	BackupUser     string
	BackupPass     string
	DefaultSyncURL string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() Config {
	return Config{
		Port:           envOr("MOTEL_PORT", "8080"),
		DBPath:         envOr("MOTEL_DB_PATH", "monk_stay.db.enc"),
		HISBaseURL:     strings.TrimRight(envOr("MOTEL_HIS_BASE_URL", "https://lc-nurse.kku.ac.th/daily-pt"), "/"),
		BackupDir:      envOr("MOTEL_BACKUP_DIR", "Backup"),
		BackupUser:     envOr("MOTEL_BACKUP_USER", "Therunrock"),
		BackupPass:     envOr("MOTEL_BACKUP_PASS", "54155415"),
		DefaultSyncURL: envOr("MOTEL_SYNC_URL", "https://script.google.com/macros/s/AKfycbxCWaRLAAdMetjCyc3Yy40tutWfNGbA5PSqKp2-40wLdwUKlUSWBTXjUhIrf6tE4c2vFA/exec"),
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
