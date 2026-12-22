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

// RestoreResult reports how many records were imported during a restore.
type RestoreResult struct {
	Mode          string `json:"mode"`
	PatientsAdded int    `json:"patients_added"`
	StaysAdded    int    `json:"stays_added"`
	OptionsAdded  int    `json:"options_added"`
}

// BackupEncryptedTo exports a consistent encrypted SQLite snapshot to destEncPath.
func (s *Store) BackupEncryptedTo(destEncPath string, key []byte) error {
	snap := filepath.Join(os.TempDir(), fmt.Sprintf("monk_bk_%d.db", time.Now().UnixNano()))
	defer os.Remove(snap)

	if _, err := s.sql.Exec(`VACUUM INTO ?`, snap); err != nil {
		return err
	}
	return crypto.EncryptFile(snap, destEncPath, key)
}

// RestoreFromFile imports data from an encrypted (.enc) or plaintext (.db) backup file.
func (s *Store) RestoreFromFile(backupPath, mode string, key []byte) (RestoreResult, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "insert" && mode != "replace" {
		return RestoreResult{}, fmt.Errorf("โหมดไม่ถูกต้อง (ต้องเป็น insert หรือ replace)")
	}

	readPath := backupPath
	var cleanupTemp string
	if raw, err := os.ReadFile(backupPath); err == nil && crypto.IsEncrypted(raw) {
		tmp := filepath.Join(os.TempDir(), fmt.Sprintf("monk_dec_%d.db", time.Now().UnixNano()))
		plain, decErr := crypto.DecryptBytes(raw, key)
		if decErr != nil {
			return RestoreResult{}, decErr
		}
		if wErr := os.WriteFile(tmp, plain, 0600); wErr != nil {
			return RestoreResult{}, wErr
		}
		readPath = tmp
		cleanupTemp = tmp
	}
	if cleanupTemp != "" {
		defer os.Remove(cleanupTemp)
	}

	srcDB, err := sql.Open("sqlite", readPath)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("ไม่สามารถเปิดไฟล์สำรองได้: %w", err)
	}
	defer srcDB.Close()

	// Verify required tables exist in backup file.
	var tblCount int
	if err := srcDB.QueryRow(`
		SELECT COUNT(*) FROM sqlite_master
		WHERE type = 'table' AND name IN ('patients', 'stays')
	`).Scan(&tblCount); err != nil || tblCount < 2 {
		return RestoreResult{}, fmt.Errorf("ไฟล์นี้ไม่ใช่ฐานข้อมูลระบบฝากนอนที่ถูกต้อง")
	}

	patients, err := readSourcePatients(srcDB)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("อ่านตาราง patients ไม่สำเร็จ: %w", err)
	}
	stays, err := readSourceStays(srcDB)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("อ่านตาราง stays ไม่สำเร็จ: %w", err)
	}
	options, _ := readSourceOptions(srcDB)
	docs, _ := readSourceDocuments(srcDB)
	users, _ := readSourceUsers(srcDB)

	tx, err := s.sql.Begin()
	if err != nil {
		return RestoreResult{}, err
	}
	defer tx.Rollback()

	res := RestoreResult{Mode: mode}

	if mode == "replace" {
		if _, err := tx.Exec(`DELETE FROM patient_documents`); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`DELETE FROM stays`); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`DELETE FROM patients`); err != nil {
			return res, err
		}
		if len(options) > 0 {
			if _, err := tx.Exec(`DELETE FROM master_options`); err != nil {
				return res, err
			}
		}
		if len(users) > 0 {
			if _, err := tx.Exec(`DELETE FROM users`); err != nil {
				return res, err
			}
		}
	}

	for _, opt := range options {
		r, err := tx.Exec(`
			INSERT OR IGNORE INTO master_options (category, label, sort_order)
			VALUES (?, ?, ?)
		`, opt.Category, opt.Label, opt.SortOrder)
		if err != nil {
			return res, err
		}
		if n, _ := r.RowsAffected(); n > 0 {
			res.OptionsAdded++
		}
	}

	for _, p := range patients {
		normalizePatient(&p)
		r, err := tx.Exec(`
			INSERT OR IGNORE INTO patients (
				hn, title_prefix, full_name, birth_date, gender, id_card, photo_data,
				temple_name, tambon, amphoe, province, zipcode, address, phone, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, p.HN, p.TitlePrefix, p.FullName, p.BirthDate, p.Gender, p.IDCard, p.PhotoData,
			p.TempleName, p.Tambon, p.Amphoe, p.Province, p.Zipcode, p.Address, p.Phone, p.UpdatedAt)
		if err != nil {
			return res, err
		}
		if n, _ := r.RowsAffected(); n > 0 {
			res.PatientsAdded++
		}
	}

	for _, st := range stays {
		if mode == "insert" {
			var exists int
			_ = tx.QueryRow(`
				SELECT COUNT(*) FROM stays
				WHERE hn = ? AND checkin_date = ? AND patient_type = ? AND stay_reason = ?
			`, st.HN, st.CheckinDate, st.PatientType, st.StayReason).Scan(&exists)
			if exists > 0 {
				continue
			}
		}

		r, err := tx.Exec(`
			INSERT INTO stays (
				hn, checkin_date, planned_checkout_date, actual_checkout_date,
				patient_type, stay_reason, stay_detail, bed_no, status,
				created_by, updated_by, deleted_at, deleted_by, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, st.HN, st.CheckinDate, st.PlannedCheckoutDate, st.ActualCheckoutDate,
			st.PatientType, st.StayReason, st.StayDetail, st.BedNo, st.Status,
			st.CreatedBy, st.UpdatedBy, st.DeletedAt, st.DeletedBy, st.CreatedAt, st.UpdatedAt)
		if err != nil {
			return res, err
		}
		if n, _ := r.RowsAffected(); n > 0 {
			res.StaysAdded++
		}
	}

	for _, d := range docs {
		if mode == "insert" {
			var exists int
			_ = tx.QueryRow(`
				SELECT COUNT(*) FROM patient_documents
				WHERE hn = ? AND doc_type = ? AND file_name = ? AND file_size = ?
			`, d.HN, d.DocType, d.FileName, d.FileSize).Scan(&exists)
			if exists > 0 {
				continue
			}
		}
		_, _ = tx.Exec(`
			INSERT INTO patient_documents (hn, doc_type, file_name, mime_type, file_size, enc_data, note, uploaded_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, d.HN, d.DocType, d.FileName, d.MimeType, d.FileSize, d.EncData, d.Note, d.UploadedBy, d.CreatedAt)
	}

	for _, u := range users {
		activeInt := 0
		if u.IsActive {
			activeInt = 1
		}
		_, _ = tx.Exec(`
			INSERT OR IGNORE INTO users (username, display_name, role, password_hash, is_active, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, u.Username, u.DisplayName, u.Role, u.PasswordHash, activeInt, u.CreatedAt, u.UpdatedAt)
	}

	if err := tx.Commit(); err != nil {
		return res, err
	}
	_ = s.SyncEncrypted()
	return res, nil
}

func readSourcePatients(src *sql.DB) ([]Patient, error) {
	rows, err := src.Query(`
		SELECT hn, title_prefix, full_name, birth_date, gender, id_card, photo_data,
		       temple_name, tambon, amphoe, province, zipcode, address, phone, updated_at
		FROM patients
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Patient
	for rows.Next() {
		var p Patient
		if err := rows.Scan(
			&p.HN, &p.TitlePrefix, &p.FullName, &p.BirthDate, &p.Gender, &p.IDCard, &p.PhotoData,
			&p.TempleName, &p.Tambon, &p.Amphoe, &p.Province, &p.Zipcode, &p.Address, &p.Phone, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func readSourceStays(src *sql.DB) ([]Stay, error) {
	rows, err := src.Query(`
		SELECT hn, checkin_date, planned_checkout_date, actual_checkout_date,
		       patient_type, stay_reason, stay_detail, bed_no, status,
		       COALESCE(version, 1), COALESCE(deleted_at, ''), COALESCE(deleted_by, ''),
		       created_by, updated_by, created_at, updated_at
		FROM stays
	`)
	hasExtraCols := true
	if err != nil {
		hasExtraCols = false
		rows, err = src.Query(`
			SELECT hn, checkin_date, planned_checkout_date, actual_checkout_date,
			       patient_type, stay_reason, stay_detail, bed_no, status,
			       created_by, updated_by, created_at, updated_at
			FROM stays
		`)
		if err != nil {
			return nil, err
		}
	}
	defer rows.Close()

	var out []Stay
	for rows.Next() {
		var st Stay
		if hasExtraCols {
			err = rows.Scan(
				&st.HN, &st.CheckinDate, &st.PlannedCheckoutDate, &st.ActualCheckoutDate,
				&st.PatientType, &st.StayReason, &st.StayDetail, &st.BedNo, &st.Status,
				&st.Version, &st.DeletedAt, &st.DeletedBy,
				&st.CreatedBy, &st.UpdatedBy, &st.CreatedAt, &st.UpdatedAt,
			)
		} else {
			st.Version = 1
			err = rows.Scan(
				&st.HN, &st.CheckinDate, &st.PlannedCheckoutDate, &st.ActualCheckoutDate,
				&st.PatientType, &st.StayReason, &st.StayDetail, &st.BedNo, &st.Status,
				&st.CreatedBy, &st.UpdatedBy, &st.CreatedAt, &st.UpdatedAt,
			)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func readSourceOptions(src *sql.DB) ([]MasterOption, error) {
	rows, err := src.Query(`SELECT category, label, sort_order FROM master_options`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []MasterOption
	for rows.Next() {
		var o MasterOption
		if err := rows.Scan(&o.Category, &o.Label, &o.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func readSourceDocuments(src *sql.DB) ([]PatientDocument, error) {
	rows, err := src.Query(`
		SELECT hn, doc_type, file_name, mime_type, file_size, enc_data, note, uploaded_by, created_at
		FROM patient_documents
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PatientDocument
	for rows.Next() {
		var d PatientDocument
		if err := rows.Scan(&d.HN, &d.DocType, &d.FileName, &d.MimeType, &d.FileSize, &d.EncData, &d.Note, &d.UploadedBy, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func readSourceUsers(src *sql.DB) ([]AppUser, error) {
	rows, err := src.Query(`
		SELECT username, display_name, role, password_hash, is_active, created_at, updated_at
		FROM users
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AppUser
	for rows.Next() {
		var u AppUser
		var active int
		if err := rows.Scan(&u.Username, &u.DisplayName, &u.Role, &u.PasswordHash, &active, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		u.IsActive = active == 1
		out = append(out, u)
	}
	return out, rows.Err()
}
