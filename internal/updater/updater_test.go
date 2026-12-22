package updater

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareSemver(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"v1.0.1", "v1.0.2", -1},
		{"v1.0.2", "v1.0.2", 0},
		{"v1.1.0", "v1.0.9", 1},
		{"1.0.0", "v1.0.1", -1},
		{"v2.0.0-rc1", "v1.9.9", 1},
		{"v1.0.2", "v1.0.10", -1},
	}

	for _, tc := range tests {
		got := CompareSemver(tc.a, tc.b)
		if got != tc.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestExtractExeFromZip_OnlyExtractsExe(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	addEntry := func(name, content string) {
		t.Helper()
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}

	addEntry("Motel_x64/monk_stay.db.enc", "SHOULD_NOT_BE_EXTRACTED")
	addEntry("Motel_x64/monk-stay.exe", "FAKE_NEW_BINARY_PAYLOAD")
	addEntry("Motel_x64/Backup/old.enc", "SHOULD_NOT_BE_EXTRACTED")
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}

	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "monk_stay.db.enc")
	if err := os.WriteFile(dbPath, []byte("EXISTING_DB"), 0644); err != nil {
		t.Fatalf("write existing db: %v", err)
	}

	destExe := filepath.Join(tmpDir, "monk-stay.new.exe")
	if err := ExtractExeFromZip(buf.Bytes(), destExe); err != nil {
		t.Fatalf("ExtractExeFromZip failed: %v", err)
	}

	gotExe, err := os.ReadFile(destExe)
	if err != nil {
		t.Fatalf("read extracted exe: %v", err)
	}
	if string(gotExe) != "FAKE_NEW_BINARY_PAYLOAD" {
		t.Fatalf("unexpected exe payload: %q", string(gotExe))
	}

	gotDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read existing db: %v", err)
	}
	if string(gotDB) != "EXISTING_DB" {
		t.Fatalf("existing database was modified: %q", string(gotDB))
	}
}

func TestExtractExeFromZip_MissingExe(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("Motel_x64/readme.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("hello"))
	_ = zw.Close()

	destExe := filepath.Join(t.TempDir(), "monk-stay.new.exe")
	if err := ExtractExeFromZip(buf.Bytes(), destExe); err == nil {
		t.Fatal("expected error when monk-stay.exe is missing from zip")
	}
}
