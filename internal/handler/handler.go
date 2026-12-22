package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"motel/internal/config"
	"motel/internal/crypto"
	"motel/internal/db"
	"motel/internal/his"
	"motel/internal/syncer"
	"motel/internal/thaiaddr"
	"motel/internal/updater"
)

const sessionCookieName = "motel_session"

// Server wires HTTP routes to SQLite storage, HIS client, and embedded web assets.
type Server struct {
	store           *db.Store
	sessions        *his.SessionStore
	webFS           fs.FS
	cfg             config.Config
	broker          *EventBroker
	loginTpl        *template.Template
	indexTpl        *template.Template
	printConfirmTpl *template.Template
	printParcelTpl  *template.Template
	printReportTpl  *template.Template
	reportViewTpl   *template.Template
	updateMu        sync.Mutex
	cachedUpdate    *updater.Status
	cachedUpdateAt  time.Time
	updateRunning   bool
	syncer          *syncer.Syncer
}

// NewServer constructs an HTTP Server with parsed HTML templates.
func NewServer(store *db.Store, sessions *his.SessionStore, webFS fs.FS, cfg config.Config) (*Server, error) {
	loginTpl, err := template.ParseFS(webFS, "login.html")
	if err != nil {
		return nil, fmt.Errorf("parse login.html: %w", err)
	}
	indexTpl, err := template.ParseFS(webFS, "index.html")
	if err != nil {
		return nil, fmt.Errorf("parse index.html: %w", err)
	}
	printConfirmTpl, err := template.ParseFS(webFS, "print_confirm.html")
	if err != nil {
		return nil, fmt.Errorf("parse print_confirm.html: %w", err)
	}
	printParcelTpl, err := template.ParseFS(webFS, "print_parcel.html")
	if err != nil {
		return nil, fmt.Errorf("parse print_parcel.html: %w", err)
	}
	printReportTpl, err := template.ParseFS(webFS, "print_report.html")
	if err != nil {
		return nil, fmt.Errorf("parse print_report.html: %w", err)
	}
	reportViewTpl, err := template.ParseFS(webFS, "report_view.html")
	if err != nil {
		return nil, fmt.Errorf("parse report_view.html: %w", err)
	}
	srv := &Server{
		store:           store,
		sessions:        sessions,
		webFS:           webFS,
		cfg:             cfg,
		broker:          NewEventBroker(cfg.AppVersion),
		loginTpl:        loginTpl,
		indexTpl:        indexTpl,
		printConfirmTpl: printConfirmTpl,
		printParcelTpl:  printParcelTpl,
		printReportTpl:  printReportTpl,
		reportViewTpl:   reportViewTpl,
	}
	srv.syncer = syncer.New(store, crypto.DeriveKey(cfg.BackupUser, cfg.BackupPass), cfg.Port, cfg.DefaultSyncURL, func() {
		srv.broker.Publish("stays_updated")
		srv.broker.Publish("options_updated")
		srv.broker.Publish("vault_updated")
	})
	srv.syncer.Start(context.Background())
	return srv, nil
}

// Routes registers all page, static, print, and API handlers on a ServeMux.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	staticSub, _ := fs.Sub(s.webFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticSub))))

	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("POST /login", s.handleLoginSubmit)
	mux.HandleFunc("POST /logout", s.handleLogout)

	mux.HandleFunc("GET /", s.requirePageAuth(s.handleIndex))
	mux.HandleFunc("GET /print/confirm/{id}", s.requirePageAuth(s.handlePrintConfirm))
	mux.HandleFunc("GET /print/parcel/{id}", s.requirePageAuth(s.handlePrintParcel))
	mux.HandleFunc("GET /print/report", s.requirePageAuth(s.handlePrintReport))
	mux.HandleFunc("GET /report/view", s.requirePageAuth(s.handleReportView))

	mux.HandleFunc("GET /api/patient-lookup", s.requireAPIAuth(s.handlePatientLookup))
	mux.HandleFunc("GET /api/phone-search", s.requireAPIAuth(s.handlePhoneSearch))
	mux.HandleFunc("GET /api/events", s.requireAPIAuth(s.handleEvents))
	mux.HandleFunc("GET /api/address-suggest", s.requireAPIAuth(s.handleAddressSuggest))
	mux.HandleFunc("GET /api/dashboard", s.requireAPIAuth(s.handleDashboard))
	mux.HandleFunc("GET /api/report", s.requireAPIAuth(s.handleReport))
	mux.HandleFunc("GET /api/stays", s.requireAPIAuth(s.handleListStays))
	mux.HandleFunc("POST /api/stays", s.requireAPIAuth(s.handleCreateStay))
	mux.HandleFunc("PUT /api/stays/{id}", s.requireAPIAuth(s.handleUpdateStay))
	mux.HandleFunc("POST /api/stays/{id}/checkout", s.requireAPIAuth(s.handleCheckoutStay))
	mux.HandleFunc("POST /api/stays/{id}/cancel", s.requireAPIAuth(s.handleCancelStay))
	mux.HandleFunc("POST /api/stays/{id}/delete", s.requireAPIAuth(s.handleDeleteStay))

	mux.HandleFunc("GET /api/options", s.requireAPIAuth(s.handleListOptions))
	mux.HandleFunc("POST /api/options", s.requireRole("admin", s.handleAddOption))
	mux.HandleFunc("DELETE /api/options/{id}", s.requireRole("admin", s.handleDeleteOption))

	mux.HandleFunc("POST /api/backup/list", s.requireRole("admin", s.handleBackupList))
	mux.HandleFunc("POST /api/backup/create", s.requireRole("admin", s.handleBackupCreate))
	mux.HandleFunc("POST /api/backup/restore", s.requireRole("admin", s.handleBackupRestore))
	mux.HandleFunc("POST /api/backup/download", s.requireRole("admin", s.handleBackupDownload))
	mux.HandleFunc("POST /api/backup/export-csv", s.requireRole("admin", s.handleBackupExportCSV))
	mux.HandleFunc("POST /api/backup/export-json", s.requireRole("admin", s.handleBackupExportJSON))

	mux.HandleFunc("POST /api/vault/patients", s.requireRole("super", s.handleVaultPatients))
	mux.HandleFunc("POST /api/vault/docs/list", s.requireRole("super", s.handleVaultDocsList))
	mux.HandleFunc("POST /api/vault/docs/upload", s.requireRole("super", s.handleVaultDocsUpload))
	mux.HandleFunc("POST /api/vault/docs/view", s.requireRole("super", s.handleVaultDocsView))
	mux.HandleFunc("POST /api/vault/docs/delete", s.requireRole("super", s.handleVaultDocsDelete))

	mux.HandleFunc("GET /api/users", s.requireRole("admin", s.handleListUsers))
	mux.HandleFunc("POST /api/users", s.requireRole("admin", s.handleSaveUser))
	mux.HandleFunc("PUT /api/users/{username}/role", s.requireRole("admin", s.handleUpdateUserRole))
	mux.HandleFunc("PUT /api/users/{username}/status", s.requireRole("admin", s.handleSetUserStatus))
	mux.HandleFunc("DELETE /api/users/{username}", s.requireRole("admin", s.handleDeleteUser))

	mux.HandleFunc("GET /api/update/status", s.requireAPIAuth(s.handleUpdateStatus))
	mux.HandleFunc("POST /api/update/check", s.requireAPIAuth(s.handleUpdateCheck))
	mux.HandleFunc("POST /api/update/apply", s.requireAPIAuth(s.handleUpdateApply))

	mux.HandleFunc("GET /api/admin/deleted-stays", s.requireRole("admin", s.handleListDeletedStays))
	mux.HandleFunc("POST /api/admin/deleted-stays/{id}/restore", s.requireRole("admin", s.handleRestoreDeletedStay))
	mux.HandleFunc("DELETE /api/admin/deleted-stays/{id}/purge", s.requireRole("admin", s.handlePurgeDeletedStay))
	mux.HandleFunc("POST /api/admin/force-resync", s.requireRole("admin", s.handleForceResync))
	mux.HandleFunc("POST /api/admin/force-logout-all", s.requireRole("admin", s.handleForceLogoutAll))

	mux.HandleFunc("GET /api/sync/status", s.requireRole("admin", s.handleSyncStatus))
	mux.HandleFunc("POST /api/sync/config", s.requireRole("admin", s.handleSyncConfig))
	mux.HandleFunc("POST /api/sync/now", s.requireRole("admin", s.handleSyncNow))
	mux.HandleFunc("POST /api/sync/activity", s.requireAPIAuth(s.handleSyncActivity))
	mux.HandleFunc("GET /api/sync/gas-script", s.requireRole("admin", s.handleSyncGasScript))

	return mux
}

func (s *Server) currentSession(r *http.Request) *his.UserSession {
	c, err := r.Cookie(sessionCookieName)
	if err != nil {
		return nil
	}
	return s.sessions.Get(c.Value)
}

func (s *Server) requirePageAuth(next func(http.ResponseWriter, *http.Request, *his.UserSession)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			// exact root match
		} else if !strings.HasPrefix(r.URL.Path, "/print/") && !strings.HasPrefix(r.URL.Path, "/report/") {
			http.NotFound(w, r)
			return
		}
		sess := s.currentSession(r)
		if sess == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r, sess)
	}
}

func (s *Server) requireAPIAuth(next func(http.ResponseWriter, *http.Request, *his.UserSession)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess := s.currentSession(r)
		if sess == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"ok":    false,
				"error": his.ErrSessionExpired.Error(),
			})
			return
		}
		next(w, r, sess)
	}
}

func (s *Server) requireRole(minRole string, next func(http.ResponseWriter, *http.Request, *his.UserSession)) http.HandlerFunc {
	return s.requireAPIAuth(func(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
		if db.RoleLevel(sess.Role) < db.RoleLevel(minRole) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"ok":    false,
				"error": "บัญชีของคุณไม่มีสิทธิ์เข้าถึงเมนูนี้",
			})
			return
		}
		next(w, r, sess)
	})
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if s.currentSession(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.loginTpl.Execute(w, map[string]any{"Error": "", "AppVersion": s.cfg.AppVersion})
}

func (s *Server) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = s.loginTpl.Execute(w, map[string]any{"Error": "ข้อมูลฟอร์มไม่ถูกต้อง", "AppVersion": s.cfg.AppVersion})
		return
	}
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")

	userRec, uErr := s.store.GetUser(username)
	if uErr == nil && userRec != nil && !userRec.IsActive {
		w.WriteHeader(http.StatusUnauthorized)
		_ = s.loginTpl.Execute(w, map[string]any{
			"Error":      "ระบบลงชื่อเข้าใช้ของคุณไม่ตรงกัน",
			"Username":   username,
			"AppVersion": s.cfg.AppVersion,
		})
		return
	}

	var sess *his.UserSession
	var err error
	if uErr == nil && userRec != nil && userRec.PasswordHash != "" {
		if !userRec.VerifyPassword(password) {
			err = his.ErrInvalidCredentials
		} else {
			sess, err = s.sessions.CreateLocalSession(userRec.Username, userRec.Role)
		}
	} else {
		sess, err = s.sessions.Login(username, password)
		if err == nil {
			if userRec != nil {
				sess.Role = userRec.Role
			} else {
				sess.Role = "user"
				_ = s.store.UpsertUser(username, "", "user", "", true)
			}
		}
	}
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		_ = s.loginTpl.Execute(w, map[string]any{
			"Error":      err.Error(),
			"Username":   username,
			"AppVersion": s.cfg.AppVersion,
		})
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sess.Token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil {
		s.sessions.Delete(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func roleLabel(role string) string {
	switch db.NormalizeRole(role) {
	case "admin":
		return "Admin"
	case "super":
		return "Super User"
	default:
		return "User"
	}
}

func (s *Server) handleIndex(w http.ResponseWriter, _ *http.Request, sess *his.UserSession) {
	today := time.Now().Format("2006-01-02")
	role := db.NormalizeRole(sess.Role)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.indexTpl.Execute(w, map[string]any{
		"Username":   sess.Username,
		"Role":       role,
		"RoleLabel":  roleLabel(role),
		"IsSuper":    db.RoleLevel(role) >= db.RoleLevel("super"),
		"IsAdmin":    db.RoleLevel(role) >= db.RoleLevel("admin"),
		"Today":      today,
		"TodayThai":  formatThaiDateBE(today),
		"AppVersion": s.cfg.AppVersion,
	})
}

func formatThaiDateTimeBE(t time.Time) string {
	return fmt.Sprintf("%02d-%02d-%d %02d:%02d", t.Day(), int(t.Month()), t.Year()+543, t.Hour(), t.Minute())
}

func (s *Server) handlePrintConfirm(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "รหัสรายการไม่ถูกต้อง", http.StatusBadRequest)
		return
	}
	st, err := s.store.GetStayByID(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if st == nil {
		http.NotFound(w, r)
		return
	}
	_, _, ageText := his.CalculateAge(st.BirthDate, time.Now())
	displayName := formatDisplayName(st.TitlePrefix, st.FullName)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.printConfirmTpl.Execute(w, map[string]any{
		"Stay":            st,
		"DisplayName":     displayName,
		"BirthDateThai":   formatThaiDateBE(st.BirthDate),
		"CheckinThai":     formatThaiDateBE(st.CheckinDate),
		"PlannedOutThai":  formatThaiDateBE(st.PlannedCheckoutDate),
		"PhotoURL":        template.URL(st.PhotoData),
		"AgeText":         ageText,
		"PrintedAt":       formatThaiDateTimeBE(time.Now()),
	})
}

func formatThaiDateBE(iso string) string {
	iso = strings.TrimSpace(iso)
	parts := strings.Split(iso, "-")
	if len(parts) != 3 {
		return iso
	}
	y, err := strconv.Atoi(parts[0])
	if err != nil || y <= 1900 {
		return iso
	}
	return fmt.Sprintf("%s-%s-%d", parts[2], parts[1], y+543)
}

func (s *Server) handlePrintParcel(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "รหัสรายการไม่ถูกต้อง", http.StatusBadRequest)
		return
	}
	st, err := s.store.GetStayByID(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if st == nil {
		http.NotFound(w, r)
		return
	}

	recipientName := strings.TrimSpace(st.FullName)
	if st.TitlePrefix != "" && !strings.HasPrefix(recipientName, st.TitlePrefix) {
		recipientName = st.TitlePrefix + " " + recipientName
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.printParcelTpl.Execute(w, map[string]any{
		"Stay":          st,
		"RecipientName": recipientName,
		"PrintedAt":     formatThaiDateTimeBE(time.Now()),
	})
}

func (s *Server) handlePatientLookup(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
	hn := strings.TrimSpace(strings.ToUpper(r.URL.Query().Get("hn")))
	if hn == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "กรุณาระบุเลข HN"})
		return
	}

	localPatient, err := s.store.GetPatientByHN(hn)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	activeStay, err := s.store.GetActiveStayByHN(hn)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	hisPatient, hisErr := s.sessions.LookupPatient(sess, hn)
	if errors.Is(hisErr, his.ErrSessionExpired) {
		s.sessions.Delete(sess.Token)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": hisErr.Error()})
		return
	}

	if hisPatient == nil && localPatient == nil {
		msg := "ไม่พบข้อมูล HN นี้ใน HIS"
		if hisErr != nil && !errors.Is(hisErr, his.ErrPatientNotFound) {
			msg = hisErr.Error()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"found": false,
			"error": msg,
		})
		return
	}

	merged := map[string]any{
		"hn":           hn,
		"title_prefix": "",
		"full_name":    "",
		"birth_date":   "",
		"gender":       "",
		"age_text":     "",
		"id_card":      "",
		"photo_data":   "",
		"temple_name":  "",
		"tambon":       "",
		"amphoe":       "",
		"province":     "",
		"zipcode":      "",
		"address":      "",
		"phone":        "",
		"source":       "local",
	}

	if localPatient != nil {
		merged["title_prefix"] = localPatient.TitlePrefix
		merged["full_name"] = localPatient.FullName
		merged["birth_date"] = localPatient.BirthDate
		merged["gender"] = localPatient.Gender
		merged["id_card"] = localPatient.IDCard
		merged["photo_data"] = localPatient.PhotoData
		merged["temple_name"] = localPatient.TempleName
		merged["tambon"] = localPatient.Tambon
		merged["amphoe"] = localPatient.Amphoe
		merged["province"] = localPatient.Province
		merged["zipcode"] = localPatient.Zipcode
		merged["address"] = localPatient.Address
		merged["phone"] = localPatient.Phone
		_, _, ageText := his.CalculateAge(localPatient.BirthDate, time.Now())
		merged["age_text"] = ageText
	}

	if hisPatient != nil {
		merged["source"] = "his"
		merged["hn"] = hisPatient.HN
		if merged["title_prefix"] == "" {
			merged["title_prefix"] = hisPatient.TitlePrefix
		}
		if hisPatient.CleanName != "" {
			merged["full_name"] = hisPatient.CleanName
		} else {
			merged["full_name"] = hisPatient.Name
		}
		merged["birth_date"] = hisPatient.BirthDate
		merged["gender"] = hisPatient.Gender
		merged["age_text"] = hisPatient.AgeText
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"found":       true,
		"patient":     merged,
		"active_stay": activeStay,
		"his_warning": func() string {
			if hisPatient == nil && hisErr != nil {
				return hisErr.Error()
			}
			return ""
		}(),
	})
}

func (s *Server) handlePhoneSearch(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	rows, err := s.store.SearchPatientPhones(q)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	type outItem struct {
		HN              string `json:"hn"`
		DisplayName     string `json:"display_name"`
		Phone           string `json:"phone"`
		Address         string `json:"address"`
		LastCheckinThai string `json:"last_checkin_thai"`
	}
	out := make([]outItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, outItem{
			HN:              row.HN,
			DisplayName:     formatDisplayName(row.TitlePrefix, row.FullName),
			Phone:           row.Phone,
			Address:         row.Address,
			LastCheckinThai: formatThaiDateBE(row.LastCheckin),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": out})
}

func (s *Server) handleAddressSuggest(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "suggestions": []any{}})
		return
	}

	saved, err := s.store.SuggestSavedAddresses(q)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	builtin := thaiaddr.SearchBuiltin(q)

	seen := make(map[string]bool)
	merged := make([]db.AddressSuggestion, 0, len(saved)+len(builtin))
	addUnique := func(item db.AddressSuggestion) {
		key := item.TempleName + "|" + item.Tambon + "|" + item.Amphoe + "|" + item.Province + "|" + item.Zipcode
		if seen[key] {
			return
		}
		seen[key] = true
		merged = append(merged, item)
	}
	for _, it := range saved {
		addUnique(it)
	}
	for _, it := range builtin {
		addUnique(it)
	}
	if len(merged) > 15 {
		merged = merged[:15]
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "suggestions": merged})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	s.broker.serveSSE(w, r)
}

func (s *Server) handleDashboard(w http.ResponseWriter, _ *http.Request, _ *his.UserSession) {
	today := time.Now().Format("2006-01-02")
	sum, err := s.store.GetDashboardSummary(today)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "summary": sum})
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	rep, err := s.store.GetReportSummary(from, to)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "report": rep})
}

func (s *Server) handlePrintReport(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	label := strings.TrimSpace(r.URL.Query().Get("label"))
	if label == "" {
		if from != "" || to != "" {
			label = fmt.Sprintf("ช่วงวันที่ %s ถึง %s", from, to)
		} else {
			label = "ทั้งหมด"
		}
	}

	rep, err := s.store.GetReportSummary(from, to)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	stays, err := s.store.ListStays(db.StayFilter{
		Status:   "ALL",
		FromDate: from,
		ToDate:   to,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.printReportTpl.Execute(w, map[string]any{
		"Report":      rep,
		"Stays":       enrichStays(stays),
		"PeriodLabel": label,
		"AvgDaysText": fmt.Sprintf("%.1f", rep.AvgStayDays),
		"Username":    sess.Username,
		"PrintedAt":   formatThaiDateTimeBE(time.Now()),
	})
}

func (s *Server) handleReportView(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	label := strings.TrimSpace(r.URL.Query().Get("label"))
	if label == "" {
		if from != "" || to != "" {
			label = fmt.Sprintf("ช่วงวันที่ %s ถึง %s", formatThaiDateBE(from), formatThaiDateBE(to))
		} else {
			label = "ทั้งหมด"
		}
	}

	rep, err := s.store.GetReportSummary(from, to)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	stays, err := s.store.ListStays(db.StayFilter{
		Status:   "ALL",
		FromDate: from,
		ToDate:   to,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	typeJSON, _ := json.Marshal(rep.ByPatientType)
	reasonJSON, _ := json.Marshal(rep.ByStayReason)
	printURL := fmt.Sprintf("/print/report?from=%s&to=%s&label=%s",
		url.QueryEscape(from), url.QueryEscape(to), url.QueryEscape(label))

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.reportViewTpl.Execute(w, map[string]any{
		"Report":         rep,
		"Stays":          enrichStays(stays),
		"PeriodLabel":    label,
		"AvgDaysText":    fmt.Sprintf("%.1f", rep.AvgStayDays),
		"PrintedAt":      formatThaiDateTimeBE(time.Now()),
		"PrintURL":       printURL,
		"TypeDataJSON":   template.JS(typeJSON),
		"ReasonDataJSON": template.JS(reasonJSON),
	})
}

type stayWithAge struct {
	db.Stay
	DisplayName     string `json:"display_name"`
	AgeText         string `json:"age_text"`
	CheckinThai     string `json:"checkin_thai"`
	PlannedOutThai  string `json:"planned_out_thai"`
	ActualOutThai   string `json:"actual_out_thai"`
	IsOverdue       bool   `json:"is_overdue"`
}

func formatDisplayName(prefix, fullName string) string {
	p := strings.TrimSpace(prefix)
	n := strings.TrimSpace(fullName)
	if p != "" && n != "" {
		if strings.HasPrefix(n, p) {
			return n
		}
		return p + " " + n
	}
	if n != "" {
		return n
	}
	return p
}

func enrichStays(stays []db.Stay) []stayWithAge {
	now := time.Now()
	today := now.Format("2006-01-02")
	out := make([]stayWithAge, 0, len(stays))
	for _, st := range stays {
		_, _, ageText := his.CalculateAge(st.BirthDate, now)
		overdue := st.Status == "ACTIVE" && st.PlannedCheckoutDate != "" && st.PlannedCheckoutDate < today
		out = append(out, stayWithAge{
			Stay:           st,
			DisplayName:    formatDisplayName(st.TitlePrefix, st.FullName),
			AgeText:        ageText,
			CheckinThai:    formatThaiDateBE(st.CheckinDate),
			PlannedOutThai: formatThaiDateBE(st.PlannedCheckoutDate),
			ActualOutThai:  formatThaiDateBE(st.ActualCheckoutDate),
			IsOverdue:      overdue,
		})
	}
	return out
}

func parseStayFilter(r *http.Request) db.StayFilter {
	q := r.URL.Query()
	return db.StayFilter{
		Status:      strings.TrimSpace(q.Get("status")),
		Query:       strings.TrimSpace(q.Get("q")),
		FromDate:    strings.TrimSpace(q.Get("from")),
		ToDate:      strings.TrimSpace(q.Get("to")),
		PatientType: strings.TrimSpace(q.Get("patient_type")),
		StayReason:  strings.TrimSpace(q.Get("stay_reason")),
	}
}

func (s *Server) handleListStays(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	stays, err := s.store.ListStays(parseStayFilter(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "stays": enrichStays(stays)})
}

type stayPayload struct {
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
}

func (s *Server) handleCreateStay(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
	var p stayPayload
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รูปแบบ JSON ไม่ถูกต้อง"})
		return
	}
	patient := db.Patient{
		HN:          p.HN,
		TitlePrefix: p.TitlePrefix,
		FullName:    p.FullName,
		BirthDate:   p.BirthDate,
		Gender:      p.Gender,
		IDCard:      p.IDCard,
		PhotoData:   p.PhotoData,
		TempleName:  p.TempleName,
		Tambon:      p.Tambon,
		Amphoe:      p.Amphoe,
		Province:    p.Province,
		Zipcode:     p.Zipcode,
		Address:     p.Address,
		Phone:       p.Phone,
	}
	stay := db.Stay{
		HN:                  p.HN,
		CheckinDate:         p.CheckinDate,
		PlannedCheckoutDate: p.PlannedCheckoutDate,
		PatientType:         p.PatientType,
		StayReason:          p.StayReason,
		StayDetail:          p.StayDetail,
		BedNo:               p.BedNo,
		Status:              "ACTIVE",
		CreatedBy:           sess.Username,
	}
	id, err := s.store.CreateStay(patient, stay)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastChange("stays_updated")
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "id": id})
}

func (s *Server) handleUpdateStay(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รหัสรายการไม่ถูกต้อง"})
		return
	}
	var p stayPayload
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รูปแบบ JSON ไม่ถูกต้อง"})
		return
	}
	if p.Status == "" {
		p.Status = "ACTIVE"
	}
	patient := db.Patient{
		HN:          p.HN,
		TitlePrefix: p.TitlePrefix,
		FullName:    p.FullName,
		BirthDate:   p.BirthDate,
		Gender:      p.Gender,
		IDCard:      p.IDCard,
		PhotoData:   p.PhotoData,
		TempleName:  p.TempleName,
		Tambon:      p.Tambon,
		Amphoe:      p.Amphoe,
		Province:    p.Province,
		Zipcode:     p.Zipcode,
		Address:     p.Address,
		Phone:       p.Phone,
	}
	stay := db.Stay{
		ID:                  id,
		HN:                  p.HN,
		CheckinDate:         p.CheckinDate,
		PlannedCheckoutDate: p.PlannedCheckoutDate,
		ActualCheckoutDate:  p.ActualCheckoutDate,
		PatientType:         p.PatientType,
		StayReason:          p.StayReason,
		StayDetail:          p.StayDetail,
		BedNo:               p.BedNo,
		Status:              p.Status,
		Version:             p.Version,
		UpdatedBy:           sess.Username,
	}
	if err := s.store.UpdateStay(patient, stay); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastChange("stays_updated")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleCheckoutStay(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รหัสรายการไม่ถูกต้อง"})
		return
	}
	var body struct {
		ActualCheckoutDate string `json:"actual_checkout_date"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if err := s.store.CheckoutStay(id, body.ActualCheckoutDate, sess.Username); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastChange("stays_updated")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleCancelStay(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รหัสรายการไม่ถูกต้อง"})
		return
	}
	if err := s.store.CancelStay(id, sess.Username); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastChange("stays_updated")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteStay(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รหัสรายการไม่ถูกต้อง"})
		return
	}
	if err := s.store.DeleteStay(id, sess.Username); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastChange("stays_updated")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListOptions(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	cat := strings.TrimSpace(r.URL.Query().Get("category"))
	opts, err := s.store.ListOptions(cat)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "options": opts})
}

func (s *Server) handleAddOption(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	var body struct {
		Category string `json:"category"`
		Label    string `json:"label"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รูปแบบ JSON ไม่ถูกต้อง"})
		return
	}
	if err := s.store.AddOption(body.Category, body.Label); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastChange("options_updated")
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true})
}

func (s *Server) handleDeleteOption(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รหัสไม่ถูกต้อง"})
		return
	}
	if err := s.store.DeleteOption(id); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastChange("options_updated")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) backupKey() []byte {
	return crypto.DeriveKey(s.cfg.BackupUser, s.cfg.BackupPass)
}

func (s *Server) handleBackupExportCSV(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	stays, err := s.store.ListStays(db.StayFilter{Status: "ALL"})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	enriched := enrichStays(stays)

	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})

	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{
		"ID", "HN", "เลขบัตร/Passport", "คำนำหน้า/สมณศักดิ์", "ชื่อ-สกุล", "วันเกิด (พ.ศ.)", "อายุ", "เพศ",
		"วัด/ที่อยู่", "ตำบล", "อำเภอ", "จังหวัด", "รหัสไปรษณีย์", "ที่อยู่รวม", "เบอร์โทร",
		"เตียง/โซน", "ประเภทผู้ป่วย", "ฝากนอนเพื่อรอ", "รายละเอียดเพิ่มเติม",
		"เข้าพักวันที่ (พ.ศ.)", "จะออกวันที่ (พ.ศ.)", "ออกจริงวันที่ (พ.ศ.)", "สถานะ", "ผู้บันทึก",
	})
	for _, st := range enriched {
		_ = cw.Write([]string{
			strconv.FormatInt(st.ID, 10),
			st.HN,
			st.IDCard,
			st.TitlePrefix,
			st.FullName,
			formatThaiDateBE(st.BirthDate),
			st.AgeText,
			st.Gender,
			st.TempleName,
			st.Tambon,
			st.Amphoe,
			st.Province,
			st.Zipcode,
			st.Address,
			st.Phone,
			st.BedNo,
			st.PatientType,
			st.StayReason,
			st.StayDetail,
			st.CheckinThai,
			st.PlannedOutThai,
			st.ActualOutThai,
			st.Status,
			st.CreatedBy,
		})
	}
	cw.Flush()

	filename := fmt.Sprintf("monk_stay_%s.csv", time.Now().Format("20060102_1504"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) handleBackupExportJSON(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	stays, err := s.store.ListStays(db.StayFilter{Status: "ALL"})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	filename := fmt.Sprintf("monk_stay_%s.json", time.Now().Format("20060102_1504"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(map[string]any{
		"exported_at": formatThaiDateTimeBE(time.Now()),
		"total":       len(stays),
		"stays":       enrichStays(stays),
	})
}

func (s *Server) verifyBackupAuth(user, pass string) bool {
	uHash := sha256.Sum256([]byte(strings.TrimSpace(user)))
	wantU := sha256.Sum256([]byte(s.cfg.BackupUser))
	pHash := sha256.Sum256([]byte(pass))
	wantP := sha256.Sum256([]byte(s.cfg.BackupPass))
	uOK := subtle.ConstantTimeCompare(uHash[:], wantU[:]) == 1
	pOK := subtle.ConstantTimeCompare(pHash[:], wantP[:]) == 1
	return uOK && pOK
}

type backupAuthBody struct {
	BackupUser string `json:"backup_user"`
	BackupPass string `json:"backup_pass"`
	Filename   string `json:"filename"`
}

type backupFileInfo struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
}

func (s *Server) ensureBackupDir() (string, error) {
	dir := s.cfg.BackupDir
	if dir == "" {
		dir = "Backup"
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return dir, nil
}

func (s *Server) handleBackupList(w http.ResponseWriter, _ *http.Request, _ *his.UserSession) {
	dir, err := s.ensureBackupDir()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	files := make([]backupFileInfo, 0)
	for _, e := range entries {
		lower := strings.ToLower(e.Name())
		if e.IsDir() || (!strings.HasSuffix(lower, ".enc") && !strings.HasSuffix(lower, ".db")) {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, backupFileInfo{
				Name:    e.Name(),
				Size:    info.Size(),
				ModTime: formatThaiDateTimeBE(info.ModTime()),
			})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name > files[j].Name })
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dir": dir, "files": files})
}

func (s *Server) handleBackupCreate(w http.ResponseWriter, _ *http.Request, _ *his.UserSession) {
	dir, err := s.ensureBackupDir()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	filename := fmt.Sprintf("monk_stay_%s.enc", time.Now().Format("20060102_150405"))
	dest := filepath.Join(dir, filename)
	if err := s.store.BackupEncryptedTo(dest, s.backupKey()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "filename": filename, "dir": dir})
}

func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รูปแบบคำขอไม่ถูกต้อง"})
		return
	}

	mode := strings.ToLower(strings.TrimSpace(r.FormValue("mode")))
	if mode != "insert" && mode != "replace" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "กรุณาเลือกโหมด insert หรือ replace"})
		return
	}

	dir, err := s.ensureBackupDir()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	var srcPath string
	var cleanupTemp string
	if file, _, err := r.FormFile("file"); err == nil {
		defer file.Close()
		tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("monk_restore_%d.db", time.Now().UnixNano()))
		out, err := os.Create(tmpPath)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		_, copyErr := io.Copy(out, file)
		out.Close()
		if copyErr != nil {
			os.Remove(tmpPath)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": copyErr.Error()})
			return
		}
		srcPath = tmpPath
		cleanupTemp = tmpPath
	} else {
		fname := filepath.Base(strings.TrimSpace(r.FormValue("filename")))
		lower := strings.ToLower(fname)
		if fname == "" || fname == "." || (!strings.HasSuffix(lower, ".enc") && !strings.HasSuffix(lower, ".db")) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "กรุณาเลือกไฟล์ใน Folder Backup หรืออัปโหลดไฟล์ .enc / .db"})
			return
		}
		srcPath = filepath.Join(dir, fname)
	}
	if cleanupTemp != "" {
		defer os.Remove(cleanupTemp)
	}

	if _, err := os.Stat(srcPath); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "ไม่พบไฟล์สำรองที่ระบุ"})
		return
	}

	// Safety snapshot before replacing all existing records.
	var safetyFile string
	if mode == "replace" {
		safetyFile = fmt.Sprintf("pre_replace_%s.enc", time.Now().Format("20060102_150405"))
		_ = s.store.BackupEncryptedTo(filepath.Join(dir, safetyFile), s.backupKey())
	}

	result, err := s.store.RestoreFromFile(srcPath, mode, s.backupKey())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastChange("stays_updated")
	s.broadcastChange("options_updated")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"result":      result,
		"safety_file": safetyFile,
	})
}

func (s *Server) handleBackupDownload(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	var body backupAuthBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	dir, err := s.ensureBackupDir()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	fname := filepath.Base(strings.TrimSpace(body.Filename))
	data, err := os.ReadFile(filepath.Join(dir, fname))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
	_, _ = w.Write(data)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type vaultAuthBody struct {
	BackupUser string `json:"backup_user"`
	BackupPass string `json:"backup_pass"`
	Query      string `json:"q"`
	HN         string `json:"hn"`
	DocID      int64  `json:"doc_id"`
}

func (s *Server) handleVaultPatients(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	var body vaultAuthBody
	_ = json.NewDecoder(r.Body).Decode(&body)
	list, err := s.store.ListPatientsWithDocCount(body.Query)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	type vaultPatientOut struct {
		db.PatientVaultSummary
		DisplayName   string `json:"display_name"`
		BirthDateThai string `json:"birth_date_thai"`
		AgeText       string `json:"age_text"`
	}
	now := time.Now()
	out := make([]vaultPatientOut, 0, len(list))
	for _, p := range list {
		_, _, ageText := his.CalculateAge(p.BirthDate, now)
		out = append(out, vaultPatientOut{
			PatientVaultSummary: p,
			DisplayName:         formatDisplayName(p.TitlePrefix, p.FullName),
			BirthDateThai:       formatThaiDateBE(p.BirthDate),
			AgeText:             ageText,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "patients": out})
}

func (s *Server) handleVaultDocsList(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	var body vaultAuthBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รูปแบบคำขอไม่ถูกต้อง"})
		return
	}
	docs, err := s.store.ListPatientDocuments(body.HN)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	for i := range docs {
		if t, err := time.Parse("2006-01-02 15:04:05", docs[i].CreatedAt); err == nil {
			docs[i].CreatedAt = formatThaiDateTimeBE(t)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "docs": docs})
}

func (s *Server) handleVaultDocsUpload(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "ไฟล์มีขนาดใหญ่เกินไปหรือไม่ถูกต้อง"})
		return
	}
	hn := strings.TrimSpace(strings.ToUpper(r.FormValue("hn")))
	docType := strings.TrimSpace(r.FormValue("doc_type"))
	note := strings.TrimSpace(r.FormValue("note"))

	headers := r.MultipartForm.File["file"]
	if len(headers) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "กรุณาเลือกไฟล์เอกสาร (PDF, JPG, PNG)"})
		return
	}

	uploadedIDs := make([]int64, 0, len(headers))
	for _, header := range headers {
		ext := strings.ToLower(filepath.Ext(header.Filename))
		var mimeType string
		switch ext {
		case ".pdf":
			mimeType = "application/pdf"
		case ".jpg", ".jpeg":
			mimeType = "image/jpeg"
		case ".png":
			mimeType = "image/png"
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": fmt.Sprintf("ไฟล์ %s ไม่รองรับ (รองรับเฉพาะ PDF, JPG, JPEG, PNG)", header.Filename)})
			return
		}

		f, err := header.Open()
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "ไม่สามารถเปิดอ่านไฟล์ได้"})
			return
		}
		raw, readErr := io.ReadAll(io.LimitReader(f, 16<<20))
		f.Close()
		if readErr != nil || len(raw) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": fmt.Sprintf("ไม่สามารถอ่านไฟล์ %s ได้", header.Filename)})
			return
		}

		enc, err := crypto.EncryptBytes(raw, s.backupKey())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}

		id, err := s.store.InsertPatientDocument(db.PatientDocument{
			HN:         hn,
			DocType:    docType,
			FileName:   filepath.Base(header.Filename),
			MimeType:   mimeType,
			FileSize:   int64(len(raw)),
			EncData:    enc,
			Note:       note,
			UploadedBy: sess.Username,
		})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		uploadedIDs = append(uploadedIDs, id)
	}

	s.broadcastChange("vault_updated")
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "uploaded": len(uploadedIDs), "ids": uploadedIDs})
}

func (s *Server) handleVaultDocsView(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	var body vaultAuthBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	doc, err := s.store.GetPatientDocument(body.DocID)
	if err != nil || doc == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	plain, err := crypto.DecryptBytes(doc.EncData, s.backupKey())
	if err != nil {
		http.Error(w, "decrypt failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", doc.MimeType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, doc.FileName))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(plain)
}

func (s *Server) handleVaultDocsDelete(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	var body vaultAuthBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รูปแบบคำขอไม่ถูกต้อง"})
		return
	}
	if err := s.store.DeletePatientDocument(body.DocID); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastChange("vault_updated")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListUsers(w http.ResponseWriter, _ *http.Request, _ *his.UserSession) {
	users, err := s.store.ListUsers()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "users": users})
}

func (s *Server) handleSaveUser(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	var body struct {
		Username      string `json:"username"`
		DisplayName   string `json:"display_name"`
		Role          string `json:"role"`
		LocalPassword string `json:"local_password"`
		IsActive      bool   `json:"is_active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รูปแบบข้อมูลไม่ถูกต้อง"})
		return
	}
	if err := s.store.UpsertUser(body.Username, body.DisplayName, body.Role, body.LocalPassword, body.IsActive); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if !body.IsActive {
		s.sessions.DeleteByUsername(body.Username)
	} else {
		s.sessions.UpdateRoleForUser(body.Username, db.NormalizeRole(body.Role))
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true})
}

func (s *Server) handleUpdateUserRole(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
	username := strings.TrimSpace(r.PathValue("username"))
	var body struct {
		Role string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รูปแบบข้อมูลไม่ถูกต้อง"})
		return
	}
	if strings.EqualFold(username, sess.Username) && db.NormalizeRole(body.Role) != "admin" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "ไม่สามารถลดสิทธิ์บัญชีที่กำลังใช้งานอยู่ได้"})
		return
	}
	if err := s.store.UpdateUserRole(username, body.Role); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.sessions.UpdateRoleForUser(username, db.NormalizeRole(body.Role))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSetUserStatus(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
	username := strings.TrimSpace(r.PathValue("username"))
	var body struct {
		IsActive bool `json:"is_active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รูปแบบข้อมูลไม่ถูกต้อง"})
		return
	}
	if strings.EqualFold(username, sess.Username) && !body.IsActive {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "ไม่สามารถระงับบัญชีที่กำลังใช้งานอยู่ได้"})
		return
	}
	if err := s.store.SetUserActive(username, body.IsActive); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if !body.IsActive {
		s.sessions.DeleteByUsername(username)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
	username := strings.TrimSpace(r.PathValue("username"))
	if strings.EqualFold(username, sess.Username) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "ไม่สามารถลบบัญชีที่กำลังใช้งานอยู่ได้"})
		return
	}
	if err := s.store.DeleteUser(username); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.sessions.DeleteByUsername(username)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleUpdateStatus(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	s.updateMu.Lock()
	cached := s.cachedUpdate
	fresh := cached != nil && time.Since(s.cachedUpdateAt) < 15*time.Minute
	s.updateMu.Unlock()

	if fresh {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": cached})
		return
	}

	st := updater.CheckLatest(r.Context(), s.cfg.AppVersion)
	s.updateMu.Lock()
	s.cachedUpdate = &st
	s.cachedUpdateAt = time.Now()
	s.updateMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": st})
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	st := updater.CheckLatest(r.Context(), s.cfg.AppVersion)
	s.updateMu.Lock()
	s.cachedUpdate = &st
	s.cachedUpdateAt = time.Now()
	s.updateMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": st})
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	if !updater.CanSelfUpdate() {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok":    false,
			"error": "เครื่องนี้ไม่ใช่ Windows x64 ระบบอัปเดตอัตโนมัติรองรับเฉพาะเครื่องแม่ข่าย Windows x64",
		})
		return
	}

	s.updateMu.Lock()
	if s.updateRunning {
		s.updateMu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{
			"ok":    false,
			"error": "กำลังดำเนินการอัปเดตอยู่ กรุณารอสักครู่",
		})
		return
	}
	s.updateRunning = true
	s.updateMu.Unlock()

	resetRunning := func() {
		s.updateMu.Lock()
		s.updateRunning = false
		s.updateMu.Unlock()
	}

	st := updater.CheckLatest(r.Context(), s.cfg.AppVersion)
	if st.CheckError != "" {
		resetRunning()
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": st.CheckError})
		return
	}
	if !st.UpdateAvailable || st.AssetURL == "" {
		resetRunning()
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "ระบบเป็นเวอร์ชันล่าสุดอยู่แล้ว"})
		return
	}

	exePath, err := os.Executable()
	if err != nil {
		resetRunning()
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "ไม่พบตำแหน่งไฟล์โปรแกรม"})
		return
	}

	backupFn := func() (string, error) {
		if err := os.MkdirAll(s.cfg.BackupDir, 0755); err != nil {
			return "", err
		}
		cleanVer := strings.NewReplacer("/", "_", "\\", "_", " ", "_").Replace(s.cfg.AppVersion)
		name := fmt.Sprintf("pre_update_%s_%s.enc", cleanVer, time.Now().Format("20060102_150405"))
		dest := filepath.Join(s.cfg.BackupDir, name)
		return dest, s.store.BackupEncryptedTo(dest, s.backupKey())
	}

	cmdPath, err := updater.DownloadAndStage(r.Context(), st.AssetURL, exePath, backupFn)
	if err != nil {
		resetRunning()
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	s.broker.Publish("server_updating")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"latest_version": st.LatestVersion,
		"message":        fmt.Sprintf("กำลังติดตั้งเวอร์ชัน %s และรีสตาร์ตเซิร์ฟเวอร์...", st.LatestVersion),
	})
	if fl, ok := w.(http.Flusher); ok {
		fl.Flush()
	}

	go func() {
		time.Sleep(600 * time.Millisecond)
		_ = s.store.Close()
		if err := updater.LaunchSwapScript(cmdPath); err == nil {
			os.Exit(0)
		} else {
			resetRunning()
		}
	}()
}

func (s *Server) handleListDeletedStays(w http.ResponseWriter, _ *http.Request, _ *his.UserSession) {
	stays, err := s.store.ListStays(db.StayFilter{Status: "DELETED"})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	sort.Slice(stays, func(i, j int) bool {
		if stays[i].DeletedAt != stays[j].DeletedAt {
			return stays[i].DeletedAt > stays[j].DeletedAt
		}
		return stays[i].ID > stays[j].ID
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "stays": enrichStays(stays)})
}

func (s *Server) handleRestoreDeletedStay(w http.ResponseWriter, r *http.Request, sess *his.UserSession) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รหัสรายการไม่ถูกต้อง"})
		return
	}
	if err := s.store.RestoreDeletedStay(id, sess.Username); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastChange("stays_updated")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePurgeDeletedStay(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รหัสรายการไม่ถูกต้อง"})
		return
	}
	wipeHN := r.URL.Query().Get("wipe_hn") == "1"
	if err := s.store.PurgeDeletedStay(id, wipeHN); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastChange("force_resync")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleForceResync(w http.ResponseWriter, _ *http.Request, _ *his.UserSession) {
	s.broker.Publish("force_resync")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "ส่งคำสั่งซิงค์ข้อมูลใหม่และปิดหน้าต่างค้างไปยังทุกเครื่องในวง LAN แล้ว",
	})
}

func (s *Server) handleForceLogoutAll(w http.ResponseWriter, _ *http.Request, sess *his.UserSession) {
	removed := s.sessions.DeleteAllExcept(sess.Token)
	s.broker.Publish("force_logout")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"removed": removed,
		"message": fmt.Sprintf("บังคับออกจากระบบผู้ใช้งานอื่นทั้งหมดแล้ว (%d เซสชัน)", removed),
	})
}

func (s *Server) broadcastChange(event string) {
	s.broker.Publish(event)
	if s.syncer != nil {
		s.syncer.MarkDirty()
	}
}

func (s *Server) handleSyncStatus(w http.ResponseWriter, _ *http.Request, _ *his.UserSession) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": s.syncer.GetStatus(),
	})
}

func (s *Server) handleSyncConfig(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	var body struct {
		SyncURL        string `json:"sync_url"`
		SyncPassphrase string `json:"sync_passphrase"`
		IntervalSec    int    `json:"interval_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รูปแบบ JSON ไม่ถูกต้อง"})
		return
	}
	if err := s.syncer.Configure(body.SyncURL, body.SyncPassphrase, body.IntervalSec); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	var sum syncer.SyncSummary
	var syncErr string
	if strings.TrimSpace(body.SyncURL) != "" {
		var err error
		sum, err = s.syncer.SyncNow(r.Context())
		if err != nil {
			syncErr = err.Error()
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"status":     s.syncer.GetStatus(),
		"summary":    sum,
		"sync_error": syncErr,
	})
}

func (s *Server) handleSyncNow(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	sum, err := s.syncer.SyncNow(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok":     false,
			"error":  err.Error(),
			"status": s.syncer.GetStatus(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"summary": sum,
		"status":  s.syncer.GetStatus(),
	})
}

func (s *Server) handleSyncActivity(w http.ResponseWriter, r *http.Request, _ *his.UserSession) {
	var body struct {
		Resume bool `json:"resume"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if s.syncer != nil {
		s.syncer.NotifyActivity(body.Resume)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSyncGasScript(w http.ResponseWriter, _ *http.Request, _ *his.UserSession) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"script": googleAppsScriptRelayTemplate,
	})
}

const googleAppsScriptRelayTemplate = `const SYNC_FILE_NAME = "Motel_Encrypted_Sync_DoNotEdit.json";

function getSyncFile_() {
  const files = DriveApp.getFilesByName(SYNC_FILE_NAME);
  if (files.hasNext()) return files.next();
  return DriveApp.createFile(SYNC_FILE_NAME, JSON.stringify({
    revision: 0, updated_at: "", device_id: "", payload_b64: ""
  }), MimeType.PLAIN_TEXT);
}

function readState_() {
  const file = getSyncFile_();
  try {
    return { file: file, state: JSON.parse(file.getBlob().getDataAsString("UTF-8")) };
  } catch (e) {
    return { file: file, state: { revision: 0, updated_at: "", device_id: "", payload_b64: "" } };
  }
}

function jsonOut_(obj) {
  return ContentService.createTextOutput(JSON.stringify(obj)).setMimeType(ContentService.MimeType.JSON);
}

function doGet(e) {
  const action = (e && e.parameter && e.parameter.action) ? e.parameter.action : "status";
  const lock = LockService.getScriptLock();
  lock.waitLock(10000);
  try {
    const { state } = readState_();
    if (action === "pull") {
      return jsonOut_({
        ok: true,
        revision: Number(state.revision || 0),
        updated_at: state.updated_at || "",
        device_id: state.device_id || "",
        payload_b64: state.payload_b64 || ""
      });
    }
    return jsonOut_({
      ok: true,
      revision: Number(state.revision || 0),
      updated_at: state.updated_at || "",
      device_id: state.device_id || "",
      has_payload: Boolean(state.payload_b64)
    });
  } finally {
    lock.releaseLock();
  }
}

function doPost(e) {
  const lock = LockService.getScriptLock();
  lock.waitLock(15000);
  try {
    const body = JSON.parse((e && e.postData && e.postData.contents) ? e.postData.contents : "{}");
    if (body.action !== "push" || !body.payload_b64) {
      return jsonOut_({ ok: false, error: "invalid push payload" });
    }
    const { file, state } = readState_();
    const currentRev = Number(state.revision || 0);
    if (body.expected_rev !== undefined && Number(body.expected_rev) !== currentRev) {
      return jsonOut_({ ok: false, conflict: true, revision: currentRev, updated_at: state.updated_at || "" });
    }
    const nextRev = currentRev + 1;
    const nextState = {
      revision: nextRev,
      updated_at: new Date().toISOString(),
      device_id: String(body.device_id || ""),
      payload_b64: String(body.payload_b64)
    };
    file.setContent(JSON.stringify(nextState));
    return jsonOut_({ ok: true, revision: nextRev, updated_at: nextState.updated_at });
  } finally {
    lock.releaseLock();
  }
}`
