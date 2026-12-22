/**
 * Google Apps Script - Encrypted Sync Relay + Device Activation Gate
 *
 * ความปลอดภัย 2 ชั้น:
 * 1. ต้องมี Sync Passphrase ที่ถูกต้อง (ตรวจผ่าน auth_hash) จึงจะเข้าถึงระบบได้
 * 2. เครื่องใหม่ทุกเครื่องต้องได้รับการอนุมัติจาก Activator.exe (ใช้ Activator Admin Hash) จึงจะ Pull/Push ได้
 */

const SYNC_FILE_NAME = "Motel_Encrypted_Sync_DoNotEdit.json";

function defaultState_() {
  return {
    auth_hash: "",
    activator_hash: "",
    devices: {},
    revision: 0,
    updated_at: "",
    device_id: "",
    payload_b64: ""
  };
}

function getSyncFile_() {
  const files = DriveApp.getFilesByName(SYNC_FILE_NAME);
  if (files.hasNext()) return files.next();
  return DriveApp.createFile(SYNC_FILE_NAME, JSON.stringify(defaultState_()), MimeType.PLAIN_TEXT);
}

function readState_() {
  const file = getSyncFile_();
  try {
    const parsed = JSON.parse(file.getBlob().getDataAsString("UTF-8"));
    return { file: file, state: Object.assign(defaultState_(), parsed) };
  } catch (e) {
    return { file: file, state: defaultState_() };
  }
}

function jsonOut_(obj) {
  return ContentService
    .createTextOutput(JSON.stringify(obj))
    .setMimeType(ContentService.MimeType.JSON);
}

function doGet(e) {
  const p = (e && e.parameter) ? e.parameter : {};
  const action = p.action || "status";
  const authHash = String(p.auth_hash || "");
  const deviceId = String(p.device_id || "");
  const hostName = String(p.hostname || "");

  const lock = LockService.getScriptLock();
  lock.waitLock(10000);
  try {
    const { file, state } = readState_();
    if (!state.auth_hash) {
      return jsonOut_({ ok: false, error: "ระบบซิงค์ยังไม่ได้ตั้งค่าเริ่มต้นผ่าน Activator.exe" });
    }
    if (!authHash || authHash !== state.auth_hash) {
      return jsonOut_({ ok: false, error: "Sync Passphrase ไม่ถูกต้อง" });
    }
    if (!deviceId) {
      return jsonOut_({ ok: false, error: "ไม่พบ Device ID" });
    }

    const now = new Date().toISOString();
    if (!state.devices[deviceId]) {
      state.devices[deviceId] = {
        device_id: deviceId,
        hostname: hostName || deviceId,
        status: "pending",
        requested_at: now,
        updated_at: now
      };
      file.setContent(JSON.stringify(state));
    } else if (hostName && state.devices[deviceId].hostname !== hostName) {
      state.devices[deviceId].hostname = hostName;
      state.devices[deviceId].updated_at = now;
      file.setContent(JSON.stringify(state));
    }

    const devStatus = state.devices[deviceId].status;
    if (devStatus !== "approved") {
      return jsonOut_({
        ok: false,
        needs_approval: true,
        device_status: devStatus,
        error: devStatus === "revoked"
          ? "เครื่องนี้ถูกเพิกถอนสิทธิ์ซิงค์โดย Activator.exe"
          : "เครื่องนี้ (" + deviceId + ") รอการอนุมัติจาก Activator.exe"
      });
    }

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
    const action = String(body.action || "");
    const authHash = String(body.auth_hash || "");
    const actHash = String(body.activator_hash || "");
    const { file, state } = readState_();

    // Activator.exe administrative actions
    if (action === "activator_init" || action === "activator_list" || action === "activator_set_status") {
      if (!authHash || !actHash) {
        return jsonOut_({ ok: false, error: "กรุณาระบุทั้ง Sync Passphrase และ Activator Password" });
      }
      if (!state.activator_hash) {
        state.auth_hash = authHash;
        state.activator_hash = actHash;
        file.setContent(JSON.stringify(state));
      } else if (state.auth_hash !== authHash || state.activator_hash !== actHash) {
        return jsonOut_({ ok: false, error: "Sync Passphrase หรือ Activator Password ไม่ถูกต้อง" });
      }

      if (action === "activator_set_status") {
        const targetId = String(body.target_device_id || "");
        const newStatus = String(body.status || "");
        if (!targetId || (newStatus !== "approved" && newStatus !== "revoked" && newStatus !== "pending")) {
          return jsonOut_({ ok: false, error: "ข้อมูลอุปกรณ์หรือสถานะไม่ถูกต้อง" });
        }
        if (!state.devices[targetId]) {
          state.devices[targetId] = {
            device_id: targetId,
            hostname: targetId,
            status: newStatus,
            requested_at: new Date().toISOString(),
            updated_at: new Date().toISOString()
          };
        } else {
          state.devices[targetId].status = newStatus;
          state.devices[targetId].updated_at = new Date().toISOString();
        }
        file.setContent(JSON.stringify(state));
      }

      return jsonOut_({
        ok: true,
        revision: Number(state.revision || 0),
        devices: state.devices || {}
      });
    }

    // Normal monk-stay.exe push
    if (action !== "push" || !body.payload_b64) {
      return jsonOut_({ ok: false, error: "invalid push payload" });
    }
    if (!state.auth_hash || authHash !== state.auth_hash) {
      return jsonOut_({ ok: false, error: "Sync Passphrase ไม่ถูกต้อง" });
    }
    const devId = String(body.device_id || "");
    if (!devId || !state.devices[devId] || state.devices[devId].status !== "approved") {
      return jsonOut_({
        ok: false,
        needs_approval: true,
        device_status: state.devices[devId] ? state.devices[devId].status : "pending",
        error: "เครื่องนี้ยังไม่ได้รับอนุมัติจาก Activator.exe"
      });
    }

    const currentRev = Number(state.revision || 0);
    if (body.expected_rev !== undefined && Number(body.expected_rev) !== currentRev) {
      return jsonOut_({ ok: false, conflict: true, revision: currentRev, updated_at: state.updated_at || "" });
    }
    const nextRev = currentRev + 1;
    state.revision = nextRev;
    state.updated_at = new Date().toISOString();
    state.device_id = devId;
    state.payload_b64 = String(body.payload_b64);
    file.setContent(JSON.stringify(state));
    return jsonOut_({ ok: true, revision: nextRev, updated_at: state.updated_at });
  } finally {
    lock.releaseLock();
  }
}
