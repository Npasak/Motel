package db

import (
	"os"
	"path/filepath"
	"testing"

	"motel/internal/crypto"
)

func TestRestoreInsertAndReplaceWithEncryption(t *testing.T) {
	tmp := t.TempDir()
	key := crypto.DeriveKey("Therunrock", "54155415")
	srcEnc := filepath.Join(tmp, "source.enc")
	dstEnc := filepath.Join(tmp, "target.db.enc")

	src, err := Open(filepath.Join(tmp, "source_raw.db"))
	if err != nil {
		t.Fatalf("open src: %v", err)
	}
	_, err = src.CreateStay(
		Patient{HN: "BK001", TitlePrefix: "พระ", FullName: "สมชาย วัดป่า"},
		Stay{CheckinDate: "2026-12-01", PatientType: "พระภิกษุ (OPD รอนัด)", StayReason: "รอตรวจตามนัด"},
	)
	if err != nil {
		t.Fatalf("src CreateStay 1: %v", err)
	}
	_, err = src.CreateStay(
		Patient{HN: "BK002", TitlePrefix: "สามเณร", FullName: "ต้น กล้า"},
		Stay{CheckinDate: "2026-12-02", PatientType: "สามเณร", StayReason: "รอรับยา / ให้ยา"},
	)
	if err != nil {
		t.Fatalf("src CreateStay 2: %v", err)
	}
	if err := src.BackupEncryptedTo(srcEnc, key); err != nil {
		t.Fatalf("BackupEncryptedTo: %v", err)
	}
	src.Close()

	// Verify backup file is encrypted and rejects wrong key.
	rawEnc, err := os.ReadFile(srcEnc)
	if err != nil || !crypto.IsEncrypted(rawEnc) {
		t.Fatalf("expected encrypted backup header MONKENC1")
	}
	if _, err := crypto.DecryptBytes(rawEnc, crypto.DeriveKey("wrong", "pass")); err == nil {
		t.Fatalf("expected decryption with wrong key to fail")
	}

	dst, err := OpenEncrypted(dstEnc, key)
	if err != nil {
		t.Fatalf("OpenEncrypted dst: %v", err)
	}
	defer dst.Close()

	// Seed 1 existing record in target before Insert restore.
	_, err = dst.CreateStay(
		Patient{HN: "EX001", TitlePrefix: "พระ", FullName: "เดิม อยู่แล้ว"},
		Stay{CheckinDate: "2026-12-05", PatientType: "พระภิกษุ (OPD รอนัด)", StayReason: "รอตรวจตามนัด"},
	)
	if err != nil {
		t.Fatalf("dst CreateStay: %v", err)
	}

	// Insert mode: keeps EX001 and adds BK001, BK002 (total 3).
	resIns, err := dst.RestoreFromFile(srcEnc, "insert", key)
	if err != nil {
		t.Fatalf("RestoreFromFile insert: %v", err)
	}
	if resIns.PatientsAdded != 2 || resIns.StaysAdded != 2 {
		t.Fatalf("insert result = %+v, want 2 patients & 2 stays", resIns)
	}
	allAfterIns, _ := dst.ListStays(StayFilter{Status: "ALL"})
	if len(allAfterIns) != 3 {
		t.Fatalf("expected 3 stays after insert, got %d", len(allAfterIns))
	}

	// Replace mode: wipes EX001 and leaves only BK001, BK002 (total 2).
	resRep, err := dst.RestoreFromFile(srcEnc, "replace", key)
	if err != nil {
		t.Fatalf("RestoreFromFile replace: %v", err)
	}
	if resRep.PatientsAdded != 2 || resRep.StaysAdded != 2 {
		t.Fatalf("replace result = %+v, want 2 patients & 2 stays", resRep)
	}
	allAfterRep, _ := dst.ListStays(StayFilter{Status: "ALL"})
	if len(allAfterRep) != 2 {
		t.Fatalf("expected 2 stays after replace, got %d", len(allAfterRep))
	}
}
