(() => {
  const mainEl = document.querySelector("main.container");
  const todayStr = mainEl?.dataset.today || new Date().toISOString().slice(0, 10);
  const userRole = mainEl?.dataset.role || "user";
  const currentUsername = mainEl?.dataset.username || "";

  let optionsCache = { title_prefix: [], patient_type: [], stay_reason: [] };
  let activeStaysCache = [];
  let historyStaysCache = [];
  let activeLimit = 8;
  let historyLimit = 8;

  // Convert ISO YYYY-MM-DD (CE) <-> Thai DD-MM-YYYY (BE)
  function isoToThaiBE(iso) {
    const s = String(iso || "").trim();
    const m = s.match(/^(\d{4})-(\d{1,2})-(\d{1,2})$/);
    if (!m) return s;
    const ce = parseInt(m[1], 10);
    if (ce <= 1900) return s;
    return `${m[3].padStart(2, "0")}-${m[2].padStart(2, "0")}-${ce + 543}`;
  }

  function thaiBEToISO(val) {
    const s = String(val || "").trim().replaceAll("/", "-");
    if (!s) return "";
    // Already ISO YYYY-MM-DD
    const isoM = s.match(/^(\d{4})-(\d{1,2})-(\d{1,2})$/);
    if (isoM) {
      let y = parseInt(isoM[1], 10);
      if (y > 2400) y -= 543;
      return `${y}-${isoM[2].padStart(2, "0")}-${isoM[3].padStart(2, "0")}`;
    }
    // DD-MM-YYYY (BE or CE)
    const dmy = s.match(/^(\d{1,2})-(\d{1,2})-(\d{4})$/);
    if (dmy) {
      let y = parseInt(dmy[3], 10);
      if (y > 2400) y -= 543;
      return `${y}-${dmy[2].padStart(2, "0")}-${dmy[1].padStart(2, "0")}`;
    }
    return s;
  }

  function calcAgeTextFromISO(iso) {
    const m = String(iso || "").match(/^(\d{4})-(\d{2})-(\d{2})$/);
    if (!m) return "";
    const by = parseInt(m[1], 10), bm = parseInt(m[2], 10), bd = parseInt(m[3], 10);
    const now = new Date();
    let years = now.getFullYear() - by;
    let months = now.getMonth() + 1 - bm;
    if (now.getDate() < bd) months--;
    if (months < 0) { years--; months += 12; }
    if (years < 0) return "";
    return `${years} ปี ${months} เดือน`;
  }

  // =========================================================
  // THAI BUDDHIST ERA (พ.ศ.) CALENDAR DATE PICKER
  // =========================================================
  const THAI_MONTHS = [
    "มกราคม", "กุมภาพันธ์", "มีนาคม", "เมษายน", "พฤษภาคม", "มิถุนายน",
    "กรกฎาคม", "สิงหาคม", "กันยายน", "ตุลาคม", "พฤศจิกายน", "ธันวาคม"
  ];
  let calPopup = null;
  let calTarget = null;
  let calYearCE = parseInt(todayStr.slice(0, 4), 10);
  let calMonthIdx = parseInt(todayStr.slice(5, 7), 10) - 1;

  function setBEDateValue(el, iso) {
    if (!el) return;
    const clean = thaiBEToISO(iso);
    el.dataset.iso = clean || "";
    el.value = clean ? isoToThaiBE(clean) : "";
  }

  function getBEDateISO(el) {
    if (!el) return "";
    if (el.value.trim() === "") return "";
    return thaiBEToISO(el.value);
  }

  function ensureCalPopup() {
    if (calPopup) return calPopup;
    calPopup = document.createElement("div");
    calPopup.className = "be-cal-popup hidden";
    document.body.appendChild(calPopup);
    document.addEventListener("mousedown", (e) => {
      if (!calPopup.classList.contains("hidden") && !calPopup.contains(e.target) && e.target !== calTarget) {
        calPopup.classList.add("hidden");
      }
    });
    return calPopup;
  }

  function renderCalPopup() {
    const pop = ensureCalPopup();
    const curBE = parseInt(todayStr.slice(0, 4), 10) + 543;
    const minBE = curBE - 10;
    const maxBE = curBE + 5;
    const selectedISO = calTarget ? getBEDateISO(calTarget) : "";

    let monthOpts = THAI_MONTHS.map((m, idx) =>
      `<option value="${idx}" ${idx === calMonthIdx ? "selected" : ""}>${m}</option>`
    ).join("");
    let yearOpts = "";
    for (let be = minBE; be <= maxBE; be++) {
      const ce = be - 543;
      yearOpts += `<option value="${ce}" ${ce === calYearCE ? "selected" : ""}>${be}</option>`;
    }

    const firstDow = (new Date(calYearCE, calMonthIdx, 1).getDay() + 6) % 7; // Mon=0..Sun=6
    const daysInMonth = new Date(calYearCE, calMonthIdx + 1, 0).getDate();
    let daysHtml = ["จ", "อ", "พ", "พฤ", "ศ", "ส", "อา"].map((d) => `<div class="be-cal-dow">${d}</div>`).join("");
    for (let i = 0; i < firstDow; i++) daysHtml += `<div></div>`;
    for (let d = 1; d <= daysInMonth; d++) {
      const iso = `${calYearCE}-${String(calMonthIdx + 1).padStart(2, "0")}-${String(d).padStart(2, "0")}`;
      const cls = ["be-cal-day"];
      if (iso === selectedISO) cls.push("selected");
      if (iso === todayStr) cls.push("today");
      daysHtml += `<div class="${cls.join(" ")}" data-iso="${iso}">${d}</div>`;
    }

    pop.innerHTML = `
      <div class="be-cal-head">
        <button type="button" class="be-cal-nav" id="calPrev">‹</button>
        <select id="calMonthSel">${monthOpts}</select>
        <select id="calYearSel">${yearOpts}</select>
        <button type="button" class="be-cal-nav" id="calNext">›</button>
      </div>
      <div class="be-cal-grid">${daysHtml}</div>
      <div class="be-cal-foot">
        <button type="button" id="calClear">ล้างข้อมูล</button>
        <button type="button" id="calToday">วันนี้</button>
      </div>
    `;

    pop.querySelector("#calPrev").onclick = () => {
      calMonthIdx--;
      if (calMonthIdx < 0) { calMonthIdx = 11; calYearCE--; }
      renderCalPopup();
    };
    pop.querySelector("#calNext").onclick = () => {
      calMonthIdx++;
      if (calMonthIdx > 11) { calMonthIdx = 0; calYearCE++; }
      renderCalPopup();
    };
    pop.querySelector("#calMonthSel").onchange = (e) => { calMonthIdx = parseInt(e.target.value, 10); renderCalPopup(); };
    pop.querySelector("#calYearSel").onchange = (e) => { calYearCE = parseInt(e.target.value, 10); renderCalPopup(); };
    pop.querySelectorAll(".be-cal-day").forEach((el) => {
      el.onclick = () => {
        setBEDateValue(calTarget, el.dataset.iso);
        pop.classList.add("hidden");
      };
    });
    pop.querySelector("#calToday").onclick = () => {
      setBEDateValue(calTarget, todayStr);
      pop.classList.add("hidden");
    };
    pop.querySelector("#calClear").onclick = () => {
      setBEDateValue(calTarget, "");
      pop.classList.add("hidden");
    };
  }

  document.querySelectorAll(".be-date-input").forEach((inp) => {
    inp.addEventListener("focus", () => {
      calTarget = inp;
      const curISO = getBEDateISO(inp) || todayStr;
      const m = curISO.match(/^(\d{4})-(\d{2})-(\d{2})$/);
      if (m) {
        calYearCE = parseInt(m[1], 10);
        calMonthIdx = parseInt(m[2], 10) - 1;
      }
      renderCalPopup();
      const rect = inp.getBoundingClientRect();
      calPopup.style.left = Math.min(rect.left, window.innerWidth - 295) + "px";
      calPopup.style.top = (rect.bottom + 4) + "px";
      calPopup.classList.remove("hidden");
    });
    inp.addEventListener("blur", () => {
      if (inp.value.trim()) {
        const iso = thaiBEToISO(inp.value);
        if (/^\d{4}-\d{2}-\d{2}$/.test(iso)) setBEDateValue(inp, iso);
      }
    });
  });

  function displayFullName(st) {
    const p = (st.title_prefix || "").trim();
    const n = (st.full_name || "").trim();
    if (p && n && !n.startsWith(p)) return p + " " + n;
    return n || p;
  }

  const CHART_COLORS = ["#0f766e", "#d97706", "#2563eb", "#7c3aed", "#db2777", "#059669"];

  // Tabs
  document.querySelectorAll(".nav-tab").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll(".nav-tab").forEach((b) => b.classList.remove("active"));
      document.querySelectorAll(".tab-panel").forEach((p) => p.classList.remove("active"));
      btn.classList.add("active");
      document.getElementById("tab-" + btn.dataset.tab).classList.add("active");
      if (btn.dataset.tab === "history") loadHistory();
      if (btn.dataset.tab === "settings") {
        loadOptions();
        refreshBackupList();
        loadUsers();
        loadDeletedStays();
        loadCloudSyncStatus();
      }
      if (btn.dataset.tab === "patients") loadVaultPatients(true);
    });
  });

  function showToast(msg) {
    const box = document.getElementById("toastBox");
    box.textContent = msg;
    box.classList.remove("hidden");
    clearTimeout(box.__t);
    box.__t = setTimeout(() => box.classList.add("hidden"), 2800);
  }

  function showConfirmDialog({ title, message, okLabel = "ยืนยัน", okClass = "btn-danger", icon = "🗑️" }) {
    return new Promise((resolve) => {
      const m = document.getElementById("confirmModal");
      document.getElementById("confirmTitle").textContent = title;
      document.getElementById("confirmMessage").innerHTML = message;
      document.getElementById("confirmIcon").textContent = icon;
      const okBtn = document.getElementById("btnConfirmOK");
      okBtn.textContent = okLabel;
      okBtn.className = "btn " + okClass;
      m.classList.remove("hidden");

      const done = (val) => {
        m.classList.add("hidden");
        okBtn.onclick = null;
        document.getElementById("btnConfirmCancel").onclick = null;
        document.getElementById("btnConfirmClose").onclick = null;
        resolve(val);
      };
      okBtn.onclick = () => done(true);
      document.getElementById("btnConfirmCancel").onclick = () => done(false);
      document.getElementById("btnConfirmClose").onclick = () => done(false);
    });
  }

  async function apiFetch(url, opts = {}) {
    const res = await fetch(url, opts);
    if (res.status === 401) {
      window.location.href = "/login";
      throw new Error("Session expired");
    }
    const data = await res.json();
    if (!res.ok || data.ok === false) {
      throw new Error(data.error || "เกิดข้อผิดพลาด");
    }
    return data;
  }

  function esc(str) {
    return String(str ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  }

  function animateNumber(el, target) {
    const start = parseInt(el.textContent || "0", 10) || 0;
    const diff = target - start;
    if (diff === 0) {
      el.textContent = target;
      return;
    }
    const steps = 18;
    let cur = 0;
    const timer = setInterval(() => {
      cur++;
      el.textContent = Math.round(start + (diff * cur) / steps);
      if (cur >= steps) {
        el.textContent = target;
        clearInterval(timer);
      }
    }, 20);
  }

  async function loadOptions() {
    const data = await apiFetch("/api/options");
    optionsCache.title_prefix = data.options.filter((o) => o.category === "title_prefix");
    optionsCache.patient_type = data.options.filter((o) => o.category === "patient_type");
    optionsCache.stay_reason = data.options.filter((o) => o.category === "stay_reason");

    const prefixDL = document.getElementById("prefixOptionsList");
    if (prefixDL) {
      prefixDL.innerHTML = optionsCache.title_prefix
        .map((o) => `<option value="${esc(o.label)}"></option>`)
        .join("");
    }

    fillSelect("fPatientType", optionsCache.patient_type, false);
    fillSelect("fStayReason", optionsCache.stay_reason, false);
    fillSelect("histType", optionsCache.patient_type, true, "ทุกประเภทผู้ป่วย");
    fillSelect("histReason", optionsCache.stay_reason, true, "ทุกเหตุผล");

    renderOptionList("optPrefixList", optionsCache.title_prefix);
    renderOptionList("optTypeList", optionsCache.patient_type);
    renderOptionList("optReasonList", optionsCache.stay_reason);
  }

  function fillSelect(id, list, includeAll, allLabel) {
    const sel = document.getElementById(id);
    if (!sel) return;
    const prev = sel.value;
    sel.innerHTML = includeAll ? `<option value="">${esc(allLabel)}</option>` : "";
    for (const item of list) {
      const opt = document.createElement("option");
      opt.value = item.label;
      opt.textContent = item.label;
      sel.appendChild(opt);
    }
    if (prev) sel.value = prev;
  }

  function renderOptionList(ulId, list) {
    const ul = document.getElementById(ulId);
    if (!ul) return;
    ul.innerHTML = list
      .map(
        (o) => `<li>
          <span>${esc(o.label)}</span>
          <button type="button" class="btn btn-danger btn-xs" onclick="window.__delOption(${o.id})">ลบ</button>
        </li>`
      )
      .join("");
  }

  window.__delOption = async (id) => {
    if (!confirm("ต้องการลบตัวเลือกนี้ใช่หรือไม่?")) return;
    await apiFetch(`/api/options/${id}`, { method: "DELETE" });
    await loadOptions();
  };

  document.getElementById("formAddPrefix")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const input = document.getElementById("newPrefixLabel");
    await apiFetch("/api/options", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ category: "title_prefix", label: input.value.trim() }),
    });
    input.value = "";
    await loadOptions();
  });

  document.getElementById("formAddType")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const input = document.getElementById("newTypeLabel");
    await apiFetch("/api/options", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ category: "patient_type", label: input.value.trim() }),
    });
    input.value = "";
    await loadOptions();
  });

  document.getElementById("formAddReason")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const input = document.getElementById("newReasonLabel");
    await apiFetch("/api/options", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ category: "stay_reason", label: input.value.trim() }),
    });
    input.value = "";
    await loadOptions();
  });

  async function loadDashboard() {
    const [dash, staysRes] = await Promise.all([
      apiFetch("/api/dashboard"),
      apiFetch("/api/stays?status=ACTIVE"),
    ]);

    const s = dash.summary;
    animateNumber(document.getElementById("kpiActive"), s.active_count);
    animateNumber(document.getElementById("kpiCheckinToday"), s.checkin_today_count);
    animateNumber(document.getElementById("kpiCheckoutToday"), s.planned_checkout_today_count);
    animateNumber(document.getElementById("kpiOverdue"), s.overdue_count);

    renderDonutChart(s.by_patient_type, s.active_count, "donutChartWrap");
    renderBreakdown("breakdownReason", s.by_stay_reason, s.active_count);
    renderTrendChart(s.daily_trend || []);

    activeStaysCache = staysRes.stays || [];
    renderActiveTable();
  }

  function renderDonutChart(items, total, targetId = "donutChartWrap") {
    const wrap = document.getElementById(targetId);
    if (!items || items.length === 0 || !total) {
      wrap.innerHTML = `<div class="muted">ไม่มีข้อมูลในกลุ่มนี้</div>`;
      return;
    }

    const r = 52;
    const circ = 2 * Math.PI * r;
    const sumItems = items.reduce((a, b) => a + b.count, 0) || total;
    let offset = 0;

    const circles = items.map((it, idx) => {
      const pct = it.count / sumItems;
      const segLen = pct * circ;
      const color = CHART_COLORS[idx % CHART_COLORS.length];
      const dashOffset = -offset;
      offset += segLen;
      return `<circle class="donut-seg" cx="75" cy="75" r="${r}" fill="none" stroke="${color}"
        stroke-width="20" stroke-dasharray="${segLen} ${circ}" stroke-dashoffset="${circ}"
        data-target-offset="${dashOffset}"></circle>`;
    });

    const legend = items
      .map((it, idx) => {
        const color = CHART_COLORS[idx % CHART_COLORS.length];
        const pct = Math.round((it.count / sumItems) * 100);
        return `<div class="legend-item">
          <div class="legend-left">
            <span class="legend-dot" style="background:${color}"></span>
            <span class="legend-name" title="${esc(it.label)}">${esc(it.label)}</span>
          </div>
          <strong>${it.count} (${pct}%)</strong>
        </div>`;
      })
      .join("");

    wrap.innerHTML = `
      <svg class="donut-svg" viewBox="0 0 150 150">
        <circle cx="75" cy="75" r="${r}" fill="none" stroke="#f1f5f9" stroke-width="20"></circle>
        ${circles.join("")}
        <text x="75" y="72" text-anchor="middle" font-size="24" font-weight="800" fill="#0f172a">${sumItems}</text>
        <text x="75" y="90" text-anchor="middle" font-size="11" fill="#64748b">รูป/ราย</text>
      </svg>
      <div class="donut-legend">${legend}</div>
    `;

    requestAnimationFrame(() => {
      wrap.querySelectorAll(".donut-seg").forEach((c) => {
        c.style.strokeDashoffset = c.dataset.targetOffset;
      });
    });
  }

  function renderBreakdown(containerId, items, total) {
    const el = document.getElementById(containerId);
    if (!items || items.length === 0) {
      el.innerHTML = `<div class="muted">ยังไม่มีผู้กำลังฝากนอน</div>`;
      return;
    }
    const max = Math.max(1, total || 1);
    el.innerHTML = items
      .map((it) => {
        const pct = Math.round((it.count / max) * 100);
        return `<div class="bd-row">
          <div class="bd-label" title="${esc(it.label)}">${esc(it.label)}</div>
          <div class="bd-bar-wrap"><div class="bd-bar" style="width:0%" data-w="${pct}%"></div></div>
          <div class="bd-count">${it.count}</div>
        </div>`;
      })
      .join("");

    requestAnimationFrame(() => {
      el.querySelectorAll(".bd-bar").forEach((bar) => {
        bar.style.width = bar.dataset.w;
      });
    });
  }

  function renderTrendChart(points) {
    const wrap = document.getElementById("trendChartWrap");
    if (!points || points.length === 0) {
      wrap.innerHTML = `<div class="muted">ไม่มีข้อมูลแนวโน้ม</div>`;
      return;
    }
    const maxVal = Math.max(1, ...points.flatMap((p) => [p.checkins, p.checkouts]));
    const cols = points
      .map((p) => {
        const hIn = Math.round((p.checkins / maxVal) * 86);
        const hOut = Math.round((p.checkouts / maxVal) * 86);
        const shortDate = isoToThaiBE(p.date).slice(0, 5).replace("-", "/");
        return `<div class="trend-col" title="${isoToThaiBE(p.date)}: เข้า ${p.checkins}, ออก ${p.checkouts}">
          <div class="trend-pair">
            <div class="t-bar in" style="height:2px" data-h="${Math.max(3, hIn)}px"></div>
            <div class="t-bar out" style="height:2px" data-h="${Math.max(3, hOut)}px"></div>
          </div>
          <div class="trend-lbl">${shortDate}</div>
        </div>`;
      })
      .join("");

    wrap.innerHTML = `
      <div class="trend-bars">${cols}</div>
      <div class="trend-legend">
        <span><span class="legend-dot" style="display:inline-block;background:#2563eb;margin-right:4px;"></span>เข้าพัก</span>
        <span><span class="legend-dot" style="display:inline-block;background:#d97706;margin-right:4px;"></span>ออกจริง</span>
      </div>
    `;

    requestAnimationFrame(() => {
      wrap.querySelectorAll(".t-bar").forEach((b) => {
        b.style.height = b.dataset.h;
      });
    });
  }

  function renderActiveTable() {
    const q = document.getElementById("activeSearch").value.trim().toLowerCase();
    const rows = activeStaysCache.filter((st) => {
      if (!q) return true;
      return (
        st.hn.toLowerCase().includes(q) ||
        st.full_name.toLowerCase().includes(q) ||
        st.address.toLowerCase().includes(q) ||
        st.province.toLowerCase().includes(q) ||
        st.phone.toLowerCase().includes(q) ||
        st.stay_reason.toLowerCase().includes(q) ||
        st.bed_no.toLowerCase().includes(q)
      );
    });

    const tbody = document.getElementById("activeStaysBody");
    const moreBar = document.getElementById("activeMoreBar");
    const moreCount = document.getElementById("activeMoreCount");

    if (rows.length === 0) {
      tbody.innerHTML = `<tr><td colspan="8" class="muted" style="text-align:center;">ไม่มีรายการกำลังฝากนอน</td></tr>`;
      moreBar.classList.add("hidden");
      return;
    }

    const visible = rows.slice(0, activeLimit);
    if (rows.length > visible.length) {
      moreCount.textContent = `แสดง ${visible.length} จากทั้งหมด ${rows.length} รายการ`;
      moreBar.classList.remove("hidden");
    } else {
      moreBar.classList.add("hidden");
    }

    tbody.innerHTML = visible
      .map((st) => {
        const isTodayOut = st.planned_checkout_date === todayStr;
        const outBadge = st.is_overdue
          ? `<span class="badge badge-overdue">เลยกำหนด</span>`
          : isTodayOut
          ? `<span class="badge badge-today">ออกวันนี้</span>`
          : "";
        const rowCls = st.is_overdue ? "row-overdue" : isTodayOut ? "row-today" : "";
        const avatar = st.photo_data
          ? `<img class="avatar-sm" src="${st.photo_data}" alt="">`
          : `<div class="avatar-empty">รูป</div>`;
        return `<tr class="${rowCls}">
          <td>
            <div class="thumb-cell">${avatar}<strong>${esc(st.hn)}</strong></div>
          </td>
          <td>
            <div><strong>${esc(displayFullName(st))}</strong></div>
            <div class="muted">${esc(st.age_text || "-")} ${st.id_card ? "· " + esc(st.id_card) : ""}</div>
          </td>
          <td>
            <div>${esc(st.address || "-")}</div>
            <div class="muted">Tel: ${esc(st.phone || "-")}</div>
          </td>
          <td>${esc(st.bed_no || "-")}</td>
          <td>${esc(st.patient_type)}</td>
          <td>
            <div>${esc(st.stay_reason)}</div>
            ${st.stay_detail ? `<div class="muted">${esc(st.stay_detail)}</div>` : ""}
          </td>
          <td>
            <div>เข้า: ${esc(st.checkin_thai || isoToThaiBE(st.checkin_date))}</div>
            <div>ออก: ${esc(st.planned_out_thai || isoToThaiBE(st.planned_checkout_date) || "-")} ${outBadge}</div>
          </td>
          <td>
            <div class="action-group">
              <button class="btn btn-secondary btn-xs" onclick="window.__editStay(${st.id}, 'active')">แก้ไข</button>
              <button class="btn btn-ghost btn-xs" onclick="window.__openPrintPreview('ใบยืนยันการเข้าพัก #${st.id}', '/print/confirm/${st.id}')">ใบยืนยัน</button>
              <button class="btn btn-amber btn-xs" onclick="window.__openPrintPreview('ใบติดหน้าพัสดุ A4 #${st.id}', '/print/parcel/${st.id}')">ใบพัสดุ A4</button>
              <button class="btn btn-primary btn-xs" onclick="window.__checkoutStay(${st.id}, '${esc(st.hn)}')">Check-out</button>
              <button class="btn btn-danger btn-xs" onclick="window.__deleteStay(${st.id}, '${esc(displayFullName(st))}', '${esc(st.hn)}')">ลบ</button>
            </div>
          </td>
        </tr>`;
      })
      .join("");
  }

  document.getElementById("activeSearch").addEventListener("input", () => {
    activeLimit = 8;
    renderActiveTable();
  });
  document.getElementById("btnLoadMoreActive").addEventListener("click", () => {
    activeLimit += 10;
    renderActiveTable();
  });
  document.getElementById("btnRefreshDashboard").addEventListener("click", loadDashboard);

  function buildHistoryQuery() {
    const params = new URLSearchParams();
    params.set("status", document.getElementById("histStatus").value);
    const q = document.getElementById("histQuery").value.trim();
    const pt = document.getElementById("histType").value;
    const sr = document.getElementById("histReason").value;
    const from = getBEDateISO(document.getElementById("histFrom"));
    const to = getBEDateISO(document.getElementById("histTo"));
    if (q) params.set("q", q);
    if (pt) params.set("patient_type", pt);
    if (sr) params.set("stay_reason", sr);
    if (from) params.set("from", from);
    if (to) params.set("to", to);
    return params.toString();
  }

  async function loadHistory(resetLimit = true) {
    if (resetLimit) historyLimit = 8;
    const data = await apiFetch("/api/stays?" + buildHistoryQuery());
    historyStaysCache = data.stays || [];
    renderHistoryTable();
  }

  function renderHistoryTable() {
    const tbody = document.getElementById("historyStaysBody");
    const moreBar = document.getElementById("historyMoreBar");
    const moreCount = document.getElementById("historyMoreCount");

    if (historyStaysCache.length === 0) {
      tbody.innerHTML = `<tr><td colspan="10" class="muted" style="text-align:center;">ไม่พบข้อมูล</td></tr>`;
      moreBar.classList.add("hidden");
      return;
    }

    const visible = historyStaysCache.slice(0, historyLimit);
    if (historyStaysCache.length > visible.length) {
      moreCount.textContent = `แสดง ${visible.length} จากทั้งหมด ${historyStaysCache.length} รายการ`;
      moreBar.classList.remove("hidden");
    } else {
      moreBar.classList.add("hidden");
    }

    tbody.innerHTML = visible
      .map((st) => {
        const badgeClass =
          st.status === "ACTIVE" ? "badge-active" : st.status === "CHECKED_OUT" ? "badge-out" : "badge-cancel";
        const outDate = st.actual_out_thai || st.planned_out_thai || isoToThaiBE(st.actual_checkout_date || st.planned_checkout_date) || "-";
        return `<tr>
          <td>#${st.id}</td>
          <td><strong>${esc(st.hn)}</strong></td>
          <td>${esc(displayFullName(st))}</td>
          <td><div>${esc(st.address || "-")}</div><div class="muted">${esc(st.phone || "-")}</div></td>
          <td>${esc(st.patient_type)}</td>
          <td><div>${esc(st.stay_reason)}</div><div class="muted">${esc(st.stay_detail)}</div></td>
          <td>${esc(st.checkin_thai || isoToThaiBE(st.checkin_date))}</td>
          <td>${esc(outDate)}</td>
          <td><span class="badge ${badgeClass}">${esc(st.status)}</span></td>
          <td>
            <div class="action-group">
              <button class="btn btn-secondary btn-xs" onclick="window.__editStay(${st.id}, 'history')">แก้ไข</button>
              <button class="btn btn-ghost btn-xs" onclick="window.__openPrintPreview('ใบยืนยันการเข้าพัก #${st.id}', '/print/confirm/${st.id}')">ใบยืนยัน</button>
              <button class="btn btn-amber btn-xs" onclick="window.__openPrintPreview('ใบติดหน้าพัสดุ A4 #${st.id}', '/print/parcel/${st.id}')">ใบพัสดุ A4</button>
              <button class="btn btn-danger btn-xs" onclick="window.__deleteStay(${st.id}, '${esc(displayFullName(st))}', '${esc(st.hn)}')">ลบ</button>
            </div>
          </td>
        </tr>`;
      })
      .join("");
  }

  document.getElementById("btnFilterHistory").addEventListener("click", () => loadHistory(true));

  // =========================================================
  // ONE SEARCH: QUICK PHONE LOOKUP (HN / NAME / SURNAME)
  // =========================================================
  const onePhoneInput = document.getElementById("onePhoneInput");
  const onePhoneResults = document.getElementById("onePhoneResults");
  const onePhoneBody = document.getElementById("onePhoneBody");
  let onePhoneTimer = null;

  async function runOnePhoneSearch() {
    const q = (onePhoneInput?.value || "").trim();
    if (!q) {
      onePhoneResults.classList.add("hidden");
      onePhoneBody.innerHTML = "";
      return;
    }
    const data = await apiFetch(`/api/phone-search?q=${encodeURIComponent(q)}`);
    const rows = data.results || [];
    onePhoneResults.classList.remove("hidden");
    if (rows.length === 0) {
      onePhoneBody.innerHTML = `<tr><td colspan="6" class="muted" style="text-align:center;">ไม่พบข้อมูลที่ตรงกับ "${esc(q)}"</td></tr>`;
      return;
    }
    onePhoneBody.innerHTML = rows
      .map((r) => {
        const phoneHtml = r.phone
          ? `<strong style="color:#0f766e; font-size:14.5px;">📞 ${esc(r.phone)}</strong>`
          : `<span class="muted">ยังไม่ระบุเบอร์</span>`;
        const copyBtn = r.phone
          ? `<button type="button" class="btn btn-secondary btn-xs" onclick="window.__copyPhone('${esc(r.phone)}')">คัดลอกเบอร์</button>`
          : `<span class="muted">-</span>`;
        return `<tr>
          <td><strong>${esc(r.hn)}</strong></td>
          <td><strong>${esc(r.display_name)}</strong></td>
          <td>${phoneHtml}</td>
          <td>${esc(r.address || "-")}</td>
          <td>${esc(r.last_checkin_thai || "-")}</td>
          <td>${copyBtn}</td>
        </tr>`;
      })
      .join("");
  }

  window.__copyPhone = async (phone) => {
    try {
      await navigator.clipboard.writeText(phone);
      showToast(`คัดลอกเบอร์ ${phone} แล้ว`);
    } catch {
      showToast(`เบอร์โทร: ${phone}`);
    }
  };

  onePhoneInput?.addEventListener("input", () => {
    clearTimeout(onePhoneTimer);
    onePhoneTimer = setTimeout(runOnePhoneSearch, 200);
  });
  onePhoneInput?.addEventListener("keydown", (e) => {
    if (e.key === "Enter") { e.preventDefault(); runOnePhoneSearch(); }
  });
  document.getElementById("btnOnePhoneSearch")?.addEventListener("click", runOnePhoneSearch);
  document.getElementById("btnOnePhoneClear")?.addEventListener("click", () => {
    if (onePhoneInput) onePhoneInput.value = "";
    onePhoneResults.classList.add("hidden");
    onePhoneBody.innerHTML = "";
  });
  document.getElementById("btnLoadMoreHistory").addEventListener("click", () => {
    historyLimit += 10;
    renderHistoryTable();
  });

  // =========================================================
  // STATISTICS REPORT (MONTH / QUARTER / YEAR / CUSTOM) - พ.ศ.
  // =========================================================
  const repMode = document.getElementById("repMode");
  const repMonth = document.getElementById("repMonth");
  const repQuarter = document.getElementById("repQuarter");
  const repYear = document.getElementById("repYear");
  const repFrom = document.getElementById("repFrom");
  const repTo = document.getElementById("repTo");

  repYear.value = String(parseInt(todayStr.slice(0, 4), 10) + 543);
  repMonth.value = todayStr.slice(5, 7);
  setBEDateValue(repFrom, todayStr.slice(0, 8) + "01");
  setBEDateValue(repTo, todayStr);

  function syncReportControls() {
    const m = repMode.value;
    repMonth.classList.toggle("hidden", m !== "month");
    repQuarter.classList.toggle("hidden", m !== "quarter");
    repYear.classList.toggle("hidden", m === "custom");
    repFrom.classList.toggle("hidden", m !== "custom");
    repTo.classList.toggle("hidden", m !== "custom");
  }
  repMode.addEventListener("change", syncReportControls);
  syncReportControls();

  function getReportRange() {
    const m = repMode.value;
    const defaultBE = parseInt(todayStr.slice(0, 4), 10) + 543;
    let beYear = parseInt(repYear.value || String(defaultBE), 10);
    if (beYear < 2400) beYear += 543;
    const y = beYear - 543;

    if (m === "month") {
      const mo = parseInt(repMonth.value, 10);
      const lastDay = new Date(y, mo, 0).getDate();
      const mm = String(mo).padStart(2, "0");
      return {
        from: `${y}-${mm}-01`,
        to: `${y}-${mm}-${String(lastDay).padStart(2, "0")}`,
        label: `รายเดือน: ${repMonth.options[repMonth.selectedIndex].text} พ.ศ. ${beYear}`,
      };
    }
    if (m === "quarter") {
      const q = parseInt(repQuarter.value, 10);
      const startMo = (q - 1) * 3 + 1;
      const endMo = startMo + 2;
      const lastDay = new Date(y, endMo, 0).getDate();
      return {
        from: `${y}-${String(startMo).padStart(2, "0")}-01`,
        to: `${y}-${String(endMo).padStart(2, "0")}-${String(lastDay).padStart(2, "0")}`,
        label: `รายไตรมาส: ไตรมาส ${q} ปี พ.ศ. ${beYear}`,
      };
    }
    if (m === "year") {
      return {
        from: `${y}-01-01`,
        to: `${y}-12-31`,
        label: `รายปี: พ.ศ. ${beYear}`,
      };
    }
    const fIso = getBEDateISO(repFrom);
    const tIso = getBEDateISO(repTo);
    return {
      from: fIso,
      to: tIso,
      label: `ช่วงเวลา: ${isoToThaiBE(fIso) || "-"} ถึง ${isoToThaiBE(tIso) || "-"}`,
    };
  }

  const printModal = document.getElementById("printModal");
  const printFrame = document.getElementById("printFrame");

  window.__openPrintPreview = (title, url) => {
    const sep = url.includes("?") ? "&" : "?";
    document.getElementById("printModalTitle").textContent = title || "ตัวอย่างก่อนพิมพ์ (A4)";
    printFrame.src = url + sep + "embed=1";
    printModal.classList.remove("hidden");
  };

  document.getElementById("btnClosePrintModal").addEventListener("click", () => {
    printModal.classList.add("hidden");
    printFrame.src = "about:blank";
  });

  document.getElementById("btnDoPrint").addEventListener("click", () => {
    if (printFrame.contentWindow) {
      printFrame.contentWindow.focus();
      printFrame.contentWindow.print();
    }
  });

  const reportModal = document.getElementById("reportModal");
  const closeRepModal = () => reportModal.classList.add("hidden");
  document.getElementById("btnCloseRepModal").addEventListener("click", closeRepModal);
  document.getElementById("btnCloseRepModal2").addEventListener("click", closeRepModal);

  function openPrintReport() {
    const r = getReportRange();
    const url = `/print/report?from=${encodeURIComponent(r.from)}&to=${encodeURIComponent(r.to)}&label=${encodeURIComponent(r.label)}`;
    closeRepModal();
    window.__openPrintPreview(`รายงานสถิติการฝากนอน (${r.label})`, url);
  }

  document.getElementById("btnPreviewReport").addEventListener("click", async () => {
    const r = getReportRange();
    const data = await apiFetch(`/api/report?from=${encodeURIComponent(r.from)}&to=${encodeURIComponent(r.to)}`);
    const rep = data.report;

    document.getElementById("repModalTitle").textContent = "สรุปสถิติ Infographic";
    document.getElementById("repModalSub").textContent = r.label;
    animateNumber(document.getElementById("rmTotal"), rep.total_stays);
    animateNumber(document.getElementById("rmActive"), rep.active_count);
    animateNumber(document.getElementById("rmOut"), rep.checked_out_count);
    document.getElementById("rmAvg").textContent = (rep.avg_stay_days || 0).toFixed(1);

    reportModal.classList.remove("hidden");
    renderDonutChart(rep.by_patient_type, rep.total_stays, "rmDonutWrap");
    renderBreakdown("rmReasonBars", rep.by_stay_reason, rep.total_stays);
  });

  document.getElementById("btnPrintReport").addEventListener("click", openPrintReport);
  document.getElementById("btnModalPrintReport").addEventListener("click", openPrintReport);

  // =========================================================
  // PHOTO UPLOAD & CANVAS CROP / ROTATE / BRIGHTNESS EDITOR
  // =========================================================
  const photoInput = document.getElementById("photoFileInput");
  const photoPreviewImg = document.getElementById("photoPreviewImg");
  const photoPlaceholder = document.getElementById("photoPlaceholder");
  const btnEditPhoto = document.getElementById("btnEditPhoto");
  const btnClearPhoto = document.getElementById("btnClearPhoto");
  const photoEditorBox = document.getElementById("photoEditorBox");
  const photoCanvas = document.getElementById("photoCanvas");
  const photoCtx = photoCanvas.getContext("2d");

  let editorImg = null;
  let edState = { zoom: 1, rotate: 0, bright: 100, offsetX: 0, offsetY: 0, dragging: false, lastX: 0, lastY: 0 };

  function setPhotoPreview(dataUrl) {
    document.getElementById("fPhotoData").value = dataUrl || "";
    if (dataUrl) {
      photoPreviewImg.src = dataUrl;
      photoPreviewImg.classList.remove("hidden");
      photoPlaceholder.classList.add("hidden");
      btnEditPhoto.classList.remove("hidden");
      btnClearPhoto.classList.remove("hidden");
    } else {
      photoPreviewImg.src = "";
      photoPreviewImg.classList.add("hidden");
      photoPlaceholder.classList.remove("hidden");
      btnEditPhoto.classList.add("hidden");
      btnClearPhoto.classList.add("hidden");
      photoEditorBox.classList.add("hidden");
    }
  }

  function drawEditorCanvas() {
    if (!editorImg) return;
    const w = photoCanvas.width;
    const h = photoCanvas.height;
    photoCtx.clearRect(0, 0, w, h);
    photoCtx.fillStyle = "#ffffff";
    photoCtx.fillRect(0, 0, w, h);

    photoCtx.save();
    photoCtx.filter = `brightness(${edState.bright}%)`;
    photoCtx.translate(w / 2 + edState.offsetX, h / 2 + edState.offsetY);
    photoCtx.rotate((edState.rotate * Math.PI) / 180);

    const baseScale = Math.max(w / editorImg.width, h / editorImg.height);
    const scale = baseScale * edState.zoom;
    const dw = editorImg.width * scale;
    const dh = editorImg.height * scale;
    photoCtx.drawImage(editorImg, -dw / 2, -dh / 2, dw, dh);
    photoCtx.restore();
  }

  function openPhotoEditorFromDataUrl(dataUrl) {
    const img = new Image();
    img.onload = () => {
      editorImg = img;
      edState = { zoom: 1, rotate: 0, bright: 100, offsetX: 0, offsetY: 0, dragging: false, lastX: 0, lastY: 0 };
      document.getElementById("edZoom").value = "1";
      document.getElementById("edBright").value = "100";
      photoEditorBox.classList.remove("hidden");
      drawEditorCanvas();
    };
    img.src = dataUrl;
  }

  photoInput.addEventListener("change", (e) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      openPhotoEditorFromDataUrl(reader.result);
    };
    reader.readAsDataURL(file);
    photoInput.value = "";
  });

  btnEditPhoto.addEventListener("click", () => {
    const cur = document.getElementById("fPhotoData").value;
    if (cur) openPhotoEditorFromDataUrl(cur);
  });

  btnClearPhoto.addEventListener("click", () => setPhotoPreview(""));

  document.getElementById("edZoom").addEventListener("input", (e) => {
    edState.zoom = parseFloat(e.target.value);
    drawEditorCanvas();
  });
  document.getElementById("edBright").addEventListener("input", (e) => {
    edState.bright = parseInt(e.target.value, 10);
    drawEditorCanvas();
  });
  document.getElementById("edRotateL").addEventListener("click", () => {
    edState.rotate = (edState.rotate - 90) % 360;
    drawEditorCanvas();
  });
  document.getElementById("edRotateR").addEventListener("click", () => {
    edState.rotate = (edState.rotate + 90) % 360;
    drawEditorCanvas();
  });
  document.getElementById("edApply").addEventListener("click", () => {
    const outCanvas = document.createElement("canvas");
    outCanvas.width = 360;
    outCanvas.height = 360;
    const outCtx = outCanvas.getContext("2d");
    outCtx.drawImage(photoCanvas, 0, 0, 360, 360);
    const jpegUrl = outCanvas.toDataURL("image/jpeg", 0.85);
    setPhotoPreview(jpegUrl);
    photoEditorBox.classList.add("hidden");
  });

  photoCanvas.addEventListener("mousedown", (e) => {
    edState.dragging = true;
    edState.lastX = e.clientX;
    edState.lastY = e.clientY;
  });
  window.addEventListener("mousemove", (e) => {
    if (!edState.dragging) return;
    edState.offsetX += e.clientX - edState.lastX;
    edState.offsetY += e.clientY - edState.lastY;
    edState.lastX = e.clientX;
    edState.lastY = e.clientY;
    drawEditorCanvas();
  });
  window.addEventListener("mouseup", () => {
    edState.dragging = false;
  });

  // =========================================================
  // THAI ADDRESS & TEMPLE AUTO-FILL
  // =========================================================
  const addrAutoInput = document.getElementById("addrAutoInput");
  const addrDrop = document.getElementById("addrSuggestDropdown");
  let addrTimer = null;

  function applySuggestion(s) {
    if (s.temple_name) document.getElementById("fTempleName").value = s.temple_name;
    if (s.tambon) document.getElementById("fTambon").value = s.tambon;
    if (s.amphoe) document.getElementById("fAmphoe").value = s.amphoe;
    if (s.province) document.getElementById("fProvince").value = s.province;
    if (s.zipcode) document.getElementById("fZipcode").value = s.zipcode;
    addrDrop.classList.add("hidden");
  }

  async function queryAddressSuggest(q) {
    q = q.trim();
    if (!q) {
      addrDrop.classList.add("hidden");
      return;
    }
    try {
      const data = await apiFetch(`/api/address-suggest?q=${encodeURIComponent(q)}`);
      const list = data.suggestions || [];
      if (list.length === 0) {
        addrDrop.classList.add("hidden");
        return;
      }
      addrDrop.innerHTML = list
        .map((s, idx) => {
          const text = [s.temple_name, s.tambon ? "ต." + s.tambon : "", s.amphoe ? "อ." + s.amphoe : "", s.province ? "จ." + s.province : "", s.zipcode]
            .filter(Boolean)
            .join(" ");
          return `<div class="suggest-item" data-idx="${idx}">${esc(text)}</div>`;
        })
        .join("");
      addrDrop.querySelectorAll(".suggest-item").forEach((el) => {
        el.addEventListener("click", () => applySuggestion(list[parseInt(el.dataset.idx, 10)]));
      });
      addrDrop.classList.remove("hidden");
    } catch {
      addrDrop.classList.add("hidden");
    }
  }

  addrAutoInput.addEventListener("input", () => {
    clearTimeout(addrTimer);
    addrTimer = setTimeout(() => queryAddressSuggest(addrAutoInput.value), 180);
  });
  ["fTempleName", "fTambon", "fZipcode"].forEach((id) => {
    document.getElementById(id).addEventListener("input", (e) => {
      clearTimeout(addrTimer);
      addrTimer = setTimeout(() => queryAddressSuggest(e.target.value), 240);
    });
  });

  // Modal Create / Edit
  const modal = document.getElementById("stayModal");
  const formError = document.getElementById("formError");
  const hnHint = document.getElementById("hnLookupHint");
  const activeWarn = document.getElementById("activeStayWarning");

  function openModal(stay = null) {
    formError.classList.add("hidden");
    activeWarn.classList.add("hidden");
    addrDrop.classList.add("hidden");
    photoEditorBox.classList.add("hidden");
    hnHint.textContent = "";
    hnHint.className = "hint";

    document.getElementById("stayForm").reset();
    if (stay) {
      document.getElementById("modalTitle").textContent = `แก้ไขรายการฝากนอน #${stay.id}`;
      document.getElementById("stayId").value = stay.id;
      document.getElementById("stayVersion").value = stay.version || 0;
      document.getElementById("stayStatus").value = stay.status;
      document.getElementById("fHN").value = stay.hn;
      document.getElementById("fHN").readOnly = true;
      document.getElementById("fPrefix").value = stay.title_prefix || "";
      document.getElementById("fFullName").value = stay.full_name || "";
      document.getElementById("fIDCard").value = stay.id_card || "";
      document.getElementById("fBirthDate").value = isoToThaiBE(stay.birth_date || "");
      document.getElementById("fAgeText").value = stay.age_text || "";
      document.getElementById("fGender").value = stay.gender || "";
      document.getElementById("fPhone").value = stay.phone || "";
      document.getElementById("fTempleName").value = stay.temple_name || stay.address || "";
      document.getElementById("fTambon").value = stay.tambon || "";
      document.getElementById("fAmphoe").value = stay.amphoe || "";
      document.getElementById("fProvince").value = stay.province || "";
      document.getElementById("fZipcode").value = stay.zipcode || "";
      setBEDateValue(document.getElementById("fCheckin"), stay.checkin_date || todayStr);
      setBEDateValue(document.getElementById("fPlannedCheckout"), stay.planned_checkout_date || "");
      document.getElementById("fBedNo").value = stay.bed_no || "";
      document.getElementById("fPatientType").value = stay.patient_type;
      document.getElementById("fStayReason").value = stay.stay_reason;
      document.getElementById("fStayDetail").value = stay.stay_detail || "";
      document.getElementById("btnDeleteStay").classList.remove("hidden");
      setPhotoPreview(stay.photo_data || "");
    } else {
      document.getElementById("modalTitle").textContent = "รับฝากนอนใหม่";
      document.getElementById("stayId").value = "";
      document.getElementById("stayVersion").value = "0";
      document.getElementById("stayStatus").value = "ACTIVE";
      document.getElementById("fHN").readOnly = false;
      setBEDateValue(document.getElementById("fCheckin"), todayStr);
      setBEDateValue(document.getElementById("fPlannedCheckout"), "");
      document.getElementById("btnDeleteStay").classList.add("hidden");
      setPhotoPreview("");
    }
    modal.classList.remove("hidden");
    if (!stay) document.getElementById("fHN").focus();
  }

  function closeModal() {
    modal.classList.add("hidden");
  }

  document.getElementById("btnNewStay").addEventListener("click", () => openModal(null));
  document.getElementById("btnCloseModal").addEventListener("click", closeModal);
  document.getElementById("btnCancelModal").addEventListener("click", closeModal);

  async function lookupHN() {
    const hn = document.getElementById("fHN").value.trim().toUpperCase();
    if (!hn) return;
    hnHint.textContent = "กำลังค้นหาจาก HIS...";
    hnHint.className = "hint";
    activeWarn.classList.add("hidden");

    try {
      const data = await apiFetch(`/api/patient-lookup?hn=${encodeURIComponent(hn)}`);
      if (!data.found) {
        hnHint.textContent = data.error || "ไม่พบข้อมูล HN นี้ใน HIS (กรอกข้อมูลเองได้)";
        hnHint.className = "hint err";
        return;
      }
      const p = data.patient;
      document.getElementById("fHN").value = p.hn;
      document.getElementById("fPrefix").value = p.title_prefix || "";
      document.getElementById("fFullName").value = p.full_name || "";
      document.getElementById("fBirthDate").value = isoToThaiBE(p.birth_date || "");
      document.getElementById("fAgeText").value = p.age_text || "";
      document.getElementById("fGender").value = p.gender || "";
      if (p.id_card) document.getElementById("fIDCard").value = p.id_card;
      if (p.temple_name || p.address) document.getElementById("fTempleName").value = p.temple_name || p.address;
      if (p.tambon) document.getElementById("fTambon").value = p.tambon;
      if (p.amphoe) document.getElementById("fAmphoe").value = p.amphoe;
      if (p.province) document.getElementById("fProvince").value = p.province;
      if (p.zipcode) document.getElementById("fZipcode").value = p.zipcode;
      if (p.phone) document.getElementById("fPhone").value = p.phone;
      if (p.photo_data) setPhotoPreview(p.photo_data);

      hnHint.textContent = p.source === "his" ? "✓ ดึงข้อมูลจาก HIS สำเร็จ" : "✓ พบข้อมูลเดิมในเครื่อง";
      hnHint.className = "hint ok";

      if (data.active_stay) {
        activeWarn.textContent = `หมายเหตุ: HN ${p.hn} มีรายการกำลังฝากนอนอยู่แล้ว (เข้าพักวันที่ ${data.active_stay.checkin_date})`;
        activeWarn.classList.remove("hidden");
      }
    } catch (err) {
      hnHint.textContent = err.message;
      hnHint.className = "hint err";
    }
  }

  document.getElementById("btnLookupHN").addEventListener("click", lookupHN);
  document.getElementById("fHN").addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      lookupHN();
    }
  });

  document.getElementById("fBirthDate").addEventListener("input", (e) => {
    const iso = thaiBEToISO(e.target.value);
    document.getElementById("fAgeText").value = calcAgeTextFromISO(iso);
  });

  document.getElementById("stayForm").addEventListener("submit", async (e) => {
    e.preventDefault();
    formError.classList.add("hidden");
    const id = document.getElementById("stayId").value;

    const payload = {
      hn: document.getElementById("fHN").value.trim().toUpperCase(),
      title_prefix: document.getElementById("fPrefix").value.trim(),
      full_name: document.getElementById("fFullName").value.trim(),
      id_card: document.getElementById("fIDCard").value.trim(),
      photo_data: document.getElementById("fPhotoData").value,
      birth_date: thaiBEToISO(document.getElementById("fBirthDate").value),
      gender: document.getElementById("fGender").value,
      temple_name: document.getElementById("fTempleName").value.trim(),
      tambon: document.getElementById("fTambon").value.trim(),
      amphoe: document.getElementById("fAmphoe").value.trim(),
      province: document.getElementById("fProvince").value.trim(),
      zipcode: document.getElementById("fZipcode").value.trim(),
      phone: document.getElementById("fPhone").value.trim(),
      checkin_date: getBEDateISO(document.getElementById("fCheckin")),
      planned_checkout_date: getBEDateISO(document.getElementById("fPlannedCheckout")),
      bed_no: document.getElementById("fBedNo").value.trim(),
      patient_type: document.getElementById("fPatientType").value,
      stay_reason: document.getElementById("fStayReason").value,
      stay_detail: document.getElementById("fStayDetail").value.trim(),
      status: document.getElementById("stayStatus").value || "ACTIVE",
      version: parseInt(document.getElementById("stayVersion").value || "0", 10),
    };

    try {
      if (id) {
        await apiFetch(`/api/stays/${id}`, {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
      } else {
        await apiFetch("/api/stays", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
      }
      closeModal();
      await loadDashboard();
      if (document.getElementById("tab-history").classList.contains("active")) {
        await loadHistory();
      }
    } catch (err) {
      formError.textContent = err.message;
      formError.classList.remove("hidden");
    }
  });

  window.__editStay = (id, source) => {
    const list = source === "history" ? historyStaysCache : activeStaysCache;
    const found = list.find((x) => x.id === id);
    if (found) openModal(found);
  };

  window.__checkoutStay = async (id, hn) => {
    const dt = prompt(`ยืนยันจำหน่าย/กลับวัด สำหรับ HN ${hn}\nวันที่ออกจริง (วว-ดด-พ.ศ.):`, isoToThaiBE(todayStr));
    if (!dt) return;
    await apiFetch(`/api/stays/${id}/checkout`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ actual_checkout_date: thaiBEToISO(dt.trim()) }),
    });
    await loadDashboard();
  };

  window.__deleteStay = async (id, name, hn) => {
    const label = name ? `${name} (HN: ${hn})` : `HN: ${hn}`;
    const ok = await showConfirmDialog({
      title: "ยืนยันการลบข้อมูล",
      message: `ข้อมูล <strong>${esc(label)}</strong> จะถูกลบออก<br>ต้องการดำเนินการต่อหรือไม่?`,
      okLabel: "ยืนยันลบข้อมูล",
      okClass: "btn-danger",
      icon: "🗑️",
    });
    if (!ok) return;
    await apiFetch(`/api/stays/${id}/delete`, { method: "POST" });
    showToast(`ลบข้อมูล ${label} ออกแล้ว`);
    await loadDashboard();
    if (document.getElementById("tab-history").classList.contains("active")) {
      await loadHistory(false);
    }
  };

  document.getElementById("btnDeleteStay").addEventListener("click", async () => {
    const id = document.getElementById("stayId").value;
    const hn = document.getElementById("fHN").value;
    const prefix = document.getElementById("fPrefix").value.trim();
    const fname = document.getElementById("fFullName").value.trim();
    const name = prefix ? `${prefix} ${fname}` : fname;
    if (!id) return;
    const label = name ? `${name} (HN: ${hn})` : `HN: ${hn}`;
    const ok = await showConfirmDialog({
      title: "ยืนยันการลบข้อมูล",
      message: `ข้อมูล <strong>${esc(label)}</strong> จะถูกลบออก<br>ต้องการดำเนินการต่อหรือไม่?`,
      okLabel: "ยืนยันลบข้อมูล",
      okClass: "btn-danger",
      icon: "🗑️",
    });
    if (!ok) return;
    await apiFetch(`/api/stays/${id}/delete`, { method: "POST" });
    closeModal();
    showToast(`ลบข้อมูล ${label} ออกแล้ว`);
    await loadDashboard();
    if (document.getElementById("tab-history").classList.contains("active")) {
      await loadHistory(false);
    }
  });

  // =========================================================
  // BACKUP & RESTORE (ADMIN ONLY)
  // =========================================================
  const bkStatus = document.getElementById("bkStatusMsg");
  const btnCreateBackup = document.getElementById("btnCreateBackup");

  function showBkMsg(msg, isError = false) {
    if (!bkStatus) return;
    bkStatus.textContent = msg;
    bkStatus.className = "alert " + (isError ? "alert-error" : "alert-warn");
    bkStatus.classList.remove("hidden");
  }

  async function refreshBackupList() {
    if (userRole !== "admin") return;
    const data = await apiFetch("/api/backup/list", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({}),
    });

    const tbody = document.getElementById("bkFileListBody");
    if (!tbody) return;
    const files = data.files || [];
    if (files.length === 0) {
      tbody.innerHTML = `<tr><td colspan="4" class="muted" style="text-align:center;">ยังไม่มีไฟล์สำรองใน Folder Backup</td></tr>`;
      return;
    }

    tbody.innerHTML = files
      .map((f) => {
        const kb = Math.max(1, Math.round(f.size / 1024));
        return `<tr>
          <td><strong>${esc(f.name)}</strong></td>
          <td>${kb.toLocaleString()} KB</td>
          <td>${esc(f.mod_time)}</td>
          <td>
            <div class="action-group">
              <button type="button" class="btn btn-ghost btn-xs" onclick="window.__dlBackup('${esc(f.name)}')">ดาวน์โหลด</button>
              <button type="button" class="btn btn-secondary btn-xs" onclick="window.__restoreFromFolder('${esc(f.name)}', 'insert')">เพิ่มข้อมูล (Insert)</button>
              <button type="button" class="btn btn-danger btn-xs" onclick="window.__restoreFromFolder('${esc(f.name)}', 'replace')">ทดแทนเดิม (Replace)</button>
            </div>
          </td>
        </tr>`;
      })
      .join("");
  }

  async function downloadProtectedExport(endpoint, fallbackName) {
    const res = await fetch(endpoint, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({}),
    });
    if (!res.ok) {
      showBkMsg("ไม่มีสิทธิ์นำออกข้อมูล", true);
      return;
    }
    const disp = res.headers.get("Content-Disposition") || "";
    const m = disp.match(/filename="([^"]+)"/);
    const filename = m ? m[1] : fallbackName;
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    a.click();
    URL.revokeObjectURL(url);
  }

  document.getElementById("btnBackupExportCSV")?.addEventListener("click", () => {
    downloadProtectedExport("/api/backup/export-csv", "monk_stay.csv");
  });
  document.getElementById("btnBackupExportJSON")?.addEventListener("click", () => {
    downloadProtectedExport("/api/backup/export-json", "monk_stay.json");
  });

  btnCreateBackup?.addEventListener("click", async () => {
    try {
      const data = await apiFetch("/api/backup/create", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({}),
      });
      await refreshBackupList();
      showBkMsg(`สำรองฐานข้อมูลสำเร็จ: ${data.dir}/${data.filename}`);
    } catch (err) {
      showBkMsg(err.message, true);
    }
  });

  window.__dlBackup = async (filename) => {
    const res = await fetch("/api/backup/download", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ filename }),
    });
    if (!res.ok) {
      showBkMsg("ดาวน์โหลดไฟล์ไม่สำเร็จ", true);
      return;
    }
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    a.click();
    URL.revokeObjectURL(url);
  };

  async function runRestore(formData, mode) {
    const label = mode === "replace" ? "ทดแทนข้อมูลเดิมทั้งหมด (Replace)" : "เพิ่มข้อมูลใหม่ต่อจากเดิม (Insert)";
    const ok = await showConfirmDialog({
      title: "ยืนยันการกู้คืนฐานข้อมูล",
      message: `ต้องการนำเข้าแบบ <strong>${label}</strong> ใช่หรือไม่?`,
      okLabel: "ยืนยัน",
      okClass: mode === "replace" ? "btn-danger" : "btn-primary",
      icon: "💾",
    });
    if (!ok) return;

    formData.set("mode", mode);

    try {
      const data = await apiFetch("/api/backup/restore", {
        method: "POST",
        body: formData,
      });
      const r = data.result;
      await Promise.all([loadOptions(), loadDashboard(), refreshBackupList(), loadUsers()]);
      let msg = `กู้คืนแบบ ${r.mode.toUpperCase()} สำเร็จ (เพิ่มผู้ป่วย ${r.patients_added} ราย, รายการฝากนอน ${r.stays_added} รายการ)`;
      if (data.safety_file) msg += ` · สำรองข้อมูลเดิมไว้ที่ ${data.safety_file}`;
      showBkMsg(msg);
    } catch (err) {
      showBkMsg(err.message, true);
    }
  }

  window.__restoreFromFolder = (filename, mode) => {
    const fd = new FormData();
    fd.set("filename", filename);
    runRestore(fd, mode);
  };

  document.getElementById("btnUploadInsert")?.addEventListener("click", () => {
    const file = document.getElementById("bkUploadFile").files?.[0];
    if (!file) return showBkMsg("กรุณาเลือกไฟล์ .enc หรือ .db ก่อน", true);
    const fd = new FormData();
    fd.set("file", file);
    runRestore(fd, "insert");
  });

  document.getElementById("btnUploadReplace")?.addEventListener("click", () => {
    const file = document.getElementById("bkUploadFile").files?.[0];
    if (!file) return showBkMsg("กรุณาเลือกไฟล์ .enc หรือ .db ก่อน", true);
    const fd = new FormData();
    fd.set("file", file);
    runRestore(fd, "replace");
  });

  // =========================================================
  // USER & ROLE MANAGEMENT (ADMIN ONLY)
  // =========================================================
  const userStatus = document.getElementById("userStatusMsg");

  function showUserMsg(msg, isError = false) {
    if (!userStatus) return;
    userStatus.textContent = msg;
    userStatus.className = "alert " + (isError ? "alert-error" : "alert-warn");
    userStatus.classList.remove("hidden");
  }

  async function loadUsers() {
    if (userRole !== "admin") return;
    const tbody = document.getElementById("usersListBody");
    if (!tbody) return;
    const data = await apiFetch("/api/users");
    const users = data.users || [];
    tbody.innerHTML = users
      .map((u) => {
        const isSelf = u.username.toLowerCase() === currentUsername.toLowerCase();
        const typeLabel = u.has_local_pass ? "รหัสเฉพาะระบบ" : "รหัสโรงพยาบาล";
        const statusBadge = u.is_active
          ? '<span class="badge badge-active">ใช้งานปกติ</span>'
          : '<span class="badge badge-cancel">ถูกระงับ (Ban)</span>';
        const banBtn = u.is_active
          ? `<button type="button" class="btn btn-amber btn-xs" onclick="window.__toggleBanUser('${esc(u.username)}', false)">ระงับ (Ban)</button>`
          : `<button type="button" class="btn btn-secondary btn-xs" onclick="window.__toggleBanUser('${esc(u.username)}', true)">ปลดระงับ</button>`;
        return `<tr>
          <td><strong>${esc(u.username)}</strong> ${isSelf ? '<span class="badge badge-today">คุณ</span>' : ""}</td>
          <td>${esc(u.display_name || "-")}</td>
          <td><span class="badge badge-out">${typeLabel}</span></td>
          <td>${statusBadge}</td>
          <td>
            <select onchange="window.__changeUserRole('${esc(u.username)}', this.value)" ${isSelf ? "disabled" : ""}>
              <option value="user" ${u.role === "user" ? "selected" : ""}>User</option>
              <option value="super" ${u.role === "super" ? "selected" : ""}>Super User</option>
              <option value="admin" ${u.role === "admin" ? "selected" : ""}>Admin</option>
            </select>
          </td>
          <td>
            ${isSelf ? '<span class="muted">-</span>' : `<div class="action-group">${banBtn}<button type="button" class="btn btn-danger btn-xs" onclick="window.__deleteUser('${esc(u.username)}')">ลบ</button></div>`}
          </td>
        </tr>`;
      })
      .join("");
  }

  document.getElementById("formAddUser")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    try {
      await apiFetch("/api/users", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          username: document.getElementById("uUsername").value.trim(),
          display_name: document.getElementById("uDisplayName").value.trim(),
          role: document.getElementById("uRole").value,
          local_password: document.getElementById("uLocalPass").value,
          is_active: true,
        }),
      });
      document.getElementById("formAddUser").reset();
      await loadUsers();
      showUserMsg("บันทึกข้อมูลผู้ใช้และสิทธิ์เรียบร้อยแล้ว");
    } catch (err) {
      showUserMsg(err.message, true);
    }
  });

  window.__changeUserRole = async (username, role) => {
    try {
      await apiFetch(`/api/users/${encodeURIComponent(username)}/role`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ role }),
      });
      showToast(`อัปเดตสิทธิ์ของ ${username} เป็น ${role.toUpperCase()} แล้ว`);
    } catch (err) {
      showUserMsg(err.message, true);
      await loadUsers();
    }
  };

  window.__toggleBanUser = async (username, nextActive) => {
    const title = nextActive ? "ยืนยันปลดระงับผู้ใช้" : "ยืนยันระงับการใช้งาน (Ban)";
    const msg = nextActive
      ? `ต้องการปลดระงับให้ <strong>${esc(username)}</strong> กลับมาใช้งานได้ใช่หรือไม่?`
      : `ต้องการระงับการใช้งาน (Ban) ของ <strong>${esc(username)}</strong> ใช่หรือไม่?`;
    const ok = await showConfirmDialog({
      title,
      message: msg,
      okLabel: nextActive ? "ปลดระงับ" : "ยืนยันระงับ (Ban)",
      okClass: nextActive ? "btn-primary" : "btn-danger",
      icon: nextActive ? "✅" : "🚫",
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/users/${encodeURIComponent(username)}/status`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ is_active: nextActive }),
      });
      await loadUsers();
      showToast(nextActive ? `ปลดระงับ ${username} แล้ว` : `ระงับการใช้งาน ${username} แล้ว`);
    } catch (err) {
      showUserMsg(err.message, true);
    }
  };

  window.__deleteUser = async (username) => {
    const ok = await showConfirmDialog({
      title: "ยืนยันลบผู้ใช้งาน",
      message: `ต้องการลบผู้ใช้ <strong>${esc(username)}</strong> ออกจากระบบใช่หรือไม่?`,
      okLabel: "ยืนยันลบ",
      okClass: "btn-danger",
      icon: "🗑️",
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/users/${encodeURIComponent(username)}`, { method: "DELETE" });
      await loadUsers();
      showToast(`ลบผู้ใช้ ${username} แล้ว`);
    } catch (err) {
      showUserMsg(err.message, true);
    }
  };

  // =========================================================
  // AMBIENT SCREENSAVER (DEFAULT 0.5 MIN)
  // =========================================================
  const IDLE_KEY = "motel_idle_minutes";
  let idleTimer = null;

  function getIdleMinutes() {
    const raw = localStorage.getItem(IDLE_KEY);
    if (raw === null) return 0.5;
    const val = parseFloat(raw);
    return Number.isFinite(val) && val >= 0 ? val : 0.5;
  }

  function resetIdleTimer() {
    if (document.body.classList.contains("idle-mode")) {
      document.body.classList.remove("idle-mode");
    }
    clearTimeout(idleTimer);
    const mins = getIdleMinutes();
    if (mins > 0) {
      idleTimer = setTimeout(() => {
        document.body.classList.add("idle-mode");
      }, Math.round(mins * 60 * 1000));
    }
  }

  const idleInput = document.getElementById("idleMinutesInput");
  if (idleInput) {
    idleInput.value = String(getIdleMinutes());
    document.getElementById("formIdleSetting").addEventListener("submit", (e) => {
      e.preventDefault();
      let val = parseFloat(idleInput.value);
      if (!Number.isFinite(val) || val < 0) val = 0.5;
      localStorage.setItem(IDLE_KEY, String(val));
      idleInput.value = String(val);
      resetIdleTimer();
      showToast(val > 0 ? `ตั้งค่าพักหน้าจอ ${val} นาที เรียบร้อยแล้ว` : "ปิดโหมดพักหน้าจอแล้ว");
    });
  }

  ["mousemove", "mousedown", "keydown", "touchstart", "wheel", "scroll"].forEach((ev) => {
    window.addEventListener(ev, resetIdleTimer, { passive: true });
  });
  resetIdleTimer();

  // Subtle depth parallax on mouse move (farthest layers shift more, foreground stays grounded)
  const sceneBg = document.querySelector(".scene-bg");
  if (sceneBg) {
    window.addEventListener("mousemove", (e) => {
      const nx = (e.clientX / window.innerWidth - 0.5) * 14;
      const ny = (e.clientY / window.innerHeight - 0.5) * 8;
      sceneBg.style.setProperty("--px", nx.toFixed(2) + "px");
      sceneBg.style.setProperty("--py", ny.toFixed(2) + "px");
    }, { passive: true });
  }

  // =========================================================
  // CONFIDENTIAL PATIENT REGISTRY & DOCUMENT VAULT (SUPER / ADMIN)
  // =========================================================
  let vaultPatientsCache = [];
  let vaultLimit = 10;
  let currentVaultPatient = null;
  let currentPreviewBlobUrl = null;

  async function loadVaultPatients(resetLimit = true) {
    if (userRole !== "super" && userRole !== "admin") return;
    const searchEl = document.getElementById("vaultSearch");
    if (!searchEl) return;
    if (resetLimit) vaultLimit = 10;
    const q = searchEl.value.trim();
    const data = await apiFetch("/api/vault/patients", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ q }),
    });
    vaultPatientsCache = data.patients || [];
    renderVaultPatientsTable();
  }

  function renderVaultPatientsTable() {
    const tbody = document.getElementById("vaultPatientsBody");
    if (!tbody) return;
    const moreBar = document.getElementById("vaultMoreBar");
    const moreCount = document.getElementById("vaultMoreCount");
    if (vaultPatientsCache.length === 0) {
      tbody.innerHTML = `<tr><td colspan="6" class="muted" style="text-align:center;">ไม่พบข้อมูลผู้ป่วย</td></tr>`;
      moreBar.classList.add("hidden");
      return;
    }

    const visible = vaultPatientsCache.slice(0, vaultLimit);
    if (vaultPatientsCache.length > visible.length) {
      moreCount.textContent = `แสดง ${visible.length} จากทั้งหมด ${vaultPatientsCache.length} ราย`;
      moreBar.classList.remove("hidden");
    } else {
      moreBar.classList.add("hidden");
    }

    tbody.innerHTML = visible
      .map((p) => {
        const avatar = p.photo_data
          ? `<img class="avatar-sm" src="${p.photo_data}" alt="">`
          : `<div class="avatar-empty">รูป</div>`;
        return `<tr>
          <td><div class="thumb-cell">${avatar}<strong>${esc(p.hn)}</strong></div></td>
          <td>
            <div><strong>${esc(p.display_name || displayFullName(p))}</strong></div>
            <div class="muted">${esc(p.age_text || "-")} (เกิด ${esc(p.birth_date_thai || "-")})</div>
          </td>
          <td>${esc(p.id_card || "-")}</td>
          <td><div>${esc(p.address || "-")}</div><div class="muted">Tel: ${esc(p.phone || "-")}</div></td>
          <td><span class="badge ${p.doc_count > 0 ? "badge-active" : "badge-out"}">${p.doc_count} ไฟล์</span></td>
          <td>
            <button type="button" class="btn btn-primary btn-xs" onclick="window.__openPatientVault('${esc(p.hn)}')">📁 แฟ้มเอกสารลับ</button>
          </td>
        </tr>`;
      })
      .join("");
  }

  document.getElementById("btnVaultRefresh")?.addEventListener("click", () => loadVaultPatients(true));
  document.getElementById("vaultSearch")?.addEventListener("keydown", (e) => {
    if (e.key === "Enter") { e.preventDefault(); loadVaultPatients(true); }
  });
  document.getElementById("btnLoadMoreVault")?.addEventListener("click", () => {
    vaultLimit += 10;
    renderVaultPatientsTable();
  });

  async function refreshPatientDocs(hn) {
    const data = await apiFetch("/api/vault/docs/list", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ hn }),
    });
    const docs = data.docs || [];
    const tbody = document.getElementById("pvDocsBody");
    if (docs.length === 0) {
      tbody.innerHTML = `<tr><td colspan="5" class="muted" style="text-align:center;">ยังไม่มีเอกสารลับในแฟ้มนี้</td></tr>`;
      return;
    }
    tbody.innerHTML = docs
      .map((d) => {
        const kb = Math.max(1, Math.round(d.file_size / 1024));
        return `<tr>
          <td><span class="badge badge-active">${esc(d.doc_type)}</span></td>
          <td><div><strong>${esc(d.file_name)}</strong></div><div class="muted">${kb.toLocaleString()} KB</div></td>
          <td>${esc(d.note || "-")}</td>
          <td><div>${esc(d.created_at)}</div><div class="muted">โดย ${esc(d.uploaded_by)}</div></td>
          <td>
            <div class="action-group">
              <button type="button" class="btn btn-secondary btn-xs" onclick="window.__viewVaultDoc(${d.id}, '${esc(d.file_name)}', '${esc(d.mime_type)}')">เปิดดู</button>
              <button type="button" class="btn btn-primary btn-xs" onclick="window.__printVaultDoc(${d.id}, '${esc(d.file_name)}', '${esc(d.mime_type)}')">พิมพ์</button>
              <button type="button" class="btn btn-danger btn-xs" onclick="window.__delVaultDoc(${d.id}, '${esc(d.file_name)}')">ลบ</button>
            </div>
          </td>
        </tr>`;
      })
      .join("");
  }

  window.__openPatientVault = async (hn) => {
    const p = vaultPatientsCache.find((x) => x.hn === hn);
    if (!p) return;
    currentVaultPatient = p;
    document.getElementById("pvTitle").textContent = `แฟ้มเอกสารลับ: ${p.display_name || displayFullName(p)}`;
    document.getElementById("pvSub").textContent = `HN: ${p.hn} · เข้าพัก ${p.stay_count} ครั้ง`;
    const avatar = p.photo_data
      ? `<img src="${p.photo_data}" style="width:72px;height:72px;border-radius:10px;object-fit:cover;border:1px solid #cbd5e1;" alt="">`
      : `<div class="avatar-empty" style="width:72px;height:72px;border-radius:10px;">ไม่มีรูป</div>`;
    document.getElementById("pvProfileCard").innerHTML = `
      ${avatar}
      <div style="flex:1; min-width:220px; font-size:13px; line-height:1.6;">
        <div><strong>HN:</strong> ${esc(p.hn)} &nbsp;|&nbsp; <strong>บัตร ปชช./Passport:</strong> ${esc(p.id_card || "-")}</div>
        <div><strong>วันเกิด (พ.ศ.):</strong> ${esc(p.birth_date_thai || "-")} (${esc(p.age_text || "-")}) &nbsp;|&nbsp; <strong>โทร:</strong> ${esc(p.phone || "-")}</div>
        <div><strong>ที่อยู่ / วัด:</strong> ${esc(p.address || "-")}</div>
      </div>
    `;
    document.getElementById("pvUploadMsg").textContent = "";
    document.getElementById("formUploadDoc").reset();
    document.getElementById("patientVaultModal").classList.remove("hidden");
    await refreshPatientDocs(p.hn);
  };

  document.getElementById("btnClosePvModal")?.addEventListener("click", () => {
    document.getElementById("patientVaultModal").classList.add("hidden");
  });

  document.getElementById("formUploadDoc")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!currentVaultPatient) return;
    const files = document.getElementById("docFileInput").files;
    if (!files || files.length === 0) return;
    const hint = document.getElementById("pvUploadMsg");
    hint.textContent = `กำลังเข้ารหัสและบันทึก ${files.length} ไฟล์...`;
    hint.className = "hint";

    const fd = new FormData();
    fd.set("hn", currentVaultPatient.hn);
    fd.set("doc_type", document.getElementById("docTypeSelect").value);
    fd.set("note", document.getElementById("docNoteInput").value.trim());
    for (const file of files) {
      fd.append("file", file);
    }

    try {
      const res = await apiFetch("/api/vault/docs/upload", { method: "POST", body: fd });
      hint.textContent = `✓ เข้ารหัสและบันทึก ${res.uploaded || files.length} ไฟล์สำเร็จ`;
      hint.className = "hint ok";
      document.getElementById("formUploadDoc").reset();
      await Promise.all([refreshPatientDocs(currentVaultPatient.hn), loadVaultPatients(false)]);
    } catch (err) {
      hint.textContent = err.message;
      hint.className = "hint err";
    }
  });

  function printBlobDocument(blobUrl, mimeType) {
    if (mimeType === "application/pdf") {
      const pdfFrame = document.querySelector("#docPreviewBody iframe");
      if (pdfFrame && pdfFrame.contentWindow) {
        pdfFrame.contentWindow.focus();
        pdfFrame.contentWindow.print();
        return;
      }
    }
    const hiddenFrame = document.createElement("iframe");
    hiddenFrame.style.position = "fixed";
    hiddenFrame.style.width = "0";
    hiddenFrame.style.height = "0";
    hiddenFrame.style.border = "0";
    document.body.appendChild(hiddenFrame);

    if (mimeType === "application/pdf") {
      hiddenFrame.onload = () => {
        hiddenFrame.contentWindow.focus();
        hiddenFrame.contentWindow.print();
        setTimeout(() => hiddenFrame.remove(), 3000);
      };
      hiddenFrame.src = blobUrl;
    } else {
      const doc = hiddenFrame.contentWindow.document;
      doc.open();
      doc.write(`<!DOCTYPE html><html><head><style>@page{margin:10mm;}body{margin:0;display:flex;align-items:center;justify-content:center;min-height:100vh;}img{max-width:100%;max-height:95vh;object-fit:contain;}</style></head><body><img src="${blobUrl}" onload="window.focus();window.print();"></body></html>`);
      doc.close();
      setTimeout(() => hiddenFrame.remove(), 4000);
    }
  }

  window.__printVaultDoc = async (docId, fileName, mimeType) => {
    const res = await fetch("/api/vault/docs/view", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ doc_id: docId }),
    });
    if (!res.ok) {
      showToast("ไม่สามารถพิมพ์เอกสารได้");
      return;
    }
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    printBlobDocument(url, mimeType);
    setTimeout(() => URL.revokeObjectURL(url), 10000);
  };

  window.__viewVaultDoc = async (docId, fileName, mimeType) => {
    const res = await fetch("/api/vault/docs/view", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ doc_id: docId }),
    });
    if (!res.ok) {
      showToast("ไม่สามารถเปิดเอกสารได้");
      return;
    }
    const blob = await res.blob();
    if (currentPreviewBlobUrl) URL.revokeObjectURL(currentPreviewBlobUrl);
    currentPreviewBlobUrl = URL.createObjectURL(blob);

    document.getElementById("docPreviewTitle").textContent = fileName;
    const body = document.getElementById("docPreviewBody");
    if (mimeType === "application/pdf") {
      body.innerHTML = `<iframe src="${currentPreviewBlobUrl}" style="width:100%;height:100%;border:none;"></iframe>`;
    } else {
      body.innerHTML = `<img src="${currentPreviewBlobUrl}" style="max-width:100%;max-height:100%;object-fit:contain;" alt="">`;
    }

    document.getElementById("btnDocPrint").onclick = () => {
      printBlobDocument(currentPreviewBlobUrl, mimeType);
    };
    document.getElementById("btnDocDownload").onclick = () => {
      const a = document.createElement("a");
      a.href = currentPreviewBlobUrl;
      a.download = fileName;
      a.click();
    };
    document.getElementById("docPreviewModal").classList.remove("hidden");
  };

  document.getElementById("btnCloseDocPreview")?.addEventListener("click", () => {
    document.getElementById("docPreviewModal").classList.add("hidden");
    document.getElementById("docPreviewBody").innerHTML = "";
    if (currentPreviewBlobUrl) {
      URL.revokeObjectURL(currentPreviewBlobUrl);
      currentPreviewBlobUrl = null;
    }
  });

  window.__delVaultDoc = async (docId, fileName) => {
    if (!currentVaultPatient) return;
    const ok = await showConfirmDialog({
      title: "ยืนยันลบเอกสารลับ",
      message: `ต้องการลบไฟล์ <strong>${esc(fileName)}</strong> ใช่หรือไม่?`,
      okLabel: "ยืนยันลบ",
      okClass: "btn-danger",
      icon: "🗑️",
    });
    if (!ok) return;
    await apiFetch("/api/vault/docs/delete", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ doc_id: docId }),
    });
    showToast(`ลบเอกสาร ${fileName} แล้ว`);
    await Promise.all([refreshPatientDocs(currentVaultPatient.hn), loadVaultPatients(false)]);
  };

  const appVersion = document.querySelector("main.container")?.dataset.version || "";

  (async () => {
    await loadOptions();
    await loadDashboard();
    startLiveSync();
    initAutoUpdate();
    initAdminGovernance();
    initCloudSync();
    initSmartSyncActivity();
  })();

  function startLiveSync() {
    const badge = document.getElementById("syncBadge");
    if (typeof EventSource === "undefined") return;
    let reloadTimer = null;
    const es = new EventSource("/api/events");

    es.addEventListener("connected", (e) => {
      const serverVer = (e.data || "").trim();
      if (serverVer && appVersion && serverVer !== appVersion) {
        if (badge) badge.textContent = "🔄 อัปเดตหน้าจอ...";
        setTimeout(() => {
          window.location.replace(window.location.pathname + "?v=" + encodeURIComponent(serverVer));
        }, 500);
        return;
      }
      if (badge) badge.textContent = "🟢 ซิงค์สด";
    });
    es.onerror = () => {
      if (badge) badge.textContent = "🟡 กำลังเชื่อมต่อใหม่...";
    };
    es.addEventListener("server_updating", () => {
      if (badge) badge.textContent = "🔄 เซิร์ฟเวอร์กำลังอัปเดต...";
    });
    es.addEventListener("force_resync", async () => {
      document.querySelectorAll(".modal").forEach((m) => m.classList.add("hidden"));
      currentVaultPatient = null;
      showToast("🔄 Admin สั่งซิงค์ข้อมูลใหม่ — ปิดหน้าต่างค้างและอัปเดตข้อมูลล่าสุดแล้ว");
      try {
        await loadOptions();
        await loadDashboard();
        if (document.getElementById("tab-history")?.classList.contains("active")) {
          await loadHistory(false);
        }
        if (document.getElementById("tab-patients")?.classList.contains("active") && (userRole === "super" || userRole === "admin")) {
          await loadVaultPatients(false);
        }
        if (document.getElementById("tab-settings")?.classList.contains("active") && userRole === "admin") {
          await loadDeletedStays();
        }
      } catch {}
    });
    es.addEventListener("force_logout", async () => {
      try {
        const res = await fetch("/api/dashboard", { cache: "no-store" });
        if (res.status === 401) {
          window.location.replace("/login");
        }
      } catch {}
    });
    es.addEventListener("stays_updated", () => {
      clearTimeout(reloadTimer);
      reloadTimer = setTimeout(async () => {
        try {
          await loadDashboard();
          if (document.getElementById("tab-history").classList.contains("active")) {
            await loadHistory(false);
          }
        } catch {}
      }, 150);
    });
    es.addEventListener("options_updated", async () => {
      try {
        await loadOptions();
      } catch {}
    });
    es.addEventListener("vault_updated", async () => {
      try {
        if (userRole === "super" || userRole === "admin") {
          await loadVaultPatients(false);
          if (currentVaultPatient && !document.getElementById("patientVaultModal").classList.contains("hidden")) {
            await refreshPatientDocs(currentVaultPatient.hn);
          }
        }
      } catch {}
    });
  }

  function renderUpdateStatus(st) {
    if (!st) return;
    const topBtn = document.getElementById("updateAvailableBtn");
    const archEl = document.getElementById("updArch");
    const latestEl = document.getElementById("updLatestVer");
    const applyBtn = document.getElementById("btnApplyUpdate");
    const relLink = document.getElementById("updReleaseLink");
    const msgEl = document.getElementById("updStatusMsg");

    if (archEl) archEl.textContent = st.arch || "-";
    if (latestEl) latestEl.textContent = st.latest_version || (st.check_error ? "ตรวจสอบไม่ได้" : st.current_version);
    if (relLink) {
      if (st.release_url) {
        relLink.href = st.release_url;
        relLink.classList.remove("hidden");
      } else {
        relLink.classList.add("hidden");
      }
    }

    if (topBtn) {
      if (st.update_available) {
        topBtn.textContent = st.can_auto_update ? `⬆ อัปเดตเป็น ${st.latest_version}` : `⬆ มีอัปเดต ${st.latest_version}`;
        topBtn.dataset.latest = st.latest_version || "";
        topBtn.dataset.canAuto = st.can_auto_update ? "1" : "0";
        topBtn.classList.remove("hidden");
      } else {
        topBtn.classList.add("hidden");
      }
    }

    if (applyBtn) {
      if (st.update_available && st.can_auto_update) {
        applyBtn.textContent = `อัปเดตเป็น ${st.latest_version} ทันที`;
        applyBtn.classList.remove("hidden");
      } else {
        applyBtn.classList.add("hidden");
      }
    }

    if (msgEl) {
      msgEl.className = "alert";
      if (st.check_error) {
        msgEl.classList.add("alert-warn");
        msgEl.textContent = st.check_error;
      } else if (st.update_available) {
        msgEl.classList.add("alert-info");
        if (st.can_auto_update) {
          msgEl.textContent = `พบเวอร์ชันใหม่ ${st.latest_version} (ระบบจะสำรองฐานข้อมูลเข้ารหัสไว้ใน Folder Backup ก่อนอัปเดตอัตโนมัติ)`;
        } else {
          msgEl.textContent = `พบเวอร์ชันใหม่ ${st.latest_version} บน GitHub (เครื่องนี้เป็น ${st.arch} จึงไม่เขียนทับไฟล์อัตโนมัติ)`;
        }
      } else {
        msgEl.classList.add("alert-success");
        msgEl.textContent = `ระบบเป็นเวอร์ชันล่าสุดแล้ว (${st.current_version})`;
      }
    }
  }

  async function fetchUpdateStatus(forceCheck) {
    try {
      const endpoint = forceCheck ? "/api/update/check" : "/api/update/status";
      const res = await fetch(endpoint, { method: forceCheck ? "POST" : "GET" });
      if (!res.ok) return;
      const data = await res.json();
      if (data.ok && data.status) {
        renderUpdateStatus(data.status);
      }
    } catch {}
  }

  async function runApplyUpdate(triggerBtn, restoreLabel) {
    const msgEl = document.getElementById("updStatusMsg");
    if (!confirm("ยืนยันอัปเดตโปรแกรมเป็นเวอร์ชันใหม่?\n\nระบบจะสำรองฐานข้อมูลเข้ารหัสไว้ใน Folder Backup อัตโนมัติ และรีสตาร์ตเซิร์ฟเวอร์ประมาณ 3-5 วินาที (ทุกเครื่องจะรีเฟรชอัตโนมัติ)")) {
      return;
    }
    if (triggerBtn) {
      triggerBtn.disabled = true;
      triggerBtn.textContent = "🔄 กำลังดาวน์โหลดและติดตั้ง...";
    }
    if (msgEl) {
      msgEl.className = "alert alert-info";
      msgEl.textContent = "กำลังสำรองฐานข้อมูลและดาวน์โหลดแพ็กเกจอัปเดต กรุณาอย่าปิดโปรแกรม...";
    }
    showToast("🔄 กำลังสำรองฐานข้อมูลและอัปเดตโปรแกรม...");
    try {
      const res = await fetch("/api/update/apply", { method: "POST" });
      const data = await res.json();
      if (!res.ok || !data.ok) {
        throw new Error(data.error || "อัปเดตไม่สำเร็จ");
      }
      if (msgEl) {
        msgEl.className = "alert alert-success";
        msgEl.textContent = data.message || "กำลังรีสตาร์ตเซิร์ฟเวอร์...";
      }
      const targetVer = data.latest_version || "";
      const waitRestart = setInterval(async () => {
        try {
          const ping = await fetch("/login", { cache: "no-store" });
          if (ping.ok) {
            clearInterval(waitRestart);
            window.location.replace(window.location.pathname + (targetVer ? "?v=" + encodeURIComponent(targetVer) : "?_u=" + Date.now()));
          }
        } catch {}
      }, 1200);
    } catch (err) {
      if (triggerBtn) {
        triggerBtn.disabled = false;
        triggerBtn.textContent = restoreLabel;
      }
      if (msgEl) {
        msgEl.className = "alert alert-error";
        msgEl.textContent = err.message || "เกิดข้อผิดพลาดในการอัปเดต";
      } else {
        alert(err.message || "เกิดข้อผิดพลาดในการอัปเดต");
      }
    }
  }

  function initAutoUpdate() {
    const topBtn = document.getElementById("updateAvailableBtn");
    const checkBtn = document.getElementById("btnCheckUpdate");
    const applyBtn = document.getElementById("btnApplyUpdate");

    if (topBtn) {
      topBtn.addEventListener("click", () => {
        if (topBtn.dataset.canAuto === "1") {
          runApplyUpdate(topBtn, `⬆ อัปเดตเป็น ${topBtn.dataset.latest || "เวอร์ชันใหม่"}`);
          return;
        }
        const settingsTab = document.querySelector('.nav-tab[data-tab="settings"]');
        if (settingsTab) {
          settingsTab.click();
        } else {
          alert(`พบเวอร์ชันใหม่ ${topBtn.dataset.latest || ""} บน GitHub (เครื่องนี้เป็นสถาปัตยกรรมที่ไม่รองรับ Auto-Update อัตโนมัติ)`);
        }
      });
    }

    if (checkBtn) {
      checkBtn.addEventListener("click", async () => {
        checkBtn.disabled = true;
        checkBtn.textContent = "กำลังตรวจสอบ...";
        await fetchUpdateStatus(true);
        checkBtn.disabled = false;
        checkBtn.textContent = "ตรวจสอบอัปเดต";
      });
    }

    if (applyBtn) {
      applyBtn.addEventListener("click", () => {
        runApplyUpdate(applyBtn, "อัปเดตเป็นเวอร์ชันใหม่ทันที");
      });
    }

    fetchUpdateStatus(false);
  }

  async function loadDeletedStays() {
    const tbody = document.getElementById("deletedStaysBody");
    if (!tbody) return;
    try {
      const res = await fetch("/api/admin/deleted-stays", { cache: "no-store" });
      const data = await res.json();
      if (!res.ok || !data.ok) {
        tbody.innerHTML = `<tr><td colspan="5" class="muted">ไม่สามารถโหลดรายการถังขยะได้</td></tr>`;
        return;
      }
      const stays = data.stays || [];
      if (stays.length === 0) {
        tbody.innerHTML = `<tr><td colspan="5" class="muted" style="text-align:center;">ไม่มีรายการในถังขยะ</td></tr>`;
        return;
      }
      tbody.innerHTML = stays.map((st) => `
        <tr>
          <td><strong>${escapeHtml(st.hn)}</strong></td>
          <td>${escapeHtml(st.display_name || ((st.title_prefix || "") + " " + (st.full_name || "")).trim())}</td>
          <td>${escapeHtml(st.checkin_date_thai || "-")} → ${escapeHtml(st.planned_checkout_date_thai || "-")}</td>
          <td>${escapeHtml(st.deleted_by || "-")} <span class="muted">(${escapeHtml(st.deleted_at || "-")})</span></td>
          <td style="white-space:nowrap;">
            <button type="button" class="btn btn-secondary btn-xs btn-restore-stay" data-id="${st.id}">กู้คืน</button>
            <button type="button" class="btn btn-danger btn-xs btn-purge-stay" data-id="${st.id}" data-hn="${escapeHtml(st.hn)}">ลบถาวร</button>
            <button type="button" class="btn btn-danger btn-xs btn-wipe-hn" data-id="${st.id}" data-hn="${escapeHtml(st.hn)}" title="ลบประวัตินี้ + ข้อมูลผู้ป่วย + เอกสารลับของ HN นี้ทั้งหมดถาวร">ล้างข้อมูล HN นี้ทั้งหมด</button>
          </td>
        </tr>
      `).join("");
    } catch {
      tbody.innerHTML = `<tr><td colspan="5" class="muted">โหลดข้อมูลไม่สำเร็จ</td></tr>`;
    }
  }

  function initAdminGovernance() {
    const tbody = document.getElementById("deletedStaysBody");
    const msgEl = document.getElementById("govStatusMsg");
    const btnResync = document.getElementById("btnForceResync");
    const btnLogoutAll = document.getElementById("btnForceLogoutAll");
    const btnRefresh = document.getElementById("btnRefreshDeleted");

    const showGovMsg = (text, isErr) => {
      if (!msgEl) return;
      msgEl.className = isErr ? "alert alert-error" : "alert alert-success";
      msgEl.textContent = text;
    };

    if (btnRefresh) {
      btnRefresh.addEventListener("click", () => loadDeletedStays());
    }

    if (btnResync) {
      btnResync.addEventListener("click", async () => {
        if (!confirm("สั่งซิงค์ข้อมูลใหม่และปิดหน้าต่างแก้ไข/เอกสารลับที่เปิดค้างอยู่บนทุกเครื่องในวง LAN ทันที?")) return;
        try {
          const res = await fetch("/api/admin/force-resync", { method: "POST" });
          const data = await res.json();
          if (!res.ok || !data.ok) throw new Error(data.error || "ส่งคำสั่งไม่สำเร็จ");
          showGovMsg(data.message || "ส่งคำสั่งซิงค์ทุกเครื่องแล้ว", false);
        } catch (err) {
          showGovMsg(err.message, true);
        }
      });
    }

    if (btnLogoutAll) {
      btnLogoutAll.addEventListener("click", async () => {
        if (!confirm("ยืนยันบังคับผู้ใช้งานอื่นทั้งหมดในวง LAN ออกจากระบบทันที?\n(บัญชี Admin ที่คุณใช้อยู่จะไม่ถูกตัดออก)")) return;
        try {
          const res = await fetch("/api/admin/force-logout-all", { method: "POST" });
          const data = await res.json();
          if (!res.ok || !data.ok) throw new Error(data.error || "ดำเนินการไม่สำเร็จ");
          showGovMsg(data.message || "บังคับออกจากระบบทุกเครื่องแล้ว", false);
        } catch (err) {
          showGovMsg(err.message, true);
        }
      });
    }

    if (tbody) {
      tbody.addEventListener("click", async (e) => {
        const restoreBtn = e.target.closest(".btn-restore-stay");
        if (restoreBtn) {
          const id = restoreBtn.dataset.id;
          if (!confirm(`กู้คืนรายการ #${id} กลับสู่ระบบ?`)) return;
          try {
            const res = await fetch(`/api/admin/deleted-stays/${id}/restore`, { method: "POST" });
            const data = await res.json();
            if (!res.ok || !data.ok) throw new Error(data.error || "กู้คืนไม่สำเร็จ");
            showGovMsg(`กู้คืนรายการ #${id} เรียบร้อยแล้ว`, false);
            await Promise.all([loadDeletedStays(), loadDashboard()]);
          } catch (err) {
            showGovMsg(err.message, true);
          }
          return;
        }

        const purgeBtn = e.target.closest(".btn-purge-stay");
        if (purgeBtn) {
          const id = purgeBtn.dataset.id;
          const hn = purgeBtn.dataset.hn;
          if (!confirm(`ยืนยันลบรายการ #${id} (HN ${hn}) ออกจากฐานข้อมูลอย่างถาวร?\n\n⚠️ ข้อมูลนี้จะไม่สามารถกู้คืนได้อีก และทุกเครื่องในวง LAN จะซิงค์ใหม่ทันที`)) return;
          try {
            const res = await fetch(`/api/admin/deleted-stays/${id}/purge`, { method: "DELETE" });
            const data = await res.json();
            if (!res.ok || !data.ok) throw new Error(data.error || "ลบถาวรไม่สำเร็จ");
            showGovMsg(`ลบรายการ #${id} ถาวรและสั่งซิงค์ทุกเครื่องแล้ว`, false);
            await Promise.all([loadDeletedStays(), loadDashboard()]);
          } catch (err) {
            showGovMsg(err.message, true);
          }
          return;
        }

        const wipeBtn = e.target.closest(".btn-wipe-hn");
        if (wipeBtn) {
          const id = wipeBtn.dataset.id;
          const hn = wipeBtn.dataset.hn;
          if (!confirm(`⚠️ คำเตือน: ยืนยัน "ล้างข้อมูล HN ${hn} ทั้งหมด" อย่างถาวร?\n\nประวัติการฝากนอน, ข้อมูลทะเบียนผู้ป่วย, รูปถ่าย และเอกสารลับทั้งหมดของ HN ${hn} จะถูกลบทิ้งถาวรทันที และปิดหน้าต่างทุกเครื่องในวง LAN`)) return;
          try {
            const res = await fetch(`/api/admin/deleted-stays/${id}/purge?wipe_hn=1`, { method: "DELETE" });
            const data = await res.json();
            if (!res.ok || !data.ok) throw new Error(data.error || "ล้างข้อมูลไม่สำเร็จ");
            showGovMsg(`ล้างข้อมูลและเอกสารลับของ HN ${hn} ถาวรแล้ว`, false);
            await Promise.all([loadDeletedStays(), loadDashboard()]);
          } catch (err) {
            showGovMsg(err.message, true);
          }
        }
      });
    }
  }

  function renderCloudSyncStatus(st) {
    if (!st) return;
    const devEl = document.getElementById("syncDeviceId");
    const revEl = document.getElementById("syncLastRev");
    const urlInput = document.getElementById("syncUrlInput");
    const passInput = document.getElementById("syncPassInput");
    const intInput = document.getElementById("syncIntervalInput");
    const lanEl = document.getElementById("lanAutoCheckList");
    const msgEl = document.getElementById("cloudSyncMsg");

    if (devEl) devEl.textContent = st.device_id || "-";
    if (revEl) revEl.textContent = String(st.last_rev || 0);
    if (urlInput && !urlInput.value && st.sync_url) urlInput.value = st.sync_url;
    if (passInput && st.has_passphrase) passInput.placeholder = "ตั้งค่า Sync Passphrase แล้ว (เว้นว่างถ้าไม่เปลี่ยน)";
    if (intInput && st.interval_sec !== undefined) intInput.value = String(st.interval_sec);

    if (lanEl) {
      const urls = st.lan_urls || [];
      if (urls.length === 0) {
        lanEl.textContent = "ไม่พบ IPv4 เครือข่าย LAN";
      } else {
        lanEl.innerHTML = urls.map((u) => `<code style="margin-right:10px;">${escapeHtml(u)}</code>`).join("");
      }
    }

    if (msgEl && (st.last_error || st.last_result || st.enabled)) {
      msgEl.className = "alert";
      if (st.last_error) {
        msgEl.classList.add("alert-error");
        msgEl.textContent = `${st.last_sync_at ? "[" + st.last_sync_at + "] " : ""}${st.last_error}`;
      } else if (st.last_result) {
        msgEl.classList.add("alert-success");
        msgEl.textContent = `${st.last_sync_at ? "[" + st.last_sync_at + "] " : ""}${st.last_result}`;
      } else {
        msgEl.classList.add("alert-info");
        msgEl.textContent = `เปิดใช้งาน Cloud Sync แล้ว (ซิงค์อัตโนมัติทุก ${st.interval_sec} วินาที)`;
      }
    }
  }

  async function loadCloudSyncStatus() {
    if (!document.getElementById("formCloudSync")) return;
    try {
      const res = await fetch("/api/sync/status", { cache: "no-store" });
      const data = await res.json();
      if (res.ok && data.ok) {
        renderCloudSyncStatus(data.status);
      }
    } catch {}
  }

  function initCloudSync() {
    const form = document.getElementById("formCloudSync");
    if (!form) return;
    const btnNow = document.getElementById("btnSyncNow");
    const btnShowGas = document.getElementById("btnShowGasScript");
    const btnCopyGas = document.getElementById("btnCopyGasScript");
    const gasBox = document.getElementById("gasScriptBox");
    const gasText = document.getElementById("gasScriptText");
    const msgEl = document.getElementById("cloudSyncMsg");

    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      const sync_url = (document.getElementById("syncUrlInput")?.value || "").trim();
      const sync_passphrase = (document.getElementById("syncPassInput")?.value || "").trim();
      const rawInt = document.getElementById("syncIntervalInput")?.value;
      const interval_sec = rawInt === "" ? 30 : (parseInt(rawInt, 10) || 0);
      if (msgEl) {
        msgEl.className = "alert alert-info";
        msgEl.textContent = "กำลังบันทึกและทดสอบเชื่อมต่อ Cloud Sync...";
      }
      try {
        const res = await fetch("/api/sync/config", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ sync_url, sync_passphrase, interval_sec }),
        });
        const data = await res.json();
        if (!res.ok || !data.ok) throw new Error(data.error || "บันทึกไม่สำเร็จ");
        renderCloudSyncStatus(data.status);
        if (data.sync_error && msgEl) {
          msgEl.className = "alert alert-error";
          msgEl.textContent = data.sync_error;
        } else if (msgEl && !sync_url) {
          msgEl.className = "alert alert-info";
          msgEl.textContent = "ปิดการใช้งาน Cloud Sync แล้ว";
        }
        await loadDashboard();
      } catch (err) {
        if (msgEl) {
          msgEl.className = "alert alert-error";
          msgEl.textContent = err.message;
        }
      }
    });

    if (btnNow) {
      btnNow.addEventListener("click", async () => {
        btnNow.disabled = true;
        btnNow.textContent = "กำลังซิงค์...";
        try {
          const res = await fetch("/api/sync/now", { method: "POST" });
          const data = await res.json();
          if (data.status) renderCloudSyncStatus(data.status);
          if (!res.ok || !data.ok) throw new Error(data.error || "ซิงค์ไม่สำเร็จ");
          await loadDashboard();
        } catch (err) {
          if (msgEl) {
            msgEl.className = "alert alert-error";
            msgEl.textContent = err.message;
          }
        } finally {
          btnNow.disabled = false;
          btnNow.textContent = "☁ ซิงค์ทันที";
        }
      });
    }

    if (btnShowGas && gasBox && gasText) {
      btnShowGas.addEventListener("click", async () => {
        gasBox.classList.toggle("hidden");
        if (!gasBox.classList.contains("hidden") && !gasText.value) {
          try {
            const res = await fetch("/api/sync/gas-script");
            const data = await res.json();
            if (data.ok) gasText.value = data.script || "";
          } catch {}
        }
      });
    }

    if (btnCopyGas && gasText) {
      btnCopyGas.addEventListener("click", async () => {
        try {
          await navigator.clipboard.writeText(gasText.value);
          showToast("คัดลอกโค้ด Google Apps Script แล้ว");
        } catch {
          gasText.select();
          document.execCommand("copy");
          showToast("คัดลอกโค้ดแล้ว");
        }
      });
    }
  }

  function initSmartSyncActivity() {
    let lastInteractionAt = Date.now();
    let lastResumePingAt = 0;

    const isWindowActive = () =>
      document.visibilityState === "visible" &&
      document.hasFocus() &&
      !document.body.classList.contains("ambient-idle");

    const pingActivity = (resume) => {
      const now = Date.now();
      if (resume) {
        if (now - lastResumePingAt < 15000) return;
        lastResumePingAt = now;
      }
      fetch("/api/sync/activity", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ resume: !!resume }),
      }).catch(() => {});
    };

    const markInteraction = () => {
      if (isWindowActive()) {
        lastInteractionAt = Date.now();
      }
    };

    ["pointerdown", "keydown", "input", "scroll", "wheel", "touchstart"].forEach((ev) => {
      window.addEventListener(ev, markInteraction, { passive: true });
    });

    window.addEventListener("focus", () => {
      if (isWindowActive()) {
        lastInteractionAt = Date.now();
        pingActivity(true);
      }
    });

    document.addEventListener("visibilitychange", () => {
      if (isWindowActive()) {
        lastInteractionAt = Date.now();
        pingActivity(true);
      }
    });

    setInterval(() => {
      if (isWindowActive() && Date.now() - lastInteractionAt < 120000) {
        pingActivity(false);
      }
    }, 25000);

    pingActivity(true);
  }
})();
