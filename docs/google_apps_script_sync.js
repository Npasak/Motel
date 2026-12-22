/**
 * Google Apps Script - Encrypted Sync Relay for Motel (หอผู้ป่วยสงฆ์อาพาธ)
 *
 * วิธีติดตั้ง (ทำครั้งเดียว):
 * 1. ไปที่ https://script.google.com -> กด "New project"
 * 2. ลบโค้ดเดิมออกทั้งหมด แล้ววางโค้ดนี้ลงไป
 * 3. กด "Deploy" -> "New deployment"
 * 4. เลือก Type = "Web app"
 *    - Execute as: Me
 *    - Who has access: Anyone (ข้อมูลทั้งหมดถูกเข้ารหัส AES-256-GCM จากฝั่งโปรแกรมก่อนส่งแล้ว)
 * 5. กด Deploy -> คัดลอก "Web app URL" (ลงท้ายด้วย /exec) ไปวางในหน้า ตั้งค่า ของโปรแกรม
 */

const SYNC_FILE_NAME = "Motel_Encrypted_Sync_DoNotEdit.json";

function getSyncFile_() {
  const files = DriveApp.getFilesByName(SYNC_FILE_NAME);
  if (files.hasNext()) {
    return files.next();
  }
  const initData = JSON.stringify({
    revision: 0,
    updated_at: "",
    device_id: "",
    payload_b64: ""
  });
  return DriveApp.createFile(SYNC_FILE_NAME, initData, MimeType.PLAIN_TEXT);
}

function readState_() {
  const file = getSyncFile_();
  const text = file.getBlob().getDataAsString("UTF-8");
  try {
    const obj = JSON.parse(text);
    return { file: file, state: obj };
  } catch (e) {
    return {
      file: file,
      state: { revision: 0, updated_at: "", device_id: "", payload_b64: "" }
    };
  }
}

function jsonOut_(obj) {
  return ContentService
    .createTextOutput(JSON.stringify(obj))
    .setMimeType(ContentService.MimeType.JSON);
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
      return jsonOut_({
        ok: false,
        conflict: true,
        revision: currentRev,
        updated_at: state.updated_at || ""
      });
    }
    const nextRev = currentRev + 1;
    const nextState = {
      revision: nextRev,
      updated_at: new Date().toISOString(),
      device_id: String(body.device_id || ""),
      payload_b64: String(body.payload_b64)
    };
    file.setContent(JSON.stringify(nextState));
    return jsonOut_({
      ok: true,
      revision: nextRev,
      updated_at: nextState.updated_at
    });
  } finally {
    lock.releaseLock();
  }
}
