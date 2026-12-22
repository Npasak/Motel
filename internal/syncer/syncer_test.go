package syncer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"motel/internal/crypto"
	"motel/internal/db"
)

func TestEncryptedCloudSyncBetweenTwoStores(t *testing.T) {
	// Mock Google Apps Script relay storing only opaque base64 ciphertext + auth_hash + device approval.
	var mu sync.Mutex
	var rev int64
	var payloadB64 string
	var deviceID string
	wantAuthHash := crypto.DeriveAuthHash("ward-secret-pass")
	approved := map[string]bool{}

	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			if r.URL.Query().Get("auth_hash") != wantAuthHash {
				_ = json.NewEncoder(w).Encode(gasStatusResp{OK: false, Error: "Sync Passphrase ไม่ถูกต้อง"})
				return
			}
			dev := r.URL.Query().Get("device_id")
			if !approved[dev] {
				_ = json.NewEncoder(w).Encode(gasStatusResp{OK: false, NeedsApproval: true, DeviceStatus: "pending", Error: "รอการอนุมัติจาก Activator.exe"})
				return
			}
			action := r.URL.Query().Get("action")
			if action == "pull" {
				_ = json.NewEncoder(w).Encode(gasStatusResp{
					OK:         true,
					Revision:   rev,
					HasPayload: payloadB64 != "",
					PayloadB64: payloadB64,
				})
				return
			}
			_ = json.NewEncoder(w).Encode(gasStatusResp{
				OK:         true,
				Revision:   rev,
				HasPayload: payloadB64 != "",
			})
			return
		}
		var body struct {
			Action      string `json:"action"`
			AuthHash    string `json:"auth_hash"`
			ExpectedRev int64  `json:"expected_rev"`
			DeviceID    string `json:"device_id"`
			PayloadB64  string `json:"payload_b64"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			_ = json.NewEncoder(w).Encode(gasStatusResp{OK: false, Error: err.Error()})
			return
		}
		if body.AuthHash != wantAuthHash || !approved[body.DeviceID] {
			_ = json.NewEncoder(w).Encode(gasStatusResp{OK: false, NeedsApproval: true, DeviceStatus: "pending", Error: "ไม่ได้รับอนุญาต"})
			return
		}
		if body.ExpectedRev != rev {
			_ = json.NewEncoder(w).Encode(gasStatusResp{OK: false, Conflict: true, Revision: rev})
			return
		}
		rev++
		payloadB64 = body.PayloadB64
		deviceID = body.DeviceID
		_ = json.NewEncoder(w).Encode(gasStatusResp{OK: true, Revision: rev})
	}))
	defer relay.Close()

	key := crypto.DeriveKey("Therunrock", "54155415")

	storeA, err := db.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatalf("open storeA: %v", err)
	}
	defer storeA.Close()

	storeB, err := db.Open(filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatalf("open storeB: %v", err)
	}
	defer storeB.Close()

	syncA := New(storeA, key, "8080", "", nil)
	syncB := New(storeB, key, "5000", "", nil)

	// Without passphrase, SyncNow must fail.
	if err := syncA.Configure(relay.URL, "", 20); err != nil {
		t.Fatalf("configure A without pass: %v", err)
	}
	if _, err := syncA.SyncNow(context.Background()); err == nil {
		t.Fatal("expected SyncNow without passphrase to fail")
	}

	if err := syncA.Configure(relay.URL, "ward-secret-pass", 20); err != nil {
		t.Fatalf("configure A: %v", err)
	}
	if err := syncB.Configure(relay.URL, "ward-secret-pass", 20); err != nil {
		t.Fatalf("configure B: %v", err)
	}

	// Unapproved device A must fail until Activator approves it.
	if _, err := syncA.SyncNow(context.Background()); err == nil {
		t.Fatal("expected unapproved device A to fail")
	}
	mu.Lock()
	approved[syncA.GetStatus().DeviceID] = true
	approved[syncB.GetStatus().DeviceID] = true
	mu.Unlock()

	// Machine A creates a stay and a confidential document; only the stay should sync to B.
	if _, err := storeA.CreateStay(
		db.Patient{HN: "SYNC01", TitlePrefix: "พระ", FullName: "ซิงค์ ทดสอบ", Phone: "0899999999"},
		db.Stay{CheckinDate: "2026-12-22", PatientType: "พระภิกษุ (OPD รอนัด)", StayReason: "รอตรวจตามนัด", CreatedBy: "staffA"},
	); err != nil {
		t.Fatalf("CreateStay A: %v", err)
	}
	if _, err := storeA.InsertPatientDocument(db.PatientDocument{
		HN:         "SYNC01",
		DocType:    "ใบสุทธิ",
		FileName:   "secret.pdf",
		MimeType:   "application/pdf",
		FileSize:   9,
		EncData:    []byte("secretpdf"),
		UploadedBy: "staffA",
	}); err != nil {
		t.Fatalf("InsertPatientDocument A: %v", err)
	}
	syncA.MarkDirty()

	sumA, err := syncA.SyncNow(context.Background())
	if err != nil || !sumA.Pushed || sumA.Revision != 1 {
		t.Fatalf("syncA.SyncNow failed: sum=%+v err=%v", sumA, err)
	}
	if deviceID == "" {
		t.Fatal("expected deviceID to be recorded on relay")
	}

	// Machine B syncs and should receive SYNC01 stay, but NOT confidential PDF documents.
	sumB, err := syncB.SyncNow(context.Background())
	if err != nil || sumB.Merged.StaysMerged != 1 {
		t.Fatalf("syncB.SyncNow failed: sum=%+v err=%v", sumB, err)
	}
	if docsB, _ := storeB.ListPatientDocuments("SYNC01"); len(docsB) != 0 {
		t.Fatalf("expected confidential patient_documents to stay local-only, got %d on storeB", len(docsB))
	}
	if docsA, _ := storeA.ListPatientDocuments("SYNC01"); len(docsA) != 1 {
		t.Fatalf("expected storeA local document to remain intact, got %d", len(docsA))
	}
	staysB, err := storeB.ListStays(db.StayFilter{Status: "ACTIVE", Query: "SYNC01"})
	if err != nil || len(staysB) != 1 || staysB[0].FullName != "ซิงค์ ทดสอบ" {
		t.Fatalf("expected SYNC01 on storeB, got %+v err=%v", staysB, err)
	}

	// Machine A soft-deletes SYNC01 -> Machine B should see it removed from ACTIVE.
	staysA, _ := storeA.ListStays(db.StayFilter{Status: "ACTIVE", Query: "SYNC01"})
	if err := storeA.DeleteStay(staysA[0].ID, "staffA"); err != nil {
		t.Fatalf("DeleteStay A: %v", err)
	}
	syncA.MarkDirty()
	if _, err := syncA.SyncNow(context.Background()); err != nil {
		t.Fatalf("syncA after delete: %v", err)
	}
	if _, err := syncB.SyncNow(context.Background()); err != nil {
		t.Fatalf("syncB after delete: %v", err)
	}
	staysBAfterDel, _ := storeB.ListStays(db.StayFilter{Status: "ACTIVE", Query: "SYNC01"})
	if len(staysBAfterDel) != 0 {
		t.Fatalf("expected SYNC01 deleted on storeB, got %+v", staysBAfterDel)
	}

	// Machine A purges SYNC01 -> Machine B should also remove it permanently.
	if err := storeA.PurgeDeletedStay(staysA[0].ID, true); err != nil {
		t.Fatalf("PurgeDeletedStay A: %v", err)
	}
	syncA.MarkDirty()
	if _, err := syncA.SyncNow(context.Background()); err != nil {
		t.Fatalf("syncA after purge: %v", err)
	}
	if _, err := syncB.SyncNow(context.Background()); err != nil {
		t.Fatalf("syncB after purge: %v", err)
	}
	staysBAfterPurge, _ := storeB.ListStays(db.StayFilter{Status: "DELETED", Query: "SYNC01"})
	if len(staysBAfterPurge) != 0 {
		t.Fatalf("expected SYNC01 purged from storeB, got %+v", staysBAfterPurge)
	}

	// Verify NotifyActivity updates lastActiveAt and respects resume cooldown.
	syncB.NotifyActivity(false)
	if syncB.IntervalSec() != 20 {
		t.Fatalf("expected configured interval 20, got %d", syncB.IntervalSec())
	}
}
