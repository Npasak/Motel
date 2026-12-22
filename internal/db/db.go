package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motel/internal/crypto"

	_ "modernc.org/sqlite"
)

// Store wraps the SQLite database connection.
type Store struct {
	sql      *sql.DB
	writeMu  sync.Mutex
	encMu    sync.Mutex
	encPath  string
	workPath string
	encKey   []byte
}

// Patient represents cached HIS demographics plus ward-specific contact & ID fields.
type Patient struct {
	HN          string `json:"hn"`
	TitlePrefix string `json:"title_prefix"`
	FullName    string `json:"full_name"`
	BirthDate   string `json:"birth_date"`
	Gender      string `json:"gender"`
	IDCard      string `json:"id_card"`
	PhotoData   string `json:"photo_data"`
	TempleName  string `json:"temple_name"`
	Tambon      string `json:"tambon"`
	Amphoe      string `json:"amphoe"`
	Province    string `json:"province"`
	Zipcode     string `json:"zipcode"`
	Address     string `json:"address"`
	Phone       string `json:"phone"`
	UpdatedAt   string `json:"updated_at"`
}

// Stay represents a single bed-stay / reservation episode in the monk ward.
type Stay struct {
	ID                  int64  `json:"id"`
	HN                  string `json:"hn"`
	TitlePrefix         string `json:"title_prefix"`
	FullName            string `json:"full_name"`
	BirthDate           string `json:"birth_date"`
	Gender              string `json:"gender"`
	IDCard              string `json:"id_card"`
	PhotoData           string `json:"photo_data"`
	TempleName          string `json:"temple_name"`
	Tambon              string `json:"tambon"`
	Amphoe              string `json:"amphoe"`
	Province            string `json:"province"`
	Zipcode             string `json:"zipcode"`
	Address             string `json:"address"`
	Phone               string `json:"phone"`
	CheckinDate         string `json:"checkin_date"`
	PlannedCheckoutDate string `json:"planned_checkout_date"`
	ActualCheckoutDate  string `json:"actual_checkout_date"`
	PatientType         string `json:"patient_type"`
	StayReason          string `json:"stay_reason"`
	StayDetail          string `json:"stay_detail"`
	BedNo               string `json:"bed_no"`
	Status              string `json:"status"`
	Version             int    `json:"version"`
	CreatedBy           string `json:"created_by"`
	UpdatedBy           string `json:"updated_by"`
	DeletedAt           string `json:"deleted_at"`
	DeletedBy           string `json:"deleted_by"`
	CreatedAt           string `json:"created_at"`
	UpdatedAt           string `json:"updated_at"`
}

// StayFilter specifies optional query filters when listing stays.
type StayFilter struct {
	Status      string
	Query       string
	FromDate    string
	ToDate      string
	PatientType string
	StayReason  string
}

// CountItem holds a label and count pair for dashboard breakdowns.
type CountItem struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

// DailyTrendPoint represents intake vs checkout counts on a single date.
type DailyTrendPoint struct {
	Date     string `json:"date"`
	Checkins int    `json:"checkins"`
	Checkout int    `json:"checkouts"`
}

// ReportSummary aggregates statistics for a date range (monthly, quarterly, yearly, custom).
type ReportSummary struct {
	FromDate      string      `json:"from_date"`
	ToDate        string      `json:"to_date"`
	TotalStays    int         `json:"total_stays"`
	ActiveCount   int         `json:"active_count"`
	CheckedOut    int         `json:"checked_out_count"`
	Cancelled     int         `json:"cancelled_count"`
	AvgStayDays   float64     `json:"avg_stay_days"`
	ByPatientType []CountItem `json:"by_patient_type"`
	ByStayReason  []CountItem `json:"by_stay_reason"`
}

// DashboardSummary aggregates ward metrics for the overview screen.
type DashboardSummary struct {
	Today                     string            `json:"today"`
	ActiveCount               int               `json:"active_count"`
	CheckinTodayCount         int               `json:"checkin_today_count"`
	PlannedCheckoutTodayCount int               `json:"planned_checkout_today_count"`
	OverdueCount              int               `json:"overdue_count"`
	ByPatientType             []CountItem       `json:"by_patient_type"`
	ByStayReason              []CountItem       `json:"by_stay_reason"`
	DailyTrend                []DailyTrendPoint `json:"daily_trend"`
}

// AddressSuggestion represents an auto-fill temple/address entry.
type AddressSuggestion struct {
	TempleName string `json:"temple_name"`
	Tambon     string `json:"tambon"`
	Amphoe     string `json:"amphoe"`
	Province   string `json:"province"`
	Zipcode    string `json:"zipcode"`
}

// MasterOption represents a configurable dropdown choice.
type MasterOption struct {
	ID        int64  `json:"id"`
	Category  string `json:"category"`
	Label     string `json:"label"`
	SortOrder int    `json:"sort_order"`
}

// PatientVaultSummary represents a patient row in the confidential patient registry.
type PatientVaultSummary struct {
	Patient
	DocCount  int `json:"doc_count"`
	StayCount int `json:"stay_count"`
}

// PatientDocument represents an encrypted confidential patient document (PDF/JPG/PNG).
type PatientDocument struct {
	ID         int64  `json:"id"`
	HN         string `json:"hn"`
	DocType    string `json:"doc_type"`
	FileName   string `json:"file_name"`
	MimeType   string `json:"mime_type"`
	FileSize   int64  `json:"file_size"`
	EncData    []byte `json:"-"`
	Note       string `json:"note"`
	UploadedBy string `json:"uploaded_by"`
	CreatedAt  string `json:"created_at"`
}

// AppUser represents a system user with RBAC role (user, super, admin).
type AppUser struct {
	Username     string `json:"username"`
	DisplayName  string `json:"display_name"`
	Role         string `json:"role"`
	PasswordHash string `json:"-"`
	HasLocalPass bool   `json:"has_local_pass"`
	IsActive     bool   `json:"is_active"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// Open initializes SQLite with WAL mode, runs migrations, and seeds defaults.
func Open(path string) (*Store, error) {
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	conn.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, p := range pragmas {
		if _, err := conn.Exec(p); err != nil {
			conn.Close()
			return nil, fmt.Errorf("exec %s: %w", p, err)
		}
	}

	s := &Store{sql: conn}
	if err := s.migrate(); err != nil {
		conn.Close()
		return nil, err
	}
	if err := s.seedOptions(); err != nil {
		conn.Close()
		return nil, err
	}
	return s, nil
}

// OpenEncrypted opens (or migrates) an AES-256-GCM encrypted SQLite database at encPath.
func OpenEncrypted(encPath string, key []byte) (*Store, error) {
	workPath := filepath.Join(os.TempDir(), fmt.Sprintf("monk_stay_work_%d_%d.db", os.Getpid(), time.Now().UnixNano()))

	if _, err := os.Stat(encPath); err == nil {
		if err := crypto.DecryptFile(encPath, workPath, key); err != nil {
			return nil, err
		}
	} else {
		legacyPath := strings.TrimSuffix(encPath, ".enc")
		if legacyPath != encPath {
			if raw, rErr := os.ReadFile(legacyPath); rErr == nil {
				if err := os.WriteFile(workPath, raw, 0600); err != nil {
					return nil, err
				}
			}
		}
	}

	s, err := Open(workPath)
	if err != nil {
		_ = os.Remove(workPath)
		return nil, err
	}
	s.encPath = encPath
	s.workPath = workPath
	s.encKey = append([]byte(nil), key...)

	if err := s.SyncEncrypted(); err != nil {
		_ = s.Close()
		return nil, err
	}

	// Remove unencrypted legacy file once encrypted file is safely written.
	legacyPath := strings.TrimSuffix(encPath, ".enc")
	if legacyPath != encPath {
		if _, err := os.Stat(encPath); err == nil {
			_ = os.Remove(legacyPath)
			_ = os.Remove(legacyPath + "-wal")
			_ = os.Remove(legacyPath + "-shm")
		}
	}
	return s, nil
}

// SyncEncrypted writes a consistent encrypted snapshot to encPath if encryption is enabled.
func (s *Store) SyncEncrypted() error {
	if s.encPath == "" || len(s.encKey) == 0 {
		return nil
	}
	s.encMu.Lock()
	defer s.encMu.Unlock()

	snap := filepath.Join(os.TempDir(), fmt.Sprintf("monk_snap_%d.db", time.Now().UnixNano()))
	defer os.Remove(snap)

	if _, err := s.sql.Exec(`VACUUM INTO ?`, snap); err != nil {
		return err
	}
	return crypto.EncryptFile(snap, s.encPath, s.encKey)
}

// Close closes the underlying database connection and cleans up temporary working files.
func (s *Store) Close() error {
	_ = s.SyncEncrypted()
	err := s.sql.Close()
	if s.workPath != "" {
		_ = os.Remove(s.workPath)
		_ = os.Remove(s.workPath + "-wal")
		_ = os.Remove(s.workPath + "-shm")
	}
	return err
}

func (s *Store) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS patients (
		hn TEXT PRIMARY KEY,
		title_prefix TEXT NOT NULL DEFAULT '',
		full_name TEXT NOT NULL DEFAULT '',
		birth_date TEXT NOT NULL DEFAULT '',
		gender TEXT NOT NULL DEFAULT '',
		id_card TEXT NOT NULL DEFAULT '',
		photo_data TEXT NOT NULL DEFAULT '',
		temple_name TEXT NOT NULL DEFAULT '',
		tambon TEXT NOT NULL DEFAULT '',
		amphoe TEXT NOT NULL DEFAULT '',
		province TEXT NOT NULL DEFAULT '',
		zipcode TEXT NOT NULL DEFAULT '',
		address TEXT NOT NULL DEFAULT '',
		phone TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT ''
	);

	CREATE TABLE IF NOT EXISTS stays (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		hn TEXT NOT NULL REFERENCES patients(hn),
		checkin_date TEXT NOT NULL,
		planned_checkout_date TEXT NOT NULL DEFAULT '',
		actual_checkout_date TEXT NOT NULL DEFAULT '',
		patient_type TEXT NOT NULL,
		stay_reason TEXT NOT NULL,
		stay_detail TEXT NOT NULL DEFAULT '',
		bed_no TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'ACTIVE',
		version INTEGER NOT NULL DEFAULT 1,
		created_by TEXT NOT NULL DEFAULT '',
		updated_by TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT ''
	);

	CREATE INDEX IF NOT EXISTS idx_stays_status ON stays(status);
	CREATE INDEX IF NOT EXISTS idx_stays_hn ON stays(hn);
	CREATE INDEX IF NOT EXISTS idx_stays_checkin ON stays(checkin_date);

	CREATE TABLE IF NOT EXISTS master_options (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		category TEXT NOT NULL,
		label TEXT NOT NULL,
		sort_order INTEGER NOT NULL DEFAULT 0,
		UNIQUE(category, label)
	);

	CREATE TABLE IF NOT EXISTS patient_documents (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		hn TEXT NOT NULL REFERENCES patients(hn),
		doc_type TEXT NOT NULL,
		file_name TEXT NOT NULL,
		mime_type TEXT NOT NULL,
		file_size INTEGER NOT NULL DEFAULT 0,
		enc_data BLOB NOT NULL,
		note TEXT NOT NULL DEFAULT '',
		uploaded_by TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT ''
	);

	CREATE INDEX IF NOT EXISTS idx_patient_docs_hn ON patient_documents(hn);

	CREATE TABLE IF NOT EXISTS users (
		username TEXT PRIMARY KEY,
		display_name TEXT NOT NULL DEFAULT '',
		role TEXT NOT NULL DEFAULT 'user',
		password_hash TEXT NOT NULL DEFAULT '',
		is_active INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT ''
	);
	`
	if _, err := s.sql.Exec(schema); err != nil {
		return fmt.Errorf("migrate schema: %w", err)
	}

	// Safe additive migrations for existing databases.
	extraPatientCols := []struct {
		name string
		def  string
	}{
		{"id_card", "TEXT NOT NULL DEFAULT ''"},
		{"photo_data", "TEXT NOT NULL DEFAULT ''"},
		{"temple_name", "TEXT NOT NULL DEFAULT ''"},
		{"tambon", "TEXT NOT NULL DEFAULT ''"},
		{"amphoe", "TEXT NOT NULL DEFAULT ''"},
		{"province", "TEXT NOT NULL DEFAULT ''"},
		{"zipcode", "TEXT NOT NULL DEFAULT ''"},
	}
	for _, col := range extraPatientCols {
		if err := s.ensureColumn("patients", col.name, col.def); err != nil {
			return err
		}
	}

	extraStayCols := []struct {
		name string
		def  string
	}{
		{"deleted_at", "TEXT NOT NULL DEFAULT ''"},
		{"deleted_by", "TEXT NOT NULL DEFAULT ''"},
		{"version", "INTEGER NOT NULL DEFAULT 1"},
	}
	for _, col := range extraStayCols {
		if err := s.ensureColumn("stays", col.name, col.def); err != nil {
			return err
		}
	}

	// Clean up any historical rows where title_prefix was duplicated inside full_name.
	_, _ = s.sql.Exec(`
		UPDATE patients
		SET full_name = TRIM(SUBSTR(full_name, LENGTH(title_prefix) + 1))
		WHERE title_prefix <> ''
		  AND (full_name LIKE title_prefix || ' %' OR full_name LIKE title_prefix || '%')
	`)

	// Ensure app_settings table exists for sync & runtime preferences.
	if _, err := s.sql.Exec(`
		CREATE TABLE IF NOT EXISTS app_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT ''
		)
	`); err != nil {
		return err
	}

	// Ensure sync_tombstones table exists so permanent purges replicate across machines.
	if _, err := s.sql.Exec(`
		CREATE TABLE IF NOT EXISTS sync_tombstones (
			entity TEXT NOT NULL,
			ref_key TEXT NOT NULL,
			deleted_at TEXT NOT NULL,
			PRIMARY KEY (entity, ref_key)
		)
	`); err != nil {
		return err
	}

	// Ensure default Admin account exists if users table is empty.
	var userCount int
	if err := s.sql.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&userCount); err == nil && userCount == 0 {
		now := nowISO()
		_, _ = s.sql.Exec(`
			INSERT INTO users (username, display_name, role, password_hash, is_active, created_at, updated_at)
			VALUES (?, ?, 'admin', ?, 1, ?, ?)
		`, "Therunrock", "ผู้ดูแลระบบหลัก", hashUserPassword("Therunrock", "54155415"), now, now)
	}
	return nil
}

func (s *Store) ensureColumn(table, column, definition string) error {
	rows, err := s.sql.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if strings.EqualFold(name, column) {
			return nil
		}
	}
	_, err = s.sql.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition))
	return err
}

func (s *Store) seedOptions() error {
	defaults := []struct {
		cat   string
		label string
		order int
	}{
		{"title_prefix", "พระ", 1},
		{"title_prefix", "พระครู", 2},
		{"title_prefix", "พระมหา", 3},
		{"title_prefix", "พระอธิการ", 4},
		{"title_prefix", "สามเณร", 5},
		{"title_prefix", "แม่ชี", 6},
		{"title_prefix", "นาย", 7},
		{"title_prefix", "นาง", 8},
		{"title_prefix", "นางสาว", 9},

		{"patient_type", "พระภิกษุ (OPD รอนัด)", 1},
		{"patient_type", "พระภิกษุ (รอทำหัตถการ/ผ่าตัด)", 2},
		{"patient_type", "พระภิกษุ (พักฟื้น/ส่งต่อ)", 3},
		{"patient_type", "สามเณร", 4},
		{"patient_type", "ผู้ติดตาม / ฆราวาส", 5},

		{"stay_reason", "รอตรวจตามนัด", 1},
		{"stay_reason", "รอผล Lab / X-ray / MRI", 2},
		{"stay_reason", "รอผ่าตัด / ส่องกล้อง / หัตถการ", 3},
		{"stay_reason", "รอรับยา / ให้ยา", 4},
		{"stay_reason", "รอรถ / เดินทางกลับวัด", 5},
		{"stay_reason", "อื่น ๆ", 6},
	}

	tx, err := s.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, cat := range []string{"title_prefix", "patient_type", "stay_reason"} {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM master_options WHERE category = ?`, cat).Scan(&count); err != nil {
			return fmt.Errorf("count master_options (%s): %w", cat, err)
		}
		if count > 0 {
			continue
		}
		for _, d := range defaults {
			if d.cat != cat {
				continue
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO master_options (category, label, sort_order) VALUES (?, ?, ?)`, d.cat, d.label, d.order); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func nowISO() string {
	return time.Now().Format("2006-01-02 15:04:05")
}

// ComposeAddress formats structured Thai address parts into a single readable line.
func ComposeAddress(p Patient) string {
	var parts []string
	if v := strings.TrimSpace(p.TempleName); v != "" {
		parts = append(parts, v)
	}
	if v := strings.TrimSpace(p.Tambon); v != "" {
		if !strings.HasPrefix(v, "ต.") && !strings.HasPrefix(v, "ตำบล") && !strings.HasPrefix(v, "แขวง") {
			v = "ต." + v
		}
		parts = append(parts, v)
	}
	if v := strings.TrimSpace(p.Amphoe); v != "" {
		if !strings.HasPrefix(v, "อ.") && !strings.HasPrefix(v, "อำเภอ") && !strings.HasPrefix(v, "เขต") {
			v = "อ." + v
		}
		parts = append(parts, v)
	}
	if v := strings.TrimSpace(p.Province); v != "" {
		if !strings.HasPrefix(v, "จ.") && !strings.HasPrefix(v, "จังหวัด") && v != "กรุงเทพมหานคร" {
			v = "จ." + v
		}
		parts = append(parts, v)
	}
	if v := strings.TrimSpace(p.Zipcode); v != "" {
		parts = append(parts, v)
	}
	if len(parts) > 0 {
		return strings.Join(parts, " ")
	}
	return strings.TrimSpace(p.Address)
}

func normalizePatient(p *Patient) {
	p.HN = strings.TrimSpace(strings.ToUpper(p.HN))
	p.TitlePrefix = strings.TrimSpace(p.TitlePrefix)
	p.FullName = strings.TrimSpace(p.FullName)
	if p.TitlePrefix != "" && strings.HasPrefix(p.FullName, p.TitlePrefix) {
		p.FullName = strings.TrimSpace(strings.TrimPrefix(p.FullName, p.TitlePrefix))
	}
	p.BirthDate = strings.TrimSpace(p.BirthDate)
	p.Gender = strings.TrimSpace(p.Gender)
	p.IDCard = strings.TrimSpace(p.IDCard)
	p.PhotoData = strings.TrimSpace(p.PhotoData)
	p.TempleName = strings.TrimSpace(p.TempleName)
	p.Tambon = strings.TrimSpace(p.Tambon)
	p.Amphoe = strings.TrimSpace(p.Amphoe)
	p.Province = strings.TrimSpace(p.Province)
	p.Zipcode = strings.TrimSpace(p.Zipcode)
	p.Phone = strings.TrimSpace(p.Phone)
	p.Address = ComposeAddress(*p)
}

// GetPatientByHN retrieves a locally saved patient by HN, or nil if not found.
func (s *Store) GetPatientByHN(hn string) (*Patient, error) {
	hn = strings.TrimSpace(strings.ToUpper(hn))
	if hn == "" {
		return nil, nil
	}
	var p Patient
	err := s.sql.QueryRow(`
		SELECT hn, title_prefix, full_name, birth_date, gender, id_card, photo_data,
		       temple_name, tambon, amphoe, province, zipcode, address, phone, updated_at
		FROM patients WHERE hn = ?
	`, hn).Scan(
		&p.HN, &p.TitlePrefix, &p.FullName, &p.BirthDate, &p.Gender, &p.IDCard, &p.PhotoData,
		&p.TempleName, &p.Tambon, &p.Amphoe, &p.Province, &p.Zipcode, &p.Address, &p.Phone, &p.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// CreateStay saves patient data and creates a new bed-stay record.
func (s *Store) CreateStay(p Patient, st Stay) (int64, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	normalizePatient(&p)
	if p.HN == "" {
		return 0, fmt.Errorf("hn is required")
	}
	if p.FullName == "" {
		return 0, fmt.Errorf("patient full name is required")
	}
	if strings.TrimSpace(st.CheckinDate) == "" {
		return 0, fmt.Errorf("checkin_date is required")
	}
	if strings.TrimSpace(st.PatientType) == "" || strings.TrimSpace(st.StayReason) == "" {
		return 0, fmt.Errorf("patient_type and stay_reason are required")
	}

	tx, err := s.sql.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	status := strings.TrimSpace(st.Status)
	if status == "" {
		status = "ACTIVE"
	}
	if status == "ACTIVE" {
		var activeCnt int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM stays WHERE hn = ? AND status = 'ACTIVE'`, p.HN).Scan(&activeCnt)
		if activeCnt > 0 {
			return 0, fmt.Errorf("HN %s มีรายการกำลังฝากนอนอยู่แล้ว (อาจถูกบันทึกจากอีกเครื่องหนึ่ง)", p.HN)
		}
	}

	now := nowISO()
	if _, err := tx.Exec(`
		INSERT INTO patients (
			hn, title_prefix, full_name, birth_date, gender, id_card, photo_data,
			temple_name, tambon, amphoe, province, zipcode, address, phone, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(hn) DO UPDATE SET
			title_prefix = excluded.title_prefix,
			full_name = excluded.full_name,
			birth_date = excluded.birth_date,
			gender = excluded.gender,
			id_card = excluded.id_card,
			photo_data = excluded.photo_data,
			temple_name = excluded.temple_name,
			tambon = excluded.tambon,
			amphoe = excluded.amphoe,
			province = excluded.province,
			zipcode = excluded.zipcode,
			address = excluded.address,
			phone = excluded.phone,
			updated_at = excluded.updated_at
	`, p.HN, p.TitlePrefix, p.FullName, p.BirthDate, p.Gender, p.IDCard, p.PhotoData,
		p.TempleName, p.Tambon, p.Amphoe, p.Province, p.Zipcode, p.Address, p.Phone, now); err != nil {
		return 0, err
	}

	res, err := tx.Exec(`
		INSERT INTO stays (
			hn, checkin_date, planned_checkout_date, actual_checkout_date,
			patient_type, stay_reason, stay_detail, bed_no, status, version,
			created_by, updated_by, created_at, updated_at
		) VALUES (?, ?, ?, '', ?, ?, ?, ?, ?, 1, ?, ?, ?, ?)
	`, p.HN, strings.TrimSpace(st.CheckinDate), strings.TrimSpace(st.PlannedCheckoutDate),
		strings.TrimSpace(st.PatientType), strings.TrimSpace(st.StayReason), strings.TrimSpace(st.StayDetail),
		strings.TrimSpace(st.BedNo), status, st.CreatedBy, st.CreatedBy, now, now)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	_ = s.SyncEncrypted()
	return id, nil
}

// UpdateStay updates an existing stay and its patient's contact/ID/photo info with optimistic locking.
func (s *Store) UpdateStay(p Patient, st Stay) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if st.ID <= 0 {
		return fmt.Errorf("invalid stay id")
	}
	normalizePatient(&p)

	tx, err := s.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := nowISO()
	if p.HN != "" {
		if _, err := tx.Exec(`
			UPDATE patients SET
				title_prefix = ?,
				full_name = ?,
				birth_date = ?,
				gender = ?,
				id_card = ?,
				photo_data = ?,
				temple_name = ?,
				tambon = ?,
				amphoe = ?,
				province = ?,
				zipcode = ?,
				address = ?,
				phone = ?,
				updated_at = ?
			WHERE hn = ?
		`, p.TitlePrefix, p.FullName, p.BirthDate, p.Gender, p.IDCard, p.PhotoData,
			p.TempleName, p.Tambon, p.Amphoe, p.Province, p.Zipcode, p.Address, p.Phone, now, p.HN); err != nil {
			return err
		}
	}

	var res sql.Result
	if st.Version > 0 {
		res, err = tx.Exec(`
			UPDATE stays SET
				checkin_date = ?,
				planned_checkout_date = ?,
				actual_checkout_date = ?,
				patient_type = ?,
				stay_reason = ?,
				stay_detail = ?,
				bed_no = ?,
				status = ?,
				version = version + 1,
				updated_by = ?,
				updated_at = ?
			WHERE id = ? AND version = ?
		`, strings.TrimSpace(st.CheckinDate), strings.TrimSpace(st.PlannedCheckoutDate), strings.TrimSpace(st.ActualCheckoutDate),
			strings.TrimSpace(st.PatientType), strings.TrimSpace(st.StayReason), strings.TrimSpace(st.StayDetail),
			strings.TrimSpace(st.BedNo), strings.TrimSpace(st.Status), st.UpdatedBy, now, st.ID, st.Version)
	} else {
		res, err = tx.Exec(`
			UPDATE stays SET
				checkin_date = ?,
				planned_checkout_date = ?,
				actual_checkout_date = ?,
				patient_type = ?,
				stay_reason = ?,
				stay_detail = ?,
				bed_no = ?,
				status = ?,
				version = version + 1,
				updated_by = ?,
				updated_at = ?
			WHERE id = ?
		`, strings.TrimSpace(st.CheckinDate), strings.TrimSpace(st.PlannedCheckoutDate), strings.TrimSpace(st.ActualCheckoutDate),
			strings.TrimSpace(st.PatientType), strings.TrimSpace(st.StayReason), strings.TrimSpace(st.StayDetail),
			strings.TrimSpace(st.BedNo), strings.TrimSpace(st.Status), st.UpdatedBy, now, st.ID)
	}
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		if st.Version > 0 {
			return fmt.Errorf("ข้อมูลรายการนี้ถูกแก้ไขโดยเครื่องอื่นแล้ว กรุณาปิดแล้วเปิดใหม่เพื่อดูข้อมูลล่าสุด")
		}
		return sql.ErrNoRows
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_ = s.SyncEncrypted()
	return nil
}

// GetStayByID returns a single stay joined with patient details.
func (s *Store) GetStayByID(id int64) (*Stay, error) {
	var st Stay
	err := s.sql.QueryRow(`
		SELECT
			s.id, s.hn, p.title_prefix, p.full_name, p.birth_date, p.gender, p.id_card, p.photo_data,
			p.temple_name, p.tambon, p.amphoe, p.province, p.zipcode, p.address, p.phone,
			s.checkin_date, s.planned_checkout_date, s.actual_checkout_date,
			s.patient_type, s.stay_reason, s.stay_detail, s.bed_no, s.status, s.version,
			s.created_by, s.updated_by, s.deleted_at, s.deleted_by, s.created_at, s.updated_at
		FROM stays s
		JOIN patients p ON p.hn = s.hn
		WHERE s.id = ? AND s.status <> 'DELETED'
	`, id).Scan(
		&st.ID, &st.HN, &st.TitlePrefix, &st.FullName, &st.BirthDate, &st.Gender, &st.IDCard, &st.PhotoData,
		&st.TempleName, &st.Tambon, &st.Amphoe, &st.Province, &st.Zipcode, &st.Address, &st.Phone,
		&st.CheckinDate, &st.PlannedCheckoutDate, &st.ActualCheckoutDate,
		&st.PatientType, &st.StayReason, &st.StayDetail, &st.BedNo, &st.Status, &st.Version,
		&st.CreatedBy, &st.UpdatedBy, &st.DeletedAt, &st.DeletedBy, &st.CreatedAt, &st.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &st, nil
}

// CheckoutStay marks an active stay as CHECKED_OUT.
func (s *Store) CheckoutStay(id int64, actualDate, staff string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if strings.TrimSpace(actualDate) == "" {
		actualDate = time.Now().Format("2006-01-02")
	}
	res, err := s.sql.Exec(`
		UPDATE stays
		SET status = 'CHECKED_OUT', actual_checkout_date = ?, version = version + 1, updated_by = ?, updated_at = ?
		WHERE id = ? AND status = 'ACTIVE'
	`, actualDate, staff, nowISO(), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("รายการนี้ถูกจำหน่ายออกหรือลบไปแล้วโดยเครื่องอื่น")
	}
	_ = s.SyncEncrypted()
	return nil
}

// CancelStay marks a stay as CANCELLED.
func (s *Store) CancelStay(id int64, staff string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	res, err := s.sql.Exec(`
		UPDATE stays
		SET status = 'CANCELLED', version = version + 1, updated_by = ?, updated_at = ?
		WHERE id = ? AND status <> 'DELETED'
	`, staff, nowISO(), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	_ = s.SyncEncrypted()
	return nil
}

// DeleteStay soft-deletes a stay record by setting status='DELETED' along with deleted_at and deleted_by.
func (s *Store) DeleteStay(id int64, staff string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	now := nowISO()
	res, err := s.sql.Exec(`
		UPDATE stays
		SET status = 'DELETED', deleted_at = ?, deleted_by = ?, version = version + 1, updated_by = ?, updated_at = ?
		WHERE id = ? AND status <> 'DELETED'
	`, now, staff, staff, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("รายการนี้ถูกลบไปแล้วโดยเครื่องอื่น")
	}
	_ = s.SyncEncrypted()
	return nil
}

// RestoreDeletedStay restores a soft-deleted stay back to ACTIVE (or DISCHARGED if checked out).
func (s *Store) RestoreDeletedStay(id int64, staff string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var status, actualOut string
	err := s.sql.QueryRow(`SELECT status, actual_checkout_date FROM stays WHERE id = ?`, id).Scan(&status, &actualOut)
	if err == sql.ErrNoRows {
		return fmt.Errorf("ไม่พบรายการ #%d", id)
	}
	if err != nil {
		return err
	}
	if status != "DELETED" {
		return fmt.Errorf("รายการนี้ไม่ได้อยู่ในสถานะถูกลบ")
	}

	nextStatus := "ACTIVE"
	if strings.TrimSpace(actualOut) != "" {
		nextStatus = "DISCHARGED"
	}
	now := nowISO()
	if _, err := s.sql.Exec(`
		UPDATE stays
		SET status = ?, deleted_at = '', deleted_by = '', version = version + 1, updated_by = ?, updated_at = ?
		WHERE id = ?
	`, nextStatus, staff, now, id); err != nil {
		return err
	}
	_ = s.SyncEncrypted()
	return nil
}

// PurgeDeletedStay permanently deletes a DELETED stay (and optionally all records/documents for that HN).
func (s *Store) PurgeDeletedStay(id int64, wipePatient bool) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var hn, checkinDate, createdAt, status string
	err := s.sql.QueryRow(`SELECT hn, checkin_date, created_at, status FROM stays WHERE id = ?`, id).Scan(&hn, &checkinDate, &createdAt, &status)
	if err == sql.ErrNoRows {
		return fmt.Errorf("ไม่พบรายการ #%d", id)
	}
	if err != nil {
		return err
	}
	if status != "DELETED" {
		return fmt.Errorf("กรุณาลบรายการลงถังขยะก่อนลบถาวร")
	}

	tx, err := s.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := nowISO()
	if _, err := tx.Exec(`DELETE FROM stays WHERE id = ? AND status = 'DELETED'`, id); err != nil {
		return err
	}
	if hn != "" && createdAt != "" {
		_, _ = tx.Exec(`INSERT OR REPLACE INTO sync_tombstones (entity, ref_key, deleted_at) VALUES ('stay', ?, ?)`, hn+"|"+checkinDate+"|"+createdAt, now)
	}
	if wipePatient && hn != "" {
		if _, err := tx.Exec(`DELETE FROM stays WHERE hn = ?`, hn); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM patient_documents WHERE hn = ?`, hn); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM patients WHERE hn = ?`, hn); err != nil {
			return err
		}
		_, _ = tx.Exec(`INSERT OR REPLACE INTO sync_tombstones (entity, ref_key, deleted_at) VALUES ('patient_wipe', ?, ?)`, hn, now)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_, _ = s.sql.Exec(`VACUUM`)
	_ = s.SyncEncrypted()
	return nil
}

// ListStays returns stays joined with patient info matching the given filter.
func (s *Store) ListStays(f StayFilter) ([]Stay, error) {
	query := `
		SELECT
			s.id, s.hn, p.title_prefix, p.full_name, p.birth_date, p.gender, p.id_card, p.photo_data,
			p.temple_name, p.tambon, p.amphoe, p.province, p.zipcode, p.address, p.phone,
			s.checkin_date, s.planned_checkout_date, s.actual_checkout_date,
			s.patient_type, s.stay_reason, s.stay_detail, s.bed_no, s.status, s.version,
			s.created_by, s.updated_by, s.deleted_at, s.deleted_by, s.created_at, s.updated_at
		FROM stays s
		JOIN patients p ON p.hn = s.hn
		WHERE 1=1
	`
	var args []any

	if f.Status == "DELETED" {
		query += " AND s.status = 'DELETED'"
	} else {
		query += " AND s.status <> 'DELETED'"
		if f.Status != "" && f.Status != "ALL" {
			query += " AND s.status = ?"
			args = append(args, f.Status)
		}
	}
	if f.PatientType != "" {
		query += " AND s.patient_type = ?"
		args = append(args, f.PatientType)
	}
	if f.StayReason != "" {
		query += " AND s.stay_reason = ?"
		args = append(args, f.StayReason)
	}
	if f.FromDate != "" {
		query += " AND s.checkin_date >= ?"
		args = append(args, f.FromDate)
	}
	if f.ToDate != "" {
		query += " AND s.checkin_date <= ?"
		args = append(args, f.ToDate)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		query += " AND (s.hn LIKE ? OR p.full_name LIKE ? OR (p.title_prefix || ' ' || p.full_name) LIKE ? OR p.id_card LIKE ? OR p.address LIKE ? OR p.temple_name LIKE ? OR p.province LIKE ? OR p.phone LIKE ? OR s.stay_reason LIKE ? OR s.stay_detail LIKE ? OR s.bed_no LIKE ?)"
		args = append(args, like, like, like, like, like, like, like, like, like, like, like)
	}

	today := time.Now().Format("2006-01-02")
	query += ` ORDER BY
		CASE
			WHEN s.status = 'ACTIVE' AND s.planned_checkout_date = ? THEN 0
			WHEN s.status = 'ACTIVE' AND s.planned_checkout_date <> '' AND s.planned_checkout_date < ? THEN 1
			WHEN s.status = 'ACTIVE' THEN 2
			ELSE 3
		END,
		s.checkin_date DESC,
		s.id DESC`
	args = append(args, today, today)

	rows, err := s.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Stay, 0)
	for rows.Next() {
		var st Stay
		if err := rows.Scan(
			&st.ID, &st.HN, &st.TitlePrefix, &st.FullName, &st.BirthDate, &st.Gender, &st.IDCard, &st.PhotoData,
			&st.TempleName, &st.Tambon, &st.Amphoe, &st.Province, &st.Zipcode, &st.Address, &st.Phone,
			&st.CheckinDate, &st.PlannedCheckoutDate, &st.ActualCheckoutDate,
			&st.PatientType, &st.StayReason, &st.StayDetail, &st.BedNo, &st.Status, &st.Version,
			&st.CreatedBy, &st.UpdatedBy, &st.DeletedAt, &st.DeletedBy, &st.CreatedAt, &st.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// GetActiveStayByHN returns an active stay for an HN if one exists.
func (s *Store) GetActiveStayByHN(hn string) (*Stay, error) {
	hn = strings.TrimSpace(strings.ToUpper(hn))
	if hn == "" {
		return nil, nil
	}
	stays, err := s.ListStays(StayFilter{Status: "ACTIVE", Query: hn})
	if err != nil {
		return nil, err
	}
	for _, st := range stays {
		if strings.EqualFold(st.HN, hn) {
			copySt := st
			return &copySt, nil
		}
	}
	return nil, nil
}

// SuggestSavedAddresses returns distinct previously saved temple/address combinations matching q.
func (s *Store) SuggestSavedAddresses(q string) ([]AddressSuggestion, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []AddressSuggestion{}, nil
	}
	like := "%" + q + "%"
	rows, err := s.sql.Query(`
		SELECT DISTINCT temple_name, tambon, amphoe, province, zipcode
		FROM patients
		WHERE (temple_name <> '' OR tambon <> '' OR amphoe <> '' OR province <> '' OR zipcode <> '')
		  AND (temple_name LIKE ? OR tambon LIKE ? OR amphoe LIKE ? OR province LIKE ? OR zipcode LIKE ?)
		ORDER BY updated_at DESC
		LIMIT 12
	`, like, like, like, like, like)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AddressSuggestion, 0)
	for rows.Next() {
		var item AddressSuggestion
		if err := rows.Scan(&item.TempleName, &item.Tambon, &item.Amphoe, &item.Province, &item.Zipcode); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetDashboardSummary computes KPI counts, breakdowns, and a 7-day trend for the dashboard.
func (s *Store) GetDashboardSummary(today string) (DashboardSummary, error) {
	if today == "" {
		today = time.Now().Format("2006-01-02")
	}
	sum := DashboardSummary{
		Today:         today,
		ByPatientType: make([]CountItem, 0),
		ByStayReason:  make([]CountItem, 0),
		DailyTrend:    make([]DailyTrendPoint, 0, 7),
	}

	if err := s.sql.QueryRow(`SELECT COUNT(*) FROM stays WHERE status = 'ACTIVE'`).Scan(&sum.ActiveCount); err != nil {
		return sum, err
	}
	if err := s.sql.QueryRow(`SELECT COUNT(*) FROM stays WHERE status NOT IN ('CANCELLED', 'DELETED') AND checkin_date = ?`, today).Scan(&sum.CheckinTodayCount); err != nil {
		return sum, err
	}
	if err := s.sql.QueryRow(`SELECT COUNT(*) FROM stays WHERE status = 'ACTIVE' AND planned_checkout_date = ?`, today).Scan(&sum.PlannedCheckoutTodayCount); err != nil {
		return sum, err
	}
	if err := s.sql.QueryRow(`SELECT COUNT(*) FROM stays WHERE status = 'ACTIVE' AND planned_checkout_date <> '' AND planned_checkout_date < ?`, today).Scan(&sum.OverdueCount); err != nil {
		return sum, err
	}

	typeRows, err := s.sql.Query(`
		SELECT patient_type, COUNT(*) AS cnt
		FROM stays
		WHERE status = 'ACTIVE'
		GROUP BY patient_type
		ORDER BY cnt DESC, patient_type ASC
	`)
	if err != nil {
		return sum, err
	}
	defer typeRows.Close()
	for typeRows.Next() {
		var item CountItem
		if err := typeRows.Scan(&item.Label, &item.Count); err != nil {
			return sum, err
		}
		sum.ByPatientType = append(sum.ByPatientType, item)
	}
	if err := typeRows.Err(); err != nil {
		return sum, err
	}

	reasonRows, err := s.sql.Query(`
		SELECT stay_reason, COUNT(*) AS cnt
		FROM stays
		WHERE status = 'ACTIVE'
		GROUP BY stay_reason
		ORDER BY cnt DESC, stay_reason ASC
	`)
	if err != nil {
		return sum, err
	}
	defer reasonRows.Close()
	for reasonRows.Next() {
		var item CountItem
		if err := reasonRows.Scan(&item.Label, &item.Count); err != nil {
			return sum, err
		}
		sum.ByStayReason = append(sum.ByStayReason, item)
	}
	if err := reasonRows.Err(); err != nil {
		return sum, err
	}

	baseDate, err := time.Parse("2006-01-02", today)
	if err != nil {
		baseDate = time.Now()
	}
	for i := 6; i >= 0; i-- {
		d := baseDate.AddDate(0, 0, -i).Format("2006-01-02")
		var inCnt, outCnt int
		_ = s.sql.QueryRow(`SELECT COUNT(*) FROM stays WHERE status NOT IN ('CANCELLED', 'DELETED') AND checkin_date = ?`, d).Scan(&inCnt)
		_ = s.sql.QueryRow(`SELECT COUNT(*) FROM stays WHERE status = 'CHECKED_OUT' AND actual_checkout_date = ?`, d).Scan(&outCnt)
		sum.DailyTrend = append(sum.DailyTrend, DailyTrendPoint{
			Date:     d,
			Checkins: inCnt,
			Checkout: outCnt,
		})
	}
	return sum, nil
}

// ListOptions returns dropdown options for a category (or all if empty).
func (s *Store) ListOptions(category string) ([]MasterOption, error) {
	q := `SELECT id, category, label, sort_order FROM master_options`
	var args []any
	if category != "" {
		q += ` WHERE category = ?`
		args = append(args, category)
	}
	q += ` ORDER BY category ASC, sort_order ASC, id ASC`

	rows, err := s.sql.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]MasterOption, 0)
	for rows.Next() {
		var o MasterOption
		if err := rows.Scan(&o.ID, &o.Category, &o.Label, &o.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// AddOption inserts a new dropdown option.
func (s *Store) AddOption(category, label string) error {
	category = strings.TrimSpace(category)
	label = strings.TrimSpace(label)
	if (category != "patient_type" && category != "stay_reason" && category != "title_prefix") || label == "" {
		return fmt.Errorf("invalid category or label")
	}
	_, err := s.sql.Exec(`
		INSERT INTO master_options (category, label, sort_order)
		VALUES (?, ?, COALESCE((SELECT MAX(sort_order)+1 FROM master_options WHERE category = ?), 1))
	`, category, label, category)
	if err == nil {
		_ = s.SyncEncrypted()
	}
	return err
}

// DeleteOption removes a dropdown option by ID.
func (s *Store) DeleteOption(id int64) error {
	_, err := s.sql.Exec(`DELETE FROM master_options WHERE id = ?`, id)
	if err == nil {
		_ = s.SyncEncrypted()
	}
	return err
}

// BackupTo writes a consistent SQLite snapshot using VACUUM INTO.
func (s *Store) BackupTo(destPath string) error {
	_, err := s.sql.Exec(`VACUUM INTO ?`, destPath)
	return err
}

// GetReportSummary computes ward statistics within [fromDate, toDate] inclusive on checkin_date.
func (s *Store) GetReportSummary(fromDate, toDate string) (ReportSummary, error) {
	rep := ReportSummary{
		FromDate:      fromDate,
		ToDate:        toDate,
		ByPatientType: make([]CountItem, 0),
		ByStayReason:  make([]CountItem, 0),
	}

	where := `WHERE 1=1`
	var args []any
	if fromDate != "" {
		where += ` AND checkin_date >= ?`
		args = append(args, fromDate)
	}
	if toDate != "" {
		where += ` AND checkin_date <= ?`
		args = append(args, toDate)
	}

	if err := s.sql.QueryRow(`SELECT COUNT(*) FROM stays `+where+` AND status NOT IN ('CANCELLED', 'DELETED')`, args...).Scan(&rep.TotalStays); err != nil {
		return rep, err
	}
	if err := s.sql.QueryRow(`SELECT COUNT(*) FROM stays `+where+` AND status = 'ACTIVE'`, args...).Scan(&rep.ActiveCount); err != nil {
		return rep, err
	}
	if err := s.sql.QueryRow(`SELECT COUNT(*) FROM stays `+where+` AND status = 'CHECKED_OUT'`, args...).Scan(&rep.CheckedOut); err != nil {
		return rep, err
	}
	if err := s.sql.QueryRow(`SELECT COUNT(*) FROM stays `+where+` AND status = 'CANCELLED'`, args...).Scan(&rep.Cancelled); err != nil {
		return rep, err
	}

	var avg sql.NullFloat64
	_ = s.sql.QueryRow(`
		SELECT AVG(MAX(1, julianday(actual_checkout_date) - julianday(checkin_date)))
		FROM stays `+where+` AND status = 'CHECKED_OUT' AND actual_checkout_date <> ''
	`, args...).Scan(&avg)
	if avg.Valid {
		rep.AvgStayDays = avg.Float64
	}

	typeRows, err := s.sql.Query(`
		SELECT patient_type, COUNT(*) AS cnt
		FROM stays `+where+` AND status NOT IN ('CANCELLED', 'DELETED')
		GROUP BY patient_type
		ORDER BY cnt DESC, patient_type ASC
	`, args...)
	if err != nil {
		return rep, err
	}
	defer typeRows.Close()
	for typeRows.Next() {
		var item CountItem
		if err := typeRows.Scan(&item.Label, &item.Count); err != nil {
			return rep, err
		}
		rep.ByPatientType = append(rep.ByPatientType, item)
	}
	if err := typeRows.Err(); err != nil {
		return rep, err
	}

	reasonRows, err := s.sql.Query(`
		SELECT stay_reason, COUNT(*) AS cnt
		FROM stays `+where+` AND status NOT IN ('CANCELLED', 'DELETED')
		GROUP BY stay_reason
		ORDER BY cnt DESC, stay_reason ASC
	`, args...)
	if err != nil {
		return rep, err
	}
	defer reasonRows.Close()
	for reasonRows.Next() {
		var item CountItem
		if err := reasonRows.Scan(&item.Label, &item.Count); err != nil {
			return rep, err
		}
		rep.ByStayReason = append(rep.ByStayReason, item)
	}
	return rep, reasonRows.Err()
}

// PhoneSearchResult holds quick contact lookup fields for One Search.
type PhoneSearchResult struct {
	HN          string `json:"hn"`
	TitlePrefix string `json:"title_prefix"`
	FullName    string `json:"full_name"`
	Phone       string `json:"phone"`
	Address     string `json:"address"`
	LastCheckin string `json:"last_checkin"`
}

// SearchPatientPhones finds patient phone numbers by HN, first name, last name, or phone.
func (s *Store) SearchPatientPhones(q string) ([]PhoneSearchResult, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []PhoneSearchResult{}, nil
	}
	tokens := strings.Fields(q)
	where := `WHERE 1=1`
	var args []any
	for _, tok := range tokens {
		like := "%" + tok + "%"
		where += ` AND (p.hn LIKE ? OR p.full_name LIKE ? OR (p.title_prefix || ' ' || p.full_name) LIKE ? OR p.phone LIKE ? OR p.address LIKE ?)`
		args = append(args, like, like, like, like, like)
	}

	rows, err := s.sql.Query(`
		SELECT p.hn, p.title_prefix, p.full_name, p.phone, p.address,
		       COALESCE((SELECT MAX(st.checkin_date) FROM stays st WHERE st.hn = p.hn AND st.status <> 'DELETED'), '') AS last_checkin
		FROM patients p
		`+where+`
		ORDER BY CASE WHEN p.phone <> '' THEN 0 ELSE 1 END, last_checkin DESC, p.hn ASC
		LIMIT 15
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PhoneSearchResult, 0)
	for rows.Next() {
		var r PhoneSearchResult
		if err := rows.Scan(&r.HN, &r.TitlePrefix, &r.FullName, &r.Phone, &r.Address, &r.LastCheckin); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListPatientsWithDocCount lists patients for the confidential registry with document and stay counts.
func (s *Store) ListPatientsWithDocCount(q string) ([]PatientVaultSummary, error) {
	query := `
		SELECT
			p.hn, p.title_prefix, p.full_name, p.birth_date, p.gender, p.id_card, p.photo_data,
			p.temple_name, p.tambon, p.amphoe, p.province, p.zipcode, p.address, p.phone, p.updated_at,
			(SELECT COUNT(*) FROM patient_documents d WHERE d.hn = p.hn) AS doc_count,
			(SELECT COUNT(*) FROM stays st WHERE st.hn = p.hn AND st.status <> 'DELETED') AS stay_count
		FROM patients p
		WHERE 1=1
	`
	var args []any
	if qt := strings.TrimSpace(q); qt != "" {
		like := "%" + qt + "%"
		query += ` AND (p.hn LIKE ? OR p.full_name LIKE ? OR p.id_card LIKE ? OR p.address LIKE ? OR p.temple_name LIKE ? OR p.phone LIKE ?)`
		args = append(args, like, like, like, like, like, like)
	}
	query += ` ORDER BY doc_count DESC, p.updated_at DESC, p.hn ASC`

	rows, err := s.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PatientVaultSummary, 0)
	for rows.Next() {
		var item PatientVaultSummary
		if err := rows.Scan(
			&item.HN, &item.TitlePrefix, &item.FullName, &item.BirthDate, &item.Gender, &item.IDCard, &item.PhotoData,
			&item.TempleName, &item.Tambon, &item.Amphoe, &item.Province, &item.Zipcode, &item.Address, &item.Phone, &item.UpdatedAt,
			&item.DocCount, &item.StayCount,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListPatientDocuments returns document metadata (without encrypted payload) for a patient HN.
func (s *Store) ListPatientDocuments(hn string) ([]PatientDocument, error) {
	hn = strings.TrimSpace(strings.ToUpper(hn))
	rows, err := s.sql.Query(`
		SELECT id, hn, doc_type, file_name, mime_type, file_size, note, uploaded_by, created_at
		FROM patient_documents
		WHERE hn = ?
		ORDER BY id DESC
	`, hn)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PatientDocument, 0)
	for rows.Next() {
		var d PatientDocument
		if err := rows.Scan(&d.ID, &d.HN, &d.DocType, &d.FileName, &d.MimeType, &d.FileSize, &d.Note, &d.UploadedBy, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// InsertPatientDocument stores an encrypted document for a patient HN.
func (s *Store) InsertPatientDocument(doc PatientDocument) (int64, error) {
	doc.HN = strings.TrimSpace(strings.ToUpper(doc.HN))
	if doc.HN == "" || strings.TrimSpace(doc.DocType) == "" || len(doc.EncData) == 0 {
		return 0, fmt.Errorf("ข้อมูลเอกสารไม่ครบถ้วน")
	}
	res, err := s.sql.Exec(`
		INSERT INTO patient_documents (hn, doc_type, file_name, mime_type, file_size, enc_data, note, uploaded_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, doc.HN, strings.TrimSpace(doc.DocType), strings.TrimSpace(doc.FileName), strings.TrimSpace(doc.MimeType),
		doc.FileSize, doc.EncData, strings.TrimSpace(doc.Note), doc.UploadedBy, nowISO())
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	_ = s.SyncEncrypted()
	return id, nil
}

// GetPatientDocument fetches a single document including its encrypted bytes.
func (s *Store) GetPatientDocument(id int64) (*PatientDocument, error) {
	var d PatientDocument
	err := s.sql.QueryRow(`
		SELECT id, hn, doc_type, file_name, mime_type, file_size, enc_data, note, uploaded_by, created_at
		FROM patient_documents
		WHERE id = ?
	`, id).Scan(&d.ID, &d.HN, &d.DocType, &d.FileName, &d.MimeType, &d.FileSize, &d.EncData, &d.Note, &d.UploadedBy, &d.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// DeletePatientDocument removes a document by ID.
func (s *Store) DeletePatientDocument(id int64) error {
	res, err := s.sql.Exec(`DELETE FROM patient_documents WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	_ = s.SyncEncrypted()
	return nil
}
