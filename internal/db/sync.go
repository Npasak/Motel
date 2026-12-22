package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motel/internal/crypto"

	_ "modernc.org/sqlite"
)

// MergeResult summarizes changes applied from a remote encrypted snapshot.
type MergeResult struct {
	PatientsMerged int `json:"patients_merged"`
	StaysMerged    int `json:"stays_merged"`
	DocsMerged     int `json:"docs_merged"`
	OptionsMerged  int `json:"options_merged"`
	UsersMerged    int `json:"users_merged"`
}

// TotalChanges returns the total number of inserted or updated records.
func (m MergeResult) TotalChanges() int {
	return m.PatientsMerged + m.StaysMerged + m.DocsMerged + m.OptionsMerged + m.UsersMerged
}

// GetSetting reads a persistent key-value setting from app_settings.
func (s *Store) GetSetting(key string) string {
	var val string
	_ = s.sql.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&val)
	return val
}

// SetSetting writes a persistent key-value setting into app_settings.
func (s *Store) SetSetting(key, value string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if _, err := s.sql.Exec(`
		INSERT INTO app_settings (key, value, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
	`, key, value, nowISO()); err != nil {
		return err
	}
	_ = s.SyncEncrypted()
	return nil
}

// ExportEncryptedSnapshot creates an AES-256-GCM encrypted SQLite snapshot in memory
// for Cloud Sync, excluding confidential patient_documents (PDFs/scans stay local-only).
func (s *Store) ExportEncryptedSnapshot(key []byte) ([]byte, error) {
	snap := filepath.Join(os.TempDir(), fmt.Sprintf("monk_sync_exp_%d.db", time.Now().UnixNano()))
	defer os.Remove(snap)

	if _, err := s.sql.Exec(`VACUUM INTO ?`, snap); err != nil {
		return nil, err
	}
	// Strip confidential patient_documents from the Cloud Sync snapshot while keeping local DB intact.
	if tmpDB, err := sql.Open("sqlite", snap); err == nil {
		_, _ = tmpDB.Exec(`DELETE FROM patient_documents`)
		_, _ = tmpDB.Exec(`VACUUM`)
		_ = tmpDB.Close()
	}
	plain, err := os.ReadFile(snap)
	if err != nil {
		return nil, err
	}
	return crypto.EncryptBytes(plain, key)
}

// MergeEncryptedSnapshot decrypts a remote snapshot using key and performs a
// Last-Write-Wins merge by updated_at / version without duplicating stays.
func (s *Store) MergeEncryptedSnapshot(encBytes []byte, key []byte) (MergeResult, error) {
	var res MergeResult
	if len(encBytes) == 0 {
		return res, nil
	}
	plain, err := crypto.DecryptBytes(encBytes, key)
	if err != nil {
		return res, fmt.Errorf("ถอดรหัสข้อมูลซิงค์ไม่สำเร็จ (รหัสลับไม่ตรงกัน): %w", err)
	}

	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("monk_sync_imp_%d.db", time.Now().UnixNano()))
	defer os.Remove(tmp)
	if err := os.WriteFile(tmp, plain, 0600); err != nil {
		return res, err
	}

	srcDB, err := sql.Open("sqlite", tmp)
	if err != nil {
		return res, err
	}
	defer srcDB.Close()

	var tblCount int
	if err := srcDB.QueryRow(`
		SELECT COUNT(*) FROM sqlite_master
		WHERE type = 'table' AND name IN ('patients', 'stays')
	`).Scan(&tblCount); err != nil || tblCount < 2 {
		return res, fmt.Errorf("ไฟล์ซิงค์ไม่ใช่ฐานข้อมูลที่ถูกต้อง")
	}

	patients, err := readSourcePatients(srcDB)
	if err != nil {
		return res, err
	}
	stays, err := readSourceStays(srcDB)
	if err != nil {
		return res, err
	}
	options, _ := readSourceOptions(srcDB)
	docs, _ := readSourceDocuments(srcDB)
	users, _ := readSourceUsers(srcDB)
	tombstones := readSourceTombstones(srcDB)

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.sql.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	for _, opt := range options {
		r, err := tx.Exec(`
			INSERT OR IGNORE INTO master_options (category, label, sort_order)
			VALUES (?, ?, ?)
		`, opt.Category, opt.Label, opt.SortOrder)
		if err == nil {
			if n, _ := r.RowsAffected(); n > 0 {
				res.OptionsMerged++
			}
		}
	}

	for _, p := range patients {
		normalizePatient(&p)
		var localUpdated string
		err := tx.QueryRow(`SELECT updated_at FROM patients WHERE hn = ?`, p.HN).Scan(&localUpdated)
		if err == sql.ErrNoRows {
			if _, err := tx.Exec(`
				INSERT INTO patients (
					hn, title_prefix, full_name, birth_date, gender, id_card, photo_data,
					temple_name, tambon, amphoe, province, zipcode, address, phone, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, p.HN, p.TitlePrefix, p.FullName, p.BirthDate, p.Gender, p.IDCard, p.PhotoData,
				p.TempleName, p.Tambon, p.Amphoe, p.Province, p.Zipcode, p.Address, p.Phone, p.UpdatedAt); err != nil {
				return res, err
			}
			res.PatientsMerged++
		} else if err == nil && p.UpdatedAt > localUpdated {
			if _, err := tx.Exec(`
				UPDATE patients SET
					title_prefix=?, full_name=?, birth_date=?, gender=?, id_card=?, photo_data=?,
					temple_name=?, tambon=?, amphoe=?, province=?, zipcode=?, address=?, phone=?, updated_at=?
				WHERE hn=?
			`, p.TitlePrefix, p.FullName, p.BirthDate, p.Gender, p.IDCard, p.PhotoData,
				p.TempleName, p.Tambon, p.Amphoe, p.Province, p.Zipcode, p.Address, p.Phone, p.UpdatedAt, p.HN); err != nil {
				return res, err
			}
			res.PatientsMerged++
		}
	}

	for _, st := range stays {
		var localID int64
		var localUpdated string
		var localVer int
		err := tx.QueryRow(`
			SELECT id, updated_at, COALESCE(version, 1) FROM stays
			WHERE hn = ? AND checkin_date = ? AND (created_at = ? OR (patient_type = ? AND stay_reason = ?))
			ORDER BY id ASC LIMIT 1
		`, st.HN, st.CheckinDate, st.CreatedAt, st.PatientType, st.StayReason).Scan(&localID, &localUpdated, &localVer)

		if err == sql.ErrNoRows {
			ver := st.Version
			if ver <= 0 {
				ver = 1
			}
			if _, err := tx.Exec(`
				INSERT INTO stays (
					hn, checkin_date, planned_checkout_date, actual_checkout_date,
					patient_type, stay_reason, stay_detail, bed_no, status, version,
					created_by, updated_by, deleted_at, deleted_by, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, st.HN, st.CheckinDate, st.PlannedCheckoutDate, st.ActualCheckoutDate,
				st.PatientType, st.StayReason, st.StayDetail, st.BedNo, st.Status, ver,
				st.CreatedBy, st.UpdatedBy, st.DeletedAt, st.DeletedBy, st.CreatedAt, st.UpdatedAt); err != nil {
				return res, err
			}
			res.StaysMerged++
		} else if err == nil && (st.UpdatedAt > localUpdated || (st.UpdatedAt == localUpdated && st.Version > localVer)) {
			ver := st.Version
			if ver <= localVer {
				ver = localVer + 1
			}
			if _, err := tx.Exec(`
				UPDATE stays SET
					planned_checkout_date=?, actual_checkout_date=?, patient_type=?, stay_reason=?,
					stay_detail=?, bed_no=?, status=?, version=?, updated_by=?, deleted_at=?, deleted_by=?, updated_at=?
				WHERE id=?
			`, st.PlannedCheckoutDate, st.ActualCheckoutDate, st.PatientType, st.StayReason,
				st.StayDetail, st.BedNo, st.Status, ver, st.UpdatedBy, st.DeletedAt, st.DeletedBy, st.UpdatedAt, localID); err != nil {
				return res, err
			}
			res.StaysMerged++
		}
	}

	for _, d := range docs {
		var exists int
		_ = tx.QueryRow(`
			SELECT COUNT(*) FROM patient_documents
			WHERE hn = ? AND doc_type = ? AND file_name = ? AND file_size = ?
		`, d.HN, d.DocType, d.FileName, d.FileSize).Scan(&exists)
		if exists == 0 {
			if _, err := tx.Exec(`
				INSERT INTO patient_documents (hn, doc_type, file_name, mime_type, file_size, enc_data, note, uploaded_by, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, d.HN, d.DocType, d.FileName, d.MimeType, d.FileSize, d.EncData, d.Note, d.UploadedBy, d.CreatedAt); err != nil {
				return res, err
			}
			res.DocsMerged++
		}
	}

	for _, u := range users {
		u.Username = strings.TrimSpace(u.Username)
		if u.Username == "" {
			continue
		}
		var localUpdated string
		err := tx.QueryRow(`SELECT updated_at FROM users WHERE username = ?`, u.Username).Scan(&localUpdated)
		if err == sql.ErrNoRows {
			if _, err := tx.Exec(`
				INSERT INTO users (username, display_name, role, password_hash, is_active, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)
			`, u.Username, u.DisplayName, u.Role, u.PasswordHash, boolToInt(u.IsActive), u.CreatedAt, u.UpdatedAt); err != nil {
				return res, err
			}
			res.UsersMerged++
		} else if err == nil && u.UpdatedAt > localUpdated {
			if _, err := tx.Exec(`
				UPDATE users SET display_name=?, role=?, password_hash=?, is_active=?, updated_at=?
				WHERE username=?
			`, u.DisplayName, u.Role, u.PasswordHash, boolToInt(u.IsActive), u.UpdatedAt, u.Username); err != nil {
				return res, err
			}
			res.UsersMerged++
		}
	}

	if err := tx.Commit(); err != nil {
		return res, err
	}
	for _, tb := range tombstones {
		_, _ = s.sql.Exec(`INSERT OR IGNORE INTO sync_tombstones (entity, ref_key, deleted_at) VALUES (?, ?, ?)`, tb.Entity, tb.RefKey, tb.DeletedAt)
		switch tb.Entity {
		case "stay":
			parts := strings.SplitN(tb.RefKey, "|", 3)
			if len(parts) == 3 {
				if r, err := s.sql.Exec(`DELETE FROM stays WHERE hn = ? AND checkin_date = ? AND created_at = ?`, parts[0], parts[1], parts[2]); err == nil {
					if n, _ := r.RowsAffected(); n > 0 {
						res.StaysMerged += int(n)
					}
				}
			}
		case "patient_wipe":
			if tb.RefKey != "" {
				_, _ = s.sql.Exec(`DELETE FROM stays WHERE hn = ?`, tb.RefKey)
				_, _ = s.sql.Exec(`DELETE FROM patient_documents WHERE hn = ?`, tb.RefKey)
				_, _ = s.sql.Exec(`DELETE FROM patients WHERE hn = ?`, tb.RefKey)
				res.PatientsMerged++
			}
		}
	}
	if res.TotalChanges() > 0 {
		_ = s.SyncEncrypted()
	}
	return res, nil
}

type syncTombstone struct {
	Entity    string
	RefKey    string
	DeletedAt string
}

func readSourceTombstones(srcDB *sql.DB) []syncTombstone {
	rows, err := srcDB.Query(`SELECT entity, ref_key, deleted_at FROM sync_tombstones`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []syncTombstone
	for rows.Next() {
		var tb syncTombstone
		if err := rows.Scan(&tb.Entity, &tb.RefKey, &tb.DeletedAt); err == nil {
			out = append(out, tb)
		}
	}
	return out
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
