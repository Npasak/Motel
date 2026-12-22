package syncer

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"motel/internal/crypto"
	"motel/internal/db"
)

const (
	SettingSyncURL         = "sync_url"
	SettingSyncPassphrase  = "sync_passphrase"
	SettingSyncInterval    = "sync_interval_sec"
	SettingSyncLastRev     = "sync_last_rev"
	SettingSyncDeviceID    = "sync_device_id"
	SettingSyncDirty       = "sync_dirty"
	SettingSyncInitialized = "sync_initialized"
)

// Status describes the current Cloud Sync & LAN Auto-Check state.
type Status struct {
	Enabled        bool     `json:"enabled"`
	HasPassphrase  bool     `json:"has_passphrase"`
	ApprovalStatus string   `json:"approval_status"`
	SyncURL        string   `json:"sync_url"`
	IntervalSec    int      `json:"interval_sec"`
	DeviceID       string   `json:"device_id"`
	LastRev        int64    `json:"last_rev"`
	LastSyncAt     string   `json:"last_sync_at"`
	LastResult     string   `json:"last_result"`
	LastError      string   `json:"last_error"`
	LANURLs        []string `json:"lan_urls"`
}

// SyncSummary reports the outcome of a single sync cycle.
type SyncSummary struct {
	Revision int64          `json:"revision"`
	Merged   db.MergeResult `json:"merged"`
	Pushed   bool           `json:"pushed"`
}

// Syncer handles outbound HTTPS encrypted sync via Google Apps Script.
type Syncer struct {
	store          *db.Store
	key            []byte
	port           string
	onRemoteMerged func()
	httpClient     *http.Client

	syncMu            sync.Mutex
	stateMu           sync.RWMutex
	deviceID          string
	hostName          string
	approvalStatus    string
	lastSyncAt        string
	lastResult        string
	lastError         string
	lastActiveAt      time.Time
	lastSyncAttemptAt time.Time
	pushCh            chan struct{}
	resumeCh          chan struct{}
}

// New creates a Syncer bound to store and encryption key.
func New(store *db.Store, key []byte, port, defaultSyncURL string, onRemoteMerged func()) *Syncer {
	devID := strings.TrimSpace(store.GetSetting(SettingSyncDeviceID))
	if devID == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "pc"
		}
		var b [3]byte
		_, _ = rand.Read(b[:])
		devID = fmt.Sprintf("%s-%s", host, hex.EncodeToString(b[:]))
		_ = store.SetSetting(SettingSyncDeviceID, devID)
	}
	if strings.TrimSpace(defaultSyncURL) != "" && store.GetSetting(SettingSyncInitialized) == "" {
		if strings.TrimSpace(store.GetSetting(SettingSyncURL)) == "" {
			_ = store.SetSetting(SettingSyncURL, strings.TrimSpace(defaultSyncURL))
		}
		_ = store.SetSetting(SettingSyncInitialized, "1")
	}
	host, _ := os.Hostname()
	return &Syncer{
		store:          store,
		key:            key,
		port:           port,
		onRemoteMerged: onRemoteMerged,
		httpClient:     &http.Client{Timeout: 25 * time.Second},
		deviceID:       devID,
		hostName:       host,
		lastActiveAt:   time.Now(),
		pushCh:         make(chan struct{}, 1),
		resumeCh:       make(chan struct{}, 1),
	}
}

// NotifyActivity records active user interaction inside the monk-stay window.
// When resume is true (login or window focus), it triggers an immediate sync if >= 15s since last attempt.
func (s *Syncer) NotifyActivity(resume bool) {
	s.stateMu.Lock()
	s.lastActiveAt = time.Now()
	sinceLast := time.Since(s.lastSyncAttemptAt)
	s.stateMu.Unlock()

	if resume && sinceLast >= 15*time.Second && strings.TrimSpace(s.store.GetSetting(SettingSyncURL)) != "" {
		select {
		case s.resumeCh <- struct{}{}:
		default:
		}
	}
}

// Start runs background periodic sync and debounced push-on-write until ctx is canceled.
func (s *Syncer) Start(ctx context.Context) {
	go func() {
		var debounce *time.Timer
		var debounceC <-chan time.Time

		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()

		var lastTick time.Time
		if strings.TrimSpace(s.store.GetSetting(SettingSyncURL)) != "" && s.IntervalSec() > 0 {
			time.Sleep(2 * time.Second)
			_, _ = s.SyncNow(ctx)
			lastTick = time.Now()
		}
		for {
			select {
			case <-ctx.Done():
				if debounce != nil {
					debounce.Stop()
				}
				return
			case <-s.pushCh:
				if debounce != nil {
					debounce.Stop()
				}
				debounce = time.NewTimer(2 * time.Second)
				debounceC = debounce.C
			case <-debounceC:
				debounceC = nil
				if strings.TrimSpace(s.store.GetSetting(SettingSyncURL)) != "" {
					_, _ = s.SyncNow(ctx)
					lastTick = time.Now()
				}
			case <-s.resumeCh:
				if strings.TrimSpace(s.store.GetSetting(SettingSyncURL)) != "" {
					_, _ = s.SyncNow(ctx)
					lastTick = time.Now()
				}
			case <-ticker.C:
				urlStr := strings.TrimSpace(s.store.GetSetting(SettingSyncURL))
				if urlStr == "" {
					continue
				}
				interval := s.IntervalSec()
				if interval <= 0 {
					continue
				}
				s.stateMu.RLock()
				activeRecently := time.Since(s.lastActiveAt) <= 2*time.Minute
				s.stateMu.RUnlock()
				if !activeRecently {
					continue
				}
				if time.Since(lastTick) >= time.Duration(interval)*time.Second {
					_, _ = s.SyncNow(ctx)
					lastTick = time.Now()
				}
			}
		}
	}()
}

// MarkDirty flags local changes to be pushed on the next sync cycle.
func (s *Syncer) MarkDirty() {
	if strings.TrimSpace(s.store.GetSetting(SettingSyncURL)) == "" {
		return
	}
	_ = s.store.SetSetting(SettingSyncDirty, "1")
	select {
	case s.pushCh <- struct{}{}:
	default:
	}
}

// IntervalSec returns the Smart Sync active-mode interval in seconds (default 30s while active; 0 = push-only).
func (s *Syncer) IntervalSec() int {
	raw := strings.TrimSpace(s.store.GetSetting(SettingSyncInterval))
	if raw == "" {
		return 30
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 30
	}
	if v > 0 && v < 10 {
		return 10
	}
	return v
}

// Configure updates sync_url, sync_passphrase, and interval_sec settings.
func (s *Syncer) Configure(syncURL, syncPassphrase string, intervalSec int) error {
	syncURL = strings.TrimSpace(syncURL)
	if syncURL != "" && !strings.HasPrefix(syncURL, "https://") && !strings.HasPrefix(syncURL, "http://") {
		return fmt.Errorf("URL ต้องขึ้นต้นด้วย https://")
	}
	if intervalSec < 0 {
		intervalSec = 0
	}
	if intervalSec > 0 && intervalSec < 10 {
		intervalSec = 10
	}
	oldURL := strings.TrimSpace(s.store.GetSetting(SettingSyncURL))
	if err := s.store.SetSetting(SettingSyncURL, syncURL); err != nil {
		return err
	}
	if trimmedPass := strings.TrimSpace(syncPassphrase); trimmedPass != "" {
		if err := s.store.SetSetting(SettingSyncPassphrase, trimmedPass); err != nil {
			return err
		}
	}
	if err := s.store.SetSetting(SettingSyncInterval, strconv.Itoa(intervalSec)); err != nil {
		return err
	}
	_ = s.store.SetSetting(SettingSyncInitialized, "1")
	if syncURL != "" && syncURL != oldURL {
		_ = s.store.SetSetting(SettingSyncLastRev, "0")
		_ = s.store.SetSetting(SettingSyncDirty, "1")
	}
	return nil
}

// GetStatus returns the current sync status and detected LAN URLs.
func (s *Syncer) GetStatus() Status {
	s.stateMu.RLock()
	lastAt := s.lastSyncAt
	lastRes := s.lastResult
	lastErr := s.lastError
	appr := s.approvalStatus
	s.stateMu.RUnlock()

	urlStr := strings.TrimSpace(s.store.GetSetting(SettingSyncURL))
	hasPass := strings.TrimSpace(s.store.GetSetting(SettingSyncPassphrase)) != ""
	rev, _ := strconv.ParseInt(strings.TrimSpace(s.store.GetSetting(SettingSyncLastRev)), 10, 64)

	return Status{
		Enabled:        urlStr != "" && hasPass,
		HasPassphrase:  hasPass,
		ApprovalStatus: appr,
		SyncURL:        urlStr,
		IntervalSec:    s.IntervalSec(),
		DeviceID:       s.deviceID,
		LastRev:        rev,
		LastSyncAt:     lastAt,
		LastResult:     lastRes,
		LastError:      lastErr,
		LANURLs:        DetectLANURLs(s.port),
	}
}

type gasStatusResp struct {
	OK            bool   `json:"ok"`
	Revision      int64  `json:"revision"`
	HasPayload    bool   `json:"has_payload"`
	PayloadB64    string `json:"payload_b64"`
	Conflict      bool   `json:"conflict"`
	NeedsApproval bool   `json:"needs_approval"`
	DeviceStatus  string `json:"device_status"`
	Error         string `json:"error"`
}

func (s *Syncer) syncCreds() ([]byte, string, error) {
	pass := strings.TrimSpace(s.store.GetSetting(SettingSyncPassphrase))
	if pass == "" {
		return nil, "", fmt.Errorf("กรุณากรอก Sync Passphrase เพื่อเปิดใช้งานซิงค์ (ป้องกันการเข้าถึงโดยไม่ได้รับอนุญาต)")
	}
	return crypto.DeriveSyncKey(pass), crypto.DeriveAuthHash(pass), nil
}

// SyncNow executes a Pull + Merge + Push cycle against the configured Google Apps Script URL.
func (s *Syncer) SyncNow(ctx context.Context) (SyncSummary, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	var sum SyncSummary
	syncURL := strings.TrimSpace(s.store.GetSetting(SettingSyncURL))
	if syncURL == "" {
		return sum, fmt.Errorf("ยังไม่ได้ตั้งค่า URL สำหรับ Cloud Sync")
	}
	syncKey, authHash, err := s.syncCreds()
	if err != nil {
		return sum, err
	}

	s.stateMu.Lock()
	s.lastSyncAttemptAt = time.Now()
	s.stateMu.Unlock()

	recordErr := func(err error) (SyncSummary, error) {
		s.stateMu.Lock()
		s.lastSyncAt = time.Now().Format("15:04:05")
		s.lastError = err.Error()
		s.stateMu.Unlock()
		return sum, err
	}

	localRev, _ := strconv.ParseInt(strings.TrimSpace(s.store.GetSetting(SettingSyncLastRev)), 10, 64)
	dirty := strings.TrimSpace(s.store.GetSetting(SettingSyncDirty)) == "1"

	// 1. Check remote revision & device approval first (lightweight).
	st, err := s.fetchStatus(ctx, syncURL, authHash)
	if err != nil {
		return recordErr(err)
	}
	s.stateMu.Lock()
	s.approvalStatus = "approved"
	s.stateMu.Unlock()
	sum.Revision = st.Revision

	// 2. Pull & merge if remote has newer revision.
	if st.HasPayload && st.Revision > localRev {
		merged, newRev, err := s.pullAndMerge(ctx, syncURL, syncKey, authHash)
		if err != nil {
			return recordErr(err)
		}
		sum.Merged = merged
		localRev = newRev
		sum.Revision = newRev
		if merged.TotalChanges() > 0 && s.onRemoteMerged != nil {
			s.onRemoteMerged()
		}
	}

	// 3. Push if local is dirty or remote has no payload yet.
	if dirty || !st.HasPayload {
		newRev, pushedMerged, err := s.pushWithConflictRetry(ctx, syncURL, syncKey, authHash, localRev)
		if err != nil {
			return recordErr(err)
		}
		sum.Pushed = true
		sum.Revision = newRev
		if pushedMerged.TotalChanges() > 0 {
			sum.Merged.PatientsMerged += pushedMerged.PatientsMerged
			sum.Merged.StaysMerged += pushedMerged.StaysMerged
			sum.Merged.DocsMerged += pushedMerged.DocsMerged
			sum.Merged.OptionsMerged += pushedMerged.OptionsMerged
			sum.Merged.UsersMerged += pushedMerged.UsersMerged
			if s.onRemoteMerged != nil {
				s.onRemoteMerged()
			}
		}
	}

	s.stateMu.Lock()
	s.lastSyncAt = time.Now().Format("15:04:05")
	s.lastError = ""
	if sum.Pushed && sum.Merged.TotalChanges() > 0 {
		s.lastResult = fmt.Sprintf("รับเข้า %d รายการ และส่งขึ้น Cloud แล้ว (Rev %d)", sum.Merged.TotalChanges(), sum.Revision)
	} else if sum.Pushed {
		s.lastResult = fmt.Sprintf("ส่งข้อมูลเข้ารหัสขึ้น Cloud แล้ว (Rev %d)", sum.Revision)
	} else if sum.Merged.TotalChanges() > 0 {
		s.lastResult = fmt.Sprintf("รับข้อมูลใหม่ %d รายการ (Rev %d)", sum.Merged.TotalChanges(), sum.Revision)
	} else {
		s.lastResult = fmt.Sprintf("ข้อมูลตรงกันแล้ว (Rev %d)", sum.Revision)
	}
	s.stateMu.Unlock()

	return sum, nil
}

func (s *Syncer) buildQuery(syncURL, action, authHash string) string {
	sep := "?"
	if strings.Contains(syncURL, "?") {
		sep = "&"
	}
	q := url.Values{}
	q.Set("action", action)
	q.Set("auth_hash", authHash)
	q.Set("device_id", s.deviceID)
	q.Set("hostname", s.hostName)
	return syncURL + sep + q.Encode()
}

func (s *Syncer) fetchStatus(ctx context.Context, syncURL, authHash string) (gasStatusResp, error) {
	var out gasStatusResp
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.buildQuery(syncURL, "status", authHash), nil)
	if err != nil {
		return out, err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return out, fmt.Errorf("เชื่อมต่อ Cloud Sync ไม่ได้: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("Cloud Sync ตอบกลับสถานะ %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out); err != nil {
		return out, fmt.Errorf("อ่านสถานะ Cloud Sync ไม่สำเร็จ: %w", err)
	}
	if !out.OK {
		if out.NeedsApproval {
			s.stateMu.Lock()
			s.approvalStatus = out.DeviceStatus
			s.stateMu.Unlock()
		}
		return out, fmt.Errorf("%s", out.Error)
	}
	return out, nil
}

func (s *Syncer) pullAndMerge(ctx context.Context, syncURL string, syncKey []byte, authHash string) (db.MergeResult, int64, error) {
	var merged db.MergeResult
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.buildQuery(syncURL, "pull", authHash), nil)
	if err != nil {
		return merged, 0, err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return merged, 0, fmt.Errorf("ดึงข้อมูล Cloud Sync ไม่สำเร็จ: %w", err)
	}
	defer resp.Body.Close()

	var out gasStatusResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&out); err != nil {
		return merged, 0, fmt.Errorf("อ่านข้อมูลซิงค์ไม่สำเร็จ: %w", err)
	}
	if !out.OK {
		return merged, 0, fmt.Errorf("%s", out.Error)
	}
	if out.PayloadB64 != "" {
		encBytes, err := base64.StdEncoding.DecodeString(out.PayloadB64)
		if err != nil {
			return merged, 0, fmt.Errorf("ถอดรหัส base64 ไม่สำเร็จ: %w", err)
		}
		merged, err = s.store.MergeEncryptedSnapshot(encBytes, syncKey)
		if err != nil {
			return merged, 0, err
		}
	}
	_ = s.store.SetSetting(SettingSyncLastRev, strconv.FormatInt(out.Revision, 10))
	return merged, out.Revision, nil
}

func (s *Syncer) pushWithConflictRetry(ctx context.Context, syncURL string, syncKey []byte, authHash string, expectedRev int64) (int64, db.MergeResult, error) {
	var extraMerged db.MergeResult
	for attempt := 0; attempt < 2; attempt++ {
		encBytes, err := s.store.ExportEncryptedSnapshot(syncKey)
		if err != nil {
			return expectedRev, extraMerged, err
		}
		bodyMap := map[string]any{
			"action":       "push",
			"auth_hash":    authHash,
			"expected_rev": expectedRev,
			"device_id":    s.deviceID,
			"payload_b64":  base64.StdEncoding.EncodeToString(encBytes),
		}
		rawBody, _ := json.Marshal(bodyMap)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, syncURL, bytes.NewReader(rawBody))
		if err != nil {
			return expectedRev, extraMerged, err
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := s.httpClient.Do(req)
		if err != nil {
			return expectedRev, extraMerged, fmt.Errorf("ส่งข้อมูลขึ้น Cloud ไม่สำเร็จ: %w", err)
		}
		var out gasStatusResp
		decErr := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out)
		resp.Body.Close()
		if decErr != nil {
			return expectedRev, extraMerged, fmt.Errorf("อ่านผลลัพธ์ Cloud Sync ไม่สำเร็จ: %w", decErr)
		}
		if out.OK {
			_ = s.store.SetSetting(SettingSyncLastRev, strconv.FormatInt(out.Revision, 10))
			_ = s.store.SetSetting(SettingSyncDirty, "0")
			return out.Revision, extraMerged, nil
		}
		if out.NeedsApproval {
			s.stateMu.Lock()
			s.approvalStatus = out.DeviceStatus
			s.stateMu.Unlock()
		}
		if out.Conflict && attempt == 0 {
			m, newRev, err := s.pullAndMerge(ctx, syncURL, syncKey, authHash)
			if err != nil {
				return expectedRev, extraMerged, err
			}
			extraMerged = m
			expectedRev = newRev
			continue
		}
		return expectedRev, extraMerged, fmt.Errorf("ส่งข้อมูลขึ้น Cloud ไม่สำเร็จ: %s", out.Error)
	}
	return expectedRev, extraMerged, fmt.Errorf("เกิดการชนกันของข้อมูลระหว่างซิงค์ กรุณาลองอีกครั้ง")
}

// DetectLANURLs returns all non-loopback, non-link-local IPv4 URLs for this host.
func DetectLANURLs(port string) []string {
	if port == "" {
		port = "8080"
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var urls []string
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP == nil || ipNet.IP.IsLoopback() {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 == nil || ip4.IsLinkLocalUnicast() {
			continue
		}
		urls = append(urls, fmt.Sprintf("http://%s:%s", ip4.String(), port))
	}
	return urls
}
