package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motel/internal/config"
	"motel/internal/crypto"
)

func deriveActivatorHash(actPass string) string {
	sum := sha256.Sum256([]byte("motel-activator-v2:" + actPass))
	return hex.EncodeToString(sum[:])
}

func main() {
	cfg := config.Load()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("listen failed: %v", err)
	}
	localURL := fmt.Sprintf("http://%s", ln.Addr().String())
	client := &http.Client{Timeout: 20 * time.Second}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, activatorHTML, cfg.DefaultSyncURL)
	})

	mux.HandleFunc("POST /api/devices", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SyncURL        string `json:"sync_url"`
			SyncPassphrase string `json:"sync_passphrase"`
			ActivatorPass  string `json:"activator_pass"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รูปแบบคำขอไม่ถูกต้อง"})
			return
		}
		payload, _ := json.Marshal(map[string]any{
			"action":         "activator_list",
			"auth_hash":      crypto.DeriveAuthHash(strings.TrimSpace(req.SyncPassphrase)),
			"activator_hash": deriveActivatorHash(strings.TrimSpace(req.ActivatorPass)),
		})
		relayPost(w, client, req.SyncURL, payload)
	})

	mux.HandleFunc("POST /api/set-status", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SyncURL        string `json:"sync_url"`
			SyncPassphrase string `json:"sync_passphrase"`
			ActivatorPass  string `json:"activator_pass"`
			TargetDeviceID string `json:"target_device_id"`
			Status         string `json:"status"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "รูปแบบคำขอไม่ถูกต้อง"})
			return
		}
		payload, _ := json.Marshal(map[string]any{
			"action":           "activator_set_status",
			"auth_hash":        crypto.DeriveAuthHash(strings.TrimSpace(req.SyncPassphrase)),
			"activator_hash":   deriveActivatorHash(strings.TrimSpace(req.ActivatorPass)),
			"target_device_id": req.TargetDeviceID,
			"status":           req.Status,
		})
		relayPost(w, client, req.SyncURL, payload)
	})

	go func() {
		time.Sleep(200 * time.Millisecond)
		openWindow(localURL)
	}()

	_ = http.Serve(ln, mux)
}

func relayPost(w http.ResponseWriter, client *http.Client, syncURL string, raw []byte) {
	req, err := http.NewRequest(http.MethodPost, syncURL, bytes.NewReader(raw))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "เชื่อมต่อ Google Apps Script ไม่ได้: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func openWindow(targetURL string) {
	if runtime.GOOS != "windows" {
		return
	}
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("LocalAppData"), "Microsoft", "Edge", "Application", "msedge.exe"),
	}
	for _, p := range candidates {
		if p != "" {
			if _, err := os.Stat(p); err == nil {
				_ = exec.Command(p, "--app="+targetURL, "--window-size=920,660", "--user-data-dir="+filepath.Join(os.TempDir(), "motel-activator-app")).Start()
				return
			}
		}
	}
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL).Start()
}

const activatorHTML = `<!DOCTYPE html>
<html lang="th">
<head>
<meta charset="UTF-8">
<title>Motel Activator — อนุมัติเครื่องซิงค์ข้อมูล</title>
<style>
  body { font-family: "Segoe UI", Tahoma, sans-serif; background: linear-gradient(135deg, #f3f7f4 0%%, #e8f1eb 100%%); color: #1e293b; margin: 0; padding: 24px; }
  .card { max-width: 820px; margin: 0 auto; background: #fff; border-radius: 16px; padding: 22px; box-shadow: 0 10px 30px rgba(15,23,42,0.08); }
  h1 { margin: 0 0 6px; font-size: 20px; color: #0f5132; }
  .muted { color: #64748b; font-size: 13px; margin: 0 0 16px; }
  .grid { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; margin-bottom: 12px; }
  .full { grid-column: 1 / -1; }
  label { display: block; font-size: 12px; font-weight: 600; margin-bottom: 4px; color: #334155; }
  input { width: 100%%; box-sizing: border-box; padding: 9px 11px; border: 1px solid #cbd5e1; border-radius: 8px; font-size: 13px; }
  .btn { border: none; border-radius: 8px; padding: 9px 14px; font-size: 13px; font-weight: 600; cursor: pointer; }
  .btn-primary { background: #15803d; color: #fff; }
  .btn-danger { background: #dc2626; color: #fff; }
  .btn-sm { padding: 5px 10px; font-size: 12px; }
  .alert { padding: 10px 12px; border-radius: 8px; font-size: 13px; margin: 12px 0; display: none; }
  .alert.ok { display: block; background: #dcfce7; color: #166534; }
  .alert.err { display: block; background: #fee2e2; color: #991b1b; }
  table { width: 100%%; border-collapse: collapse; margin-top: 12px; font-size: 13px; }
  th, td { text-align: left; padding: 10px 8px; border-bottom: 1px solid #e2e8f0; }
  th { color: #475569; font-weight: 600; }
  .badge { padding: 3px 8px; border-radius: 999px; font-size: 11px; font-weight: 600; }
  .b-approved { background: #dcfce7; color: #166534; }
  .b-pending { background: #fef3c7; color: #92400e; }
  .b-revoked { background: #fee2e2; color: #991b1b; }
</style>
</head>
<body>
<div class="card">
  <h1>🔐 Motel Activator — ศูนย์อนุมัติเครื่องซิงค์ (Admin)</h1>
  <p class="muted">ใช้สำหรับตั้งค่า Sync Passphrase เริ่มต้น และอนุมัติ/เพิกถอนเครื่องลูกที่จะเข้าถึงระบบซิงค์</p>
  <form id="fAct">
    <div class="grid">
      <div class="full">
        <label>Google Apps Script Web App URL</label>
        <input id="syncUrl" type="url" value="%s" required>
      </div>
      <div>
        <label>Sync Passphrase (รหัสลับซิงค์ของหอผู้ป่วย)</label>
        <input id="syncPass" type="password" placeholder="ตั้งหรือกรอกรหัสลับซิงค์" required>
      </div>
      <div>
        <label>Activator Admin Password (รหัสลับผู้ถือ Activator.exe)</label>
        <input id="actPass" type="password" placeholder="ตั้งครั้งแรก หรือกรอกรหัสเดิม" required>
      </div>
    </div>
    <button type="submit" class="btn btn-primary">เชื่อมต่อและโหลดรายชื่อเครื่อง</button>
  </form>
  <div id="msg" class="alert"></div>
  <table>
    <thead>
      <tr>
        <th>Device ID</th>
        <th>ชื่อเครื่อง (Hostname)</th>
        <th>สถานะ</th>
        <th>อัปเดตล่าสุด</th>
        <th>จัดการ</th>
      </tr>
    </thead>
    <tbody id="devBody">
      <tr><td colspan="5" class="muted">กรอกรหัสแล้วกดเชื่อมต่อเพื่อดูรายชื่อเครื่อง</td></tr>
    </tbody>
  </table>
</div>
<script>
const msg = document.getElementById("msg");
const body = document.getElementById("devBody");
function creds() {
  return {
    sync_url: document.getElementById("syncUrl").value.trim(),
    sync_passphrase: document.getElementById("syncPass").value,
    activator_pass: document.getElementById("actPass").value
  };
}
function showMsg(txt, isErr) {
  msg.className = "alert " + (isErr ? "err" : "ok");
  msg.textContent = txt;
}
function renderDevices(devicesMap) {
  const list = Object.values(devicesMap || {}).sort((a, b) => (b.updated_at || "").localeCompare(a.updated_at || ""));
  if (list.length === 0) {
    body.innerHTML = '<tr><td colspan="5" class="muted">ยังไม่มีเครื่องขอเชื่อมต่อ (เปิด monk-stay.exe แล้วกดซิงค์เพื่อให้เครื่องส่งคำขอเข้ามา)</td></tr>';
    return;
  }
  body.innerHTML = list.map(d => {
    const cls = d.status === "approved" ? "b-approved" : (d.status === "revoked" ? "b-revoked" : "b-pending");
    const lbl = d.status === "approved" ? "อนุมัติแล้ว" : (d.status === "revoked" ? "ถูกเพิกถอน" : "รออนุมัติ");
    return '<tr>' +
      '<td><strong>' + d.device_id + '</strong></td>' +
      '<td>' + (d.hostname || "-") + '</td>' +
      '<td><span class="badge ' + cls + '">' + lbl + '</span></td>' +
      '<td>' + (d.updated_at || "-") + '</td>' +
      '<td>' +
        (d.status !== "approved" ? '<button class="btn btn-primary btn-sm" onclick="setSt(\'' + d.device_id + '\',\'approved\')">อนุมัติ</button> ' : '') +
        (d.status !== "revoked" ? '<button class="btn btn-danger btn-sm" onclick="setSt(\'' + d.device_id + '\',\'revoked\')">เพิกถอน</button>' : '') +
      '</td></tr>';
  }).join("");
}
async function loadDevices() {
  const res = await fetch("/api/devices", { method: "POST", headers: {"Content-Type":"application/json"}, body: JSON.stringify(creds()) });
  const data = await res.json();
  if (!data.ok) throw new Error(data.error || "เชื่อมต่อไม่สำเร็จ");
  showMsg("เชื่อมต่อสำเร็จ (Revision ปัจจุบัน: " + (data.revision || 0) + ")", false);
  renderDevices(data.devices);
}
async function setSt(id, status) {
  try {
    const p = Object.assign(creds(), { target_device_id: id, status });
    const res = await fetch("/api/set-status", { method: "POST", headers: {"Content-Type":"application/json"}, body: JSON.stringify(p) });
    const data = await res.json();
    if (!data.ok) throw new Error(data.error || "ดำเนินการไม่สำเร็จ");
    showMsg((status === "approved" ? "อนุมัติเครื่อง " : "เพิกถอนเครื่อง ") + id + " เรียบร้อย", false);
    renderDevices(data.devices);
  } catch (e) { showMsg(e.message, true); }
}
document.getElementById("fAct").addEventListener("submit", async (e) => {
  e.preventDefault();
  try { await loadDevices(); } catch (err) { showMsg(err.message, true); }
});
</script>
</body>
</html>`
