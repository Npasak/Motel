package his

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidCredentials = errors.New("ชื่อผู้ใช้หรือรหัสผ่านไม่ถูกต้อง")
	ErrPatientNotFound    = errors.New("ไม่พบข้อมูล HN นี้ใน HIS")
	ErrSessionExpired     = errors.New("เซสชันหมดอายุ กรุณาเข้าสู่ระบบใหม่")
)

// HISPatient holds patient demographics returned by daily-pt's it_nurse_get_patient.php.
type HISPatient struct {
	HN          string `json:"hn"`
	Name        string `json:"name"`
	TitlePrefix string `json:"title_prefix"`
	CleanName   string `json:"clean_name"`
	BirthDate   string `json:"brthdate"`
	Gender      string `json:"gender"`
	AgeYears    int    `json:"age_years"`
	AgeMonths   int    `json:"age_months"`
	AgeText     string `json:"age_text"`
}

// UserSession represents an authenticated user's session and upstream cookie jar.
type UserSession struct {
	Token     string
	Username  string
	Role      string
	Client    *http.Client
	CreatedAt time.Time
	LastSeen  time.Time
}

// SessionStore keeps active per-user sessions in memory.
type SessionStore struct {
	mu       sync.RWMutex
	sessions map[string]*UserSession
	baseURL  string
}

// NewSessionStore creates a new in-memory session store targeting baseURL.
func NewSessionStore(baseURL string) *SessionStore {
	return &SessionStore{
		sessions: make(map[string]*UserSession),
		baseURL:  strings.TrimRight(baseURL, "/"),
	}
}

// Login authenticates against daily-pt/ajax.php?action=login using the user's own credentials.
func (s *SessionStore) Login(username, password string) (*UserSession, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, ErrInvalidCredentials
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Jar:     jar,
		Timeout: 15 * time.Second,
	}

	// Warm up session cookie from login.php just like a browser.
	if initReq, err := http.NewRequest(http.MethodGet, s.baseURL+"/login.php", nil); err == nil {
		if initResp, err := client.Do(initReq); err == nil {
			initResp.Body.Close()
		}
	}

	form := url.Values{}
	form.Set("username", username)
	form.Set("password", password)

	req, err := http.NewRequest(http.MethodPost, s.baseURL+"/ajax.php?action=login", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Referer", s.baseURL+"/login.php")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ไม่สามารถเชื่อมต่อระบบหลักได้: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || !isLoginSuccessBody(bodyBytes) {
		return nil, ErrInvalidCredentials
	}

	token, err := randomToken(32)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	sess := &UserSession{
		Token:     token,
		Username:  username,
		Role:      "user",
		Client:    client,
		CreatedAt: now,
		LastSeen:  now,
	}

	s.mu.Lock()
	s.sessions[token] = sess
	s.mu.Unlock()

	return sess, nil
}

// CreateLocalSession creates an authenticated session for a local SQLite-verified user.
func (s *SessionStore) CreateLocalSession(username, role string) (*UserSession, error) {
	token, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	sess := &UserSession{
		Token:     token,
		Username:  strings.TrimSpace(username),
		Role:      role,
		Client:    &http.Client{Timeout: 15 * time.Second},
		CreatedAt: now,
		LastSeen:  now,
	}
	s.mu.Lock()
	s.sessions[token] = sess
	s.mu.Unlock()
	return sess, nil
}

// Get retrieves an active session by token, returning nil if missing or expired (>12h idle).
func (s *SessionStore) Get(token string) *UserSession {
	if token == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[token]
	if !ok {
		return nil
	}
	if time.Since(sess.LastSeen) > 12*time.Hour {
		delete(s.sessions, token)
		return nil
	}
	sess.LastSeen = time.Now()
	return sess
}

// Delete removes a session on logout.
func (s *SessionStore) Delete(token string) {
	if token == "" {
		return
	}
	s.mu.Lock()
	delete(s.sessions, token)
	s.mu.Unlock()
}

// UpdateRoleForUser updates the role on any active sessions belonging to username.
func (s *SessionStore) UpdateRoleForUser(username, role string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sess := range s.sessions {
		if strings.EqualFold(sess.Username, username) {
			sess.Role = role
		}
	}
}

// DeleteByUsername invalidates all active sessions belonging to username.
func (s *SessionStore) DeleteByUsername(username string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for tok, sess := range s.sessions {
		if strings.EqualFold(sess.Username, username) {
			delete(s.sessions, tok)
		}
	}
}

// DeleteAllExcept invalidates all active sessions except keepToken and returns how many were removed.
func (s *SessionStore) DeleteAllExcept(keepToken string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for tok := range s.sessions {
		if tok != keepToken {
			delete(s.sessions, tok)
			removed++
		}
	}
	return removed
}

// LookupPatient queries daily-pt/api/it_nurse_get_patient.php using the user's upstream session.
func (s *SessionStore) LookupPatient(sess *UserSession, hn string) (*HISPatient, error) {
	if sess == nil || sess.Client == nil {
		return nil, ErrSessionExpired
	}
	hn = strings.TrimSpace(strings.ToUpper(hn))
	if hn == "" {
		return nil, ErrPatientNotFound
	}

	endpoint := fmt.Sprintf("%s/api/it_nurse_get_patient.php?hn=%s", s.baseURL, url.QueryEscape(hn))
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Requested-With", "XMLHttpRequest")

	resp, err := sess.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("เชื่อมต่อ HIS ไม่สำเร็จ: %w", err)
	}
	defer resp.Body.Close()

	if resp.Request != nil && resp.Request.URL != nil && strings.Contains(resp.Request.URL.Path, "login.php") {
		return nil, ErrSessionExpired
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil {
		return nil, err
	}
	body = stripUTF8BOM(body)

	var raw struct {
		Status string `json:"status"`
		Zero   *struct {
			HN       string `json:"hn"`
			Name     string `json:"name"`
			BrthDate string `json:"brthdate"`
			Gender   string `json:"gender"`
		} `json:"0"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, ErrPatientNotFound
	}
	if !strings.EqualFold(raw.Status, "ok") || raw.Zero == nil || strings.TrimSpace(raw.Zero.HN) == "" {
		return nil, ErrPatientNotFound
	}

	prefix, clean := SplitThaiTitle(raw.Zero.Name)
	years, months, ageText := CalculateAge(raw.Zero.BrthDate, time.Now())

	return &HISPatient{
		HN:          strings.TrimSpace(strings.ToUpper(raw.Zero.HN)),
		Name:        strings.TrimSpace(raw.Zero.Name),
		TitlePrefix: prefix,
		CleanName:   clean,
		BirthDate:   strings.TrimSpace(raw.Zero.BrthDate),
		Gender:      strings.TrimSpace(strings.ToUpper(raw.Zero.Gender)),
		AgeYears:    years,
		AgeMonths:   months,
		AgeText:     ageText,
	}, nil
}

// SplitThaiTitle separates common Thai/monastic prefixes from a full name string.
func SplitThaiTitle(fullName string) (string, string) {
	s := strings.TrimSpace(fullName)
	prefixes := []string{
		"พระอธิการ",
		"พระปลัด",
		"พระสมุห์",
		"พระใบฎีกา",
		"พระครู",
		"พระมหา",
		"สามเณร",
		"พระ",
		"แม่ชี",
		"นางสาว",
		"นาง",
		"นาย",
		"ด.ช.",
		"ด.ญ.",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			rest := strings.TrimSpace(strings.TrimPrefix(s, p))
			return p, rest
		}
	}
	return "", s
}

// CalculateAge computes years and months from a YYYY-MM-DD birth date.
func CalculateAge(birthDate string, now time.Time) (int, int, string) {
	birthDate = strings.TrimSpace(birthDate)
	if birthDate == "" {
		return 0, 0, ""
	}
	parts := strings.Split(birthDate, "-")
	if len(parts) != 3 {
		return 0, 0, ""
	}
	y, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	d, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || y <= 1900 || m < 1 || m > 12 || d < 1 || d > 31 {
		return 0, 0, ""
	}

	years := now.Year() - y
	months := int(now.Month()) - m
	if now.Day() < d {
		months--
	}
	if months < 0 {
		years--
		months += 12
	}
	if years < 0 {
		return 0, 0, ""
	}
	return years, months, fmt.Sprintf("%d ปี %d เดือน", years, months)
}

func stripUTF8BOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

func isLoginSuccessBody(b []byte) bool {
	s := strings.TrimSpace(string(stripUTF8BOM(b)))
	return s == "user" || s == "admin"
}

func randomToken(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
