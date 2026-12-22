package db

import (
	"path/filepath"
	"testing"
)

func TestStoreCRUDAndDashboard(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test_motel.db")
	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	// Seeded options should exist.
	types, err := store.ListOptions("patient_type")
	if err != nil || len(types) == 0 {
		t.Fatalf("expected seeded patient_type options, got len=%d err=%v", len(types), err)
	}

	// Create two stays: one overdue, one checking in today.
	id1, err := store.CreateStay(
		Patient{
			HN:          "DEMO01",
			TitlePrefix: "พระ",
			FullName:    "พระทดสอบ ใจดี",
			BirthDate:   "1983-11-02",
			Gender:      "MALE",
			IDCard:      "1409900123456",
			TempleName:  "วัดป่าแสงอรุณ",
			Tambon:      "พระลับ",
			Amphoe:      "เมืองขอนแก่น",
			Province:    "ขอนแก่น",
			Zipcode:     "40000",
			Phone:       "0812345678",
		},
		Stay{
			CheckinDate:         "2026-12-10",
			PlannedCheckoutDate: "2026-12-14",
			PatientType:         "พระภิกษุ (OPD รอนัด)",
			StayReason:          "รอตรวจตามนัด",
			BedNo:               "เตียง 1",
			CreatedBy:           "staff01",
		},
	)
	if err != nil {
		t.Fatalf("CreateStay 1 failed: %v", err)
	}

	loaded, err := store.GetStayByID(id1)
	if err != nil || loaded == nil || loaded.Zipcode != "40000" || loaded.IDCard != "1409900123456" {
		t.Fatalf("GetStayByID mismatch: %+v err=%v", loaded, err)
	}

	sugg, err := store.SuggestSavedAddresses("แสงอรุณ")
	if err != nil || len(sugg) == 0 || sugg[0].Province != "ขอนแก่น" {
		t.Fatalf("SuggestSavedAddresses failed: %+v err=%v", sugg, err)
	}

	id2, err := store.CreateStay(
		Patient{
			HN:       "AB1234",
			FullName: "สามเณรตัวอย่าง",
			Gender:   "MALE",
		},
		Stay{
			CheckinDate:         "2026-12-15",
			PlannedCheckoutDate: "2026-12-15",
			PatientType:         "สามเณร",
			StayReason:          "รอผล Lab / X-ray / MRI",
			CreatedBy:           "staff01",
		},
	)
	if err != nil {
		t.Fatalf("CreateStay 2 failed: %v", err)
	}

	sum, err := store.GetDashboardSummary("2026-12-15")
	if err != nil {
		t.Fatalf("GetDashboardSummary failed: %v", err)
	}
	if sum.ActiveCount != 2 {
		t.Errorf("ActiveCount = %d, want 2", sum.ActiveCount)
	}
	if sum.CheckinTodayCount != 1 {
		t.Errorf("CheckinTodayCount = %d, want 1", sum.CheckinTodayCount)
	}
	if sum.PlannedCheckoutTodayCount != 1 {
		t.Errorf("PlannedCheckoutTodayCount = %d, want 1", sum.PlannedCheckoutTodayCount)
	}
	if sum.OverdueCount != 1 {
		t.Errorf("OverdueCount = %d, want 1", sum.OverdueCount)
	}

	if err := store.CheckoutStay(id2, "2026-12-15", "staff01"); err != nil {
		t.Fatalf("CheckoutStay failed: %v", err)
	}
	sum2, err := store.GetDashboardSummary("2026-12-15")
	if err != nil {
		t.Fatalf("GetDashboardSummary after checkout failed: %v", err)
	}
	if sum2.ActiveCount != 1 {
		t.Errorf("ActiveCount after checkout = %d, want 1", sum2.ActiveCount)
	}

	// Soft-delete id1 and verify it disappears from normal lists and dashboard while preserving audit fields.
	if err := store.DeleteStay(id1, "staff02"); err != nil {
		t.Fatalf("DeleteStay failed: %v", err)
	}
	sum3, _ := store.GetDashboardSummary("2026-12-15")
	if sum3.ActiveCount != 0 {
		t.Errorf("ActiveCount after delete = %d, want 0", sum3.ActiveCount)
	}
	normalList, _ := store.ListStays(StayFilter{Status: "ALL"})
	if len(normalList) != 1 || normalList[0].ID != id2 {
		t.Errorf("expected only id2 in normal list after deleting id1, got %+v", normalList)
	}
	deletedList, _ := store.ListStays(StayFilter{Status: "DELETED"})
	if len(deletedList) != 1 || deletedList[0].DeletedBy != "staff02" || deletedList[0].DeletedAt == "" {
		t.Errorf("expected deleted audit metadata for id1, got %+v", deletedList)
	}

	// Test confidential patient document vault CRUD.
	docID, err := store.InsertPatientDocument(PatientDocument{
		HN:         "AB1234",
		DocType:    "ใบสุทธิ",
		FileName:   "sutti.pdf",
		MimeType:   "application/pdf",
		FileSize:   12,
		EncData:    []byte("encrypted-pdf"),
		Note:       "เอกสารทดลอง",
		UploadedBy: "staff01",
	})
	if err != nil {
		t.Fatalf("InsertPatientDocument failed: %v", err)
	}
	docs, err := store.ListPatientDocuments("AB1234")
	if err != nil || len(docs) != 1 || docs[0].DocType != "ใบสุทธิ" {
		t.Fatalf("ListPatientDocuments mismatch: %+v err=%v", docs, err)
	}
	gotDoc, err := store.GetPatientDocument(docID)
	if err != nil || gotDoc == nil || string(gotDoc.EncData) != "encrypted-pdf" {
		t.Fatalf("GetPatientDocument mismatch: %+v err=%v", gotDoc, err)
	}
	if err := store.DeletePatientDocument(docID); err != nil {
		t.Fatalf("DeletePatientDocument failed: %v", err)
	}

	// Test RBAC user management & local password verification.
	if err := store.UpsertUser("nurse01", "พยาบาล ก.", "super", "", true); err != nil {
		t.Fatalf("UpsertUser super failed: %v", err)
	}
	if err := store.UpsertUser("localadmin", "แอดมินสำรอง", "admin", "secret123", true); err != nil {
		t.Fatalf("UpsertUser localadmin failed: %v", err)
	}
	u, err := store.GetUser("localadmin")
	if err != nil || u == nil || !u.VerifyPassword("secret123") || u.VerifyPassword("wrong") {
		t.Fatalf("VerifyPassword failed for localadmin: %+v err=%v", u, err)
	}
	if err := store.UpdateUserRole("nurse01", "admin"); err != nil {
		t.Fatalf("UpdateUserRole failed: %v", err)
	}
	u2, _ := store.GetUser("nurse01")
	if u2 == nil || u2.Role != "admin" || RoleLevel(u2.Role) != 3 {
		t.Fatalf("expected nurse01 promoted to admin, got %+v", u2)
	}
	if err := store.SetUserActive("localadmin", false); err != nil {
		t.Fatalf("SetUserActive false failed: %v", err)
	}
	uBanned, _ := store.GetUser("localadmin")
	if uBanned == nil || uBanned.IsActive {
		t.Fatalf("expected localadmin to be banned, got %+v", uBanned)
	}
	if err := store.DeleteUser("nurse01"); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}

	// Test optimistic locking & duplicate active stay guard.
	id3, err := store.CreateStay(
		Patient{HN: "LOCK01", TitlePrefix: "พระ", FullName: "ทดสอบ ล็อก"},
		Stay{CheckinDate: "2026-12-20", PatientType: "พระภิกษุ (OPD รอนัด)", StayReason: "รอตรวจตามนัด"},
	)
	if err != nil {
		t.Fatalf("CreateStay LOCK01: %v", err)
	}
	// Duplicate active HN should be rejected.
	if _, err := store.CreateStay(
		Patient{HN: "LOCK01", TitlePrefix: "พระ", FullName: "ทดสอบ ล็อก"},
		Stay{CheckinDate: "2026-12-20", PatientType: "พระภิกษุ (OPD รอนัด)", StayReason: "รอตรวจตามนัด"},
	); err == nil {
		t.Fatalf("expected duplicate active stay for LOCK01 to fail")
	}
	// First update with version=1 succeeds and bumps version to 2.
	if err := store.UpdateStay(
		Patient{HN: "LOCK01", TitlePrefix: "พระ", FullName: "ทดสอบ ล็อก"},
		Stay{ID: id3, HN: "LOCK01", CheckinDate: "2026-12-20", PatientType: "พระภิกษุ (OPD รอนัด)", StayReason: "รอตรวจตามนัด", BedNo: "เตียง 5", Status: "ACTIVE", Version: 1},
	); err != nil {
		t.Fatalf("UpdateStay v1 failed: %v", err)
	}
	// Stale update with version=1 must fail.
	if err := store.UpdateStay(
		Patient{HN: "LOCK01", TitlePrefix: "พระ", FullName: "ทดสอบ ล็อก"},
		Stay{ID: id3, HN: "LOCK01", CheckinDate: "2026-12-20", PatientType: "พระภิกษุ (OPD รอนัด)", StayReason: "รอตรวจตามนัด", BedNo: "เตียง 6", Status: "ACTIVE", Version: 1},
	); err == nil {
		t.Fatalf("expected stale UpdateStay with version=1 to fail")
	}

	// Test One Search phone lookup by HN and multi-word name.
	pRes1, err := store.SearchPatientPhones("AB1234")
	if err != nil || len(pRes1) == 0 || pRes1[0].HN != "AB1234" {
		t.Fatalf("SearchPatientPhones by HN failed: %+v err=%v", pRes1, err)
	}
	pRes2, err := store.SearchPatientPhones("พระ ทดสอบ ล็อก")
	if err != nil || len(pRes2) == 0 || pRes2[0].HN != "LOCK01" {
		t.Fatalf("SearchPatientPhones by multi-word name failed: %+v err=%v", pRes2, err)
	}
}

func TestRestoreAndPurgeDeletedStay(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "purge_test.db"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	id, err := store.CreateStay(
		Patient{HN: "PURGE1", TitlePrefix: "พระ", FullName: "ข้อมูล ผิดพลาด", Phone: "0812345678"},
		Stay{CheckinDate: "2026-12-22", PatientType: "พระภิกษุ (OPD รอนัด)", StayReason: "รอตรวจตามนัด", CreatedBy: "staff01"},
	)
	if err != nil {
		t.Fatalf("CreateStay failed: %v", err)
	}
	if _, err := store.InsertPatientDocument(PatientDocument{
		HN:         "PURGE1",
		DocType:    "บัตรประชาชน",
		FileName:   "id.jpg",
		MimeType:   "image/jpeg",
		FileSize:   4,
		EncData:    []byte("data"),
		UploadedBy: "staff01",
	}); err != nil {
		t.Fatalf("InsertPatientDocument failed: %v", err)
	}

	// Purge before soft-delete must fail.
	if err := store.PurgeDeletedStay(id, false); err == nil {
		t.Fatal("expected PurgeDeletedStay on ACTIVE stay to fail")
	}

	// Soft-delete then restore.
	if err := store.DeleteStay(id, "staff01"); err != nil {
		t.Fatalf("DeleteStay failed: %v", err)
	}
	if err := store.RestoreDeletedStay(id, "admin01"); err != nil {
		t.Fatalf("RestoreDeletedStay failed: %v", err)
	}
	restored, err := store.GetStayByID(id)
	if err != nil || restored == nil || restored.Status != "ACTIVE" || restored.DeletedBy != "" {
		t.Fatalf("expected restored ACTIVE stay, got %+v err=%v", restored, err)
	}

	// Soft-delete again, then purge with wipePatient=true.
	if err := store.DeleteStay(id, "admin01"); err != nil {
		t.Fatalf("second DeleteStay failed: %v", err)
	}
	if err := store.PurgeDeletedStay(id, true); err != nil {
		t.Fatalf("PurgeDeletedStay(wipePatient=true) failed: %v", err)
	}
	if got, _ := store.GetStayByID(id); got != nil {
		t.Fatalf("expected purged stay to be nil, got %+v", got)
	}
	if docs, _ := store.ListPatientDocuments("PURGE1"); len(docs) != 0 {
		t.Fatalf("expected patient docs to be wiped, got %d", len(docs))
	}
	if phones, _ := store.SearchPatientPhones("PURGE1"); len(phones) != 0 {
		t.Fatalf("expected patient master record to be wiped, got %+v", phones)
	}
}
