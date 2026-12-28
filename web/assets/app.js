/* Carrier Compliance & Dispatch Gate: staff console. Talks only to its own origin. */
(function () {
  "use strict";
  var $ = function (s) { return document.querySelector(s); };
  var state = null, openCarrier = null, startTouched = false;

  function esc(v) {
    return String(v == null ? "" : v).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }
  function flash(msg, level) {
    var f = $("#flash");
    f.textContent = msg; f.dataset.level = level || ""; f.hidden = !msg;
    if (msg) f.scrollIntoView({ block: "nearest" });
  }
  function me() { return $("#me").value.trim(); }

  async function api(method, url, body) {
    var opt = { method: method, headers: {} };
    if (body instanceof FormData) opt.body = body;
    else if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
    var res, data;
    try { res = await fetch(url, opt); } catch (e) { throw new Error("The tool is not answering. Is it still running? (" + e.message + ")"); }
    try { data = await res.json(); } catch (e) { throw new Error("The tool sent an answer that could not be read (" + res.status + ")."); }
    if (!res.ok) throw new Error(data.error || ("Error " + res.status));
    return data;
  }
  async function act(fn) {
    try { flash(""); await fn(); } catch (e) { flash(e.message, "bad"); }
  }

  var STATE_TEXT = { ok: "verified", soon: "expires soon", off: "not checked", missing: "missing", pending: "awaiting review", rejected: "rejected", lapsed: "does not cover" };
  var STATE_CLASS = { ok: "green", soon: "amber", off: "grey", missing: "red", pending: "red", rejected: "red", lapsed: "red" };
  function chip(s) { return '<span class="chip ' + STATE_CLASS[s] + '">' + esc(STATE_TEXT[s] || s) + "</span>"; }
  function subject(l) { return l.subject === "carrier" ? "the carrier" : l.subject; }
  function lineList(lines) {
    return '<ul class="lines">' + lines.map(function (l) {
      return '<li class="ln ' + STATE_CLASS[l.state] + '"><div class="ln-h">' + chip(l.state) + " <strong>" + esc(l.label) + "</strong> <span class=\"for\">" + esc(subject(l)) + '</span></div><div class="ln-d">' + esc(l.detail) +
        (l.using && l.using.length ? " <span class=\"mono\">(" + esc(l.using.join(", ")) + ")</span>" : "") + '</div><div class="ln-b">' + esc(l.basis) + "</div></li>";
    }).join("") + "</ul>";
  }
  function warnList(ws) {
    if (!ws || !ws.length) return "";
    return '<div class="warns"><strong>Check before tendering</strong><ul>' + ws.map(function (w) { return "<li>" + esc(w) + "</li>"; }).join("") + "</ul></div>";
  }
  function when(t) { return t ? String(t).replace("T", " ").slice(0, 16) : ""; }

  // ---------- state ----------
  async function load() {
    state = await api("GET", "api/state");
    $("#data-file").textContent = state.dataFile;
    $("#today-line").textContent = "Today on this computer: " + state.today;
    $("#queue-count").textContent = state.queue ? "(" + state.queue + ")" : "";
    $("#where").textContent = "Register: " + state.dataFile + ". Uploaded documents: " + state.filesDir + ". Both are readable only by the account that runs this tool. Back up both together.";
    fillCarrierSelect();
    renderCarriers();
    renderSettings();
    if (!startTouched) { $("#g-start").value = state.today; if (!$("#g-end").value || $("#g-end").value < state.today) $("#g-end").value = state.today; }
    $("#g-start").min = state.today; $("#g-end").min = state.today;
  }

  function fillCarrierSelect() {
    var sel = $("#g-carrier"), was = sel.value;
    sel.innerHTML = '<option value="">Choose a carrier</option>' + state.carriers.map(function (s) {
      return '<option value="' + esc(s.carrier.id) + '">' + esc(s.carrier.name + " (" + s.carrier.id + ", " + s.carrier.market + ")") + "</option>";
    }).join("");
    sel.value = was;
    if (sel.value !== was) fillPlates();
  }
  function fillPlates() {
    var sel = $("#g-plate"), id = $("#g-carrier").value;
    var s = state && state.carriers.find(function (x) { return x.carrier.id === id; });
    sel.innerHTML = '<option value="">' + (id ? "Choose a truck" : "Choose a carrier first") + "</option>";
    $("#gate-result").innerHTML = "";
    if (!s) return;
    api("GET", "api/carrier?id=" + encodeURIComponent(id)).then(function (d) {
      sel.innerHTML = '<option value="">' + (d.vehicles.length ? "Choose a truck" : "This carrier has no vehicles yet") + "</option>" +
        d.vehicles.map(function (v) { return '<option value="' + esc(v.plateKey) + '">' + esc(v.plateKey) + "</option>"; }).join("");
    }).catch(function (e) { flash(e.message, "bad"); });
  }

  // ---------- gate ----------
  function trip() {
    return { carrierId: $("#g-carrier").value, plate: $("#g-plate").value, start: $("#g-start").value, end: $("#g-end").value, loadRef: $("#g-load").value, by: me() };
  }
  function renderVerdict(v, tender) {
    var head = v.allowed ? '<div class="verdict ok"><div class="k">Gate</div><div class="v">Clear to tender</div>' : '<div class="verdict bad"><div class="k">Gate</div><div class="v">Blocked</div>';
    head += '<div class="sub">' + esc(v.carrierName) + " · " + esc(v.plate) + " · " + esc(v.start) + (v.end !== v.start ? " to " + esc(v.end) : "") + " · checked against " + esc(v.market === "IN" ? "India" : "Philippines") + " checklist</div>";
    if (tender) head += '<div class="sub"><strong>' + (v.allowed ? "Tendered" : "Not tendered") + ":</strong> recorded as " + esc(tender.id) + " at " + esc(when(tender.recordedAt)) + " by " + esc(tender.by) + ".</div>";
    head += "</div>";
    var reasons = v.reasons && v.reasons.length ? '<h3 class="sub">Why it is blocked</h3><ul class="reasons">' + v.reasons.map(function (r) { return "<li>" + esc(r) + "</li>"; }).join("") + "</ul>" : "";
    $("#gate-result").innerHTML = head + reasons + warnList(v.warnings) + '<h3 class="sub">Every checklist line</h3>' + lineList(v.lines);
  }
  $("#gate-form").addEventListener("submit", function (e) {
    e.preventDefault();
    act(async function () { renderVerdict(await api("POST", "api/gate", trip())); });
  });
  $("#g-tender").addEventListener("click", function () {
    act(async function () {
      var t = await api("POST", "api/tender", trip());
      renderVerdict({ allowed: t.allowed, carrierName: t.carrierName, plate: t.plate, start: t.start, end: t.end, market: (state.carriers.find(function (s) { return s.carrier.id === t.carrierId; }) || { carrier: {} }).carrier.market, reasons: t.reasons, warnings: t.warnings, lines: t.lines }, t);
      flash(t.allowed ? "Load " + t.loadRef + " tendered and recorded as " + t.id + "." : "Blocked. The attempt is recorded as " + t.id + "; the load was not tendered.", t.allowed ? "ok" : "bad");
    });
  });
  $("#g-carrier").addEventListener("change", fillPlates); // a truck from the last carrier must not stay selected
  $("#g-plate").addEventListener("change", function () { $("#gate-result").innerHTML = ""; });
  $("#g-start").addEventListener("change", function () { startTouched = true; if ($("#g-end").value < $("#g-start").value) $("#g-end").value = $("#g-start").value; });

  // ---------- carriers ----------
  function renderCarriers() {
    var list = $("#carrier-list");
    $("#carrier-empty").hidden = state.carriers.length > 0;
    list.innerHTML = state.carriers.map(function (s) {
      var c = s.carrier, tags = [];
      if (s.suspended) tags.push('<span class="chip red">suspended</span>');
      tags.push('<span class="chip ' + (s.cleared.length && s.cleared.length === s.vehicles ? "green" : s.cleared.length ? "amber" : "red") + '">' + s.cleared.length + " of " + s.vehicles + " trucks clear today</span>");
      if (s.pending) tags.push('<span class="chip amber">' + s.pending + " to review</span>");
      if (s.soon) tags.push('<span class="chip amber">' + s.soon + " expiring soon</span>");
      if (s.blocking) tags.push('<span class="chip red">' + s.blocking + " lines failing</span>");
      return '<div class="record"><div class="rec-h"><strong>' + esc(c.name) + '</strong> <span class="mono">' + esc(c.id) + " · " + esc(c.market) + '</span></div><div class="rec-t">' + tags.join(" ") +
        '</div><button class="btn ghost small" type="button" data-open="' + esc(c.id) + '">Open</button></div>';
    }).join("");
    if (openCarrier) showCarrier(openCarrier);
  }
  $("#carrier-list").addEventListener("click", function (e) {
    var b = e.target.closest("[data-open]");
    if (b) act(function () { return showCarrier(b.dataset.open, true); });
  });

  function linkBox(name, token) {
    var url = location.origin + "/portal.html#" + token;
    var box = $("#link-box");
    box.hidden = false;
    box.innerHTML = '<div class="linkbox"><p><strong>Upload link for ' + esc(name) + '</strong> — shown once; it is not stored. Making a new one stops this one working.</p>' +
      '<div class="inp"><input type="text" id="link-url" readonly aria-label="Upload link" value="' + esc(url) + '"></div>' +
      '<div class="btnrow"><button class="btn ghost" type="button" id="link-copy">Copy link</button></div>' +
      '<p class="hint">This address works on this computer. A carrier\'s phone can reach it only if you started the tool with <code>-addr 0.0.0.0:PORT</code> and the phone is on the same network; then replace 127.0.0.1 with this computer\'s network address. Nothing is sent by the tool: you pass the link on yourself.</p></div>';
    $("#link-copy").addEventListener("click", function () {
      var i = $("#link-url"); i.select();
      (navigator.clipboard ? navigator.clipboard.writeText(i.value) : Promise.reject()).then(function () { flash("Link copied.", "ok"); }, function () { flash("Copy it by hand: the text is selected.", ""); });
    });
    box.scrollIntoView({ block: "nearest" });
  }

  $("#add-form").addEventListener("submit", function (e) {
    e.preventDefault();
    act(async function () {
      var d = await api("POST", "api/carrier", { name: $("#a-name").value, market: $("#a-market").value, contact: $("#a-contact").value, by: me(), allowSimilar: $("#a-similar").checked });
      $("#add-form").reset();
      await load();
      linkBox(d.carrier.name, d.token);
      flash("Added " + d.carrier.id + " " + d.carrier.name + ".", "ok");
    });
  });

  function docTypesFor(market) { return state.docTypes.filter(function (t) { return t.market === market; }); }
  function typeOf(code) { return state.docTypes.find(function (t) { return t.code === code; }) || {}; }

  async function showCarrier(id, scroll) {
    var d = await api("GET", "api/carrier?id=" + encodeURIComponent(id));
    openCarrier = id;
    var c = d.carrier, box = $("#carrier-detail");
    box.hidden = false;
    var subs = d.submissions.slice().reverse().map(function (s) {
      var t = typeOf(s.type), cur = s.current, bits = [];
      if (cur) {
        bits.push(esc(t.numberLabel) + ": <span class=\"mono\">" + esc(cur.number) + "</span>" + (cur.extra ? " · " + esc(t.extraLabel) + ": <span class=\"mono\">" + esc(cur.extra) + "</span>" : ""));
        if (t.expires) bits.push(cur.noExpiry ? "no expiry printed" : "valid " + (cur.validFrom ? "from " + esc(cur.validFrom) + " " : "") + "through " + esc(cur.expiry));
        if (cur.mismatch && cur.mismatch.length) bits.push('<span class="bad-t">Differs from the upload: ' + esc(cur.mismatch.join("; ")) + "</span>");
      }
      var hist = s.decisions.map(function (x) { return esc(x.id + " " + x.action + " by " + x.by + " at " + when(x.at) + (x.corrects ? ", corrects " + x.corrects : "") + (x.reason ? ": " + x.reason : "")); }).join("<br>");
      return '<div class="record"><div class="rec-h"><span class="chip ' + ({ verified: "green", pending: "amber", rejected: "red", revoked: "red" })[s.status] + '">' + esc(s.status) + "</span> <strong>" + esc(s.label) + '</strong> <span class="mono">' + esc(s.id) + (s.plates.length ? " · " + esc(s.plates.join(", ")) : "") + "</span></div>" +
        '<div class="rec-t">Uploaded ' + esc(when(s.submittedAt)) + " by " + esc(s.by) + ' · <a href="api/file?id=' + esc(s.id) + '" target="_blank" rel="noopener">open document</a></div>' +
        (bits.length ? '<div class="rec-t">' + bits.join("<br>") + "</div>" : "") + (hist ? '<div class="rec-t hist">' + hist + "</div>" : "") +
        (s.status === "verified" ? '<div class="rec-a"><label class="sr" for="rv-' + esc(s.id) + '">Reason to revoke ' + esc(s.id) + '</label><div class="inp"><input type="text" id="rv-' + esc(s.id) + '" placeholder="Reason to revoke (for example: policy cancelled)"></div><button class="btn ghost small" type="button" data-revoke="' + esc(s.id) + '">Revoke</button></div>' : "") +
        "</div>";
    }).join("");
    var types = docTypesFor(c.market);
    box.innerHTML = '<div class="detail"><div class="detail-h"><h3>' + esc(c.name) + ' <span class="mono">' + esc(c.id) + " · " + esc(c.market) + '</span></h3><button class="btn ghost small" type="button" id="cd-close">Close</button></div>' +
      (d.suspended ? '<p class="bad-t"><strong>Suspended.</strong> The gate blocks every load to this carrier.</p>' : "") +
      (c.contact ? '<p class="hint">Contact: ' + esc(c.contact) + "</p>" : "") +
      warnList(d.warnings) +
      '<h3 class="sub">Checklist today</h3>' + (d.checklist.length ? lineList(d.checklist) : '<p class="empty">Add a vehicle to see the vehicle documents.</p>') +
      '<h3 class="sub">Vehicles</h3><p class="hint">' + (d.vehicles.length ? d.vehicles.map(function (v) { return esc(v.plateKey); }).join(", ") : "None yet.") + "</p>" +
      '<form id="cd-veh" class="row2"><div class="field"><label for="cd-plate">Add a plate number</label><div class="inp"><input type="text" id="cd-plate" maxlength="20" placeholder="Plate number"></div></div><div class="field end"><button class="btn ghost" type="submit">Add vehicle</button></div></form>' +
      '<h3 class="sub">Documents</h3>' + (subs || '<p class="empty">Nothing uploaded yet.</p>') +
      '<h3 class="sub">Upload on the carrier\'s behalf</h3><p class="hint">For a document the carrier sent you some other way. It still goes to the review queue.</p>' +
      uploadForm("cd", types, d.vehicles) +
      '<h3 class="sub">Link and standing</h3><div class="btnrow"><button class="btn ghost" type="button" id="cd-link">Make a new upload link</button></div>' +
      '<form id="cd-susp" class="row2"><div class="field"><label for="cd-reason">Reason to ' + (d.suspended ? "reinstate" : "suspend") + '</label><div class="inp"><input type="text" id="cd-reason" maxlength="300" placeholder="Kept on the record"></div></div><div class="field end"><button class="btn ghost" type="submit">' + (d.suspended ? "Reinstate" : "Suspend") + "</button></div></form>" +
      '<p class="hint">' + d.events.map(function (e) { return esc(when(e.at) + " " + (e.action === "link" ? "upload link issued" : e.action) + " by " + e.by + (e.reason ? ": " + e.reason : "")); }).join("<br>") + "</p></div>";
    wireUpload("cd", c.id, types);
    $("#cd-close").addEventListener("click", function () { openCarrier = null; box.hidden = true; });
    $("#cd-veh").addEventListener("submit", function (e) {
      e.preventDefault();
      act(async function () {
        var r = await api("POST", "api/vehicle", { carrierId: c.id, plate: $("#cd-plate").value, by: me() });
        await load();
        flash("Added " + r.vehicle.plateKey + "." + (r.warnings && r.warnings.length ? " " + r.warnings.join(" ") : ""), r.warnings && r.warnings.length ? "" : "ok");
      });
    });
    $("#cd-link").addEventListener("click", function () {
      act(async function () {
        if (!confirm("Make a new link? The carrier's current link stops working.")) return;
        var r = await api("POST", "api/carrier/link", { id: c.id, by: me() });
        linkBox(c.name, r.token);
      });
    });
    $("#cd-susp").addEventListener("submit", function (e) {
      e.preventDefault();
      act(async function () { await api("POST", "api/carrier/suspend", { id: c.id, suspend: !d.suspended, by: me(), reason: $("#cd-reason").value }); await load(); });
    });
    box.querySelectorAll("[data-revoke]").forEach(function (b) {
      b.addEventListener("click", function () {
        act(async function () {
          await api("POST", "api/decision", { submissionId: b.dataset.revoke, action: "revoke", by: me(), reason: $("#rv-" + b.dataset.revoke).value });
          await load(); flash(b.dataset.revoke + " revoked.", "ok");
        });
      });
    });
    if (scroll) box.scrollIntoView({ block: "start" });
  }

  // the same upload form is used here and (separately written) in the portal
  function uploadForm(p, types, vehicles) {
    return '<form id="' + p + '-up" class="upform" autocomplete="off"><div class="row2"><div class="field"><label for="' + p + '-type">Document</label><select id="' + p + '-type" required><option value="">Choose a document</option>' +
      types.map(function (t) { return '<option value="' + esc(t.code) + '">' + esc(t.label) + "</option>"; }).join("") + '</select></div>' +
      '<div class="field"><label for="' + p + '-file">File <span class="hint">PDF, JPEG or PNG, under 10 MB</span></label><input type="file" id="' + p + '-file" accept="application/pdf,image/jpeg,image/png" required></div></div>' +
      '<p class="hint" id="' + p + '-hint"></p>' +
      '<fieldset class="plates" id="' + p + '-plates" hidden><legend>Vehicles this document covers</legend>' + (vehicles.length ? vehicles.map(function (v) {
        return '<label class="check"><input type="checkbox" name="plates" value="' + esc(v.plateKey) + '"> ' + esc(v.plateKey) + "</label>";
      }).join("") : '<span class="hint">Add a vehicle first.</span>') + "</fieldset>" +
      '<div class="row2"><div class="field"><label for="' + p + '-number" id="' + p + '-nl">Number on the document</label><div class="inp"><input type="text" id="' + p + '-number" maxlength="120" required></div></div>' +
      '<div class="field" id="' + p + '-xf" hidden><label for="' + p + '-extra" id="' + p + '-xl">Second identifier</label><div class="inp"><input type="text" id="' + p + '-extra" maxlength="120"></div></div></div>' +
      '<div class="row2" id="' + p + '-dates" hidden><div class="field"><label for="' + p + '-from">Valid from <span class="hint">if printed</span></label><div class="inp"><input type="date" id="' + p + '-from"></div></div>' +
      '<div class="field"><label for="' + p + '-exp">Expiry date <span class="hint">as printed</span></label><div class="inp"><input type="date" id="' + p + '-exp"></div></div></div>' +
      '<div class="btnrow"><button class="btn primary" type="submit">Upload for review</button></div></form>';
  }
  function wireUpload(p, carrierId, types) {
    var sel = $("#" + p + "-type");
    sel.addEventListener("change", function () {
      var t = types.find(function (x) { return x.code === sel.value; }) || {};
      $("#" + p + "-plates").hidden = t.scope !== "vehicle";
      $("#" + p + "-dates").hidden = !t.expires;
      $("#" + p + "-xf").hidden = !t.extraLabel;
      $("#" + p + "-nl").textContent = t.numberLabel || "Number on the document";
      $("#" + p + "-xl").textContent = t.extraLabel || "Second identifier";
      $("#" + p + "-hint").textContent = t.hint || "";
      // values typed for one document type must not ride along to another
      ["-number", "-extra", "-from", "-exp"].forEach(function (k) { $("#" + p + k).value = ""; });
    });
    $("#" + p + "-up").addEventListener("submit", function (e) {
      e.preventDefault();
      act(async function () {
        var t = types.find(function (x) { return x.code === sel.value; }) || {};
        var fd = new FormData();
        fd.append("carrierId", carrierId); fd.append("type", sel.value); fd.append("by", me());
        fd.append("number", $("#" + p + "-number").value);
        if (t.extraLabel) fd.append("extra", $("#" + p + "-extra").value);
        if (t.expires) { fd.append("validFrom", $("#" + p + "-from").value); fd.append("expiry", $("#" + p + "-exp").value); }
        if (t.scope === "vehicle") document.querySelectorAll("#" + p + "-plates input:checked").forEach(function (i) { fd.append("plates", i.value); });
        var f = $("#" + p + "-file").files[0];
        if (f) fd.append("file", f);
        var r = await api("POST", "api/submit", fd);
        await load();
        flash("Uploaded as " + r.id + "; it is in the review queue.", "ok");
      });
    });
  }

  // ---------- queue ----------
  async function loadQueue() {
    var q = await api("GET", "api/queue");
    $("#queue-empty").hidden = q.length > 0;
    $("#queue-list").innerHTML = q.map(function (s) {
      var t = typeOf(s.type), id = esc(s.id);
      return '<form class="record review" data-sub="' + id + '" autocomplete="off"><div class="rec-h"><strong>' + esc(s.label) + '</strong> <span class="mono">' + id + "</span></div>" +
        '<div class="rec-t">' + esc(s.carrierName) + " (" + esc(s.carrierId) + ") · uploaded " + esc(when(s.submittedAt)) + " by " + esc(s.by) + ' · <a href="api/file?id=' + id + '" target="_blank" rel="noopener">open the document</a></div>' +
        (t.hint ? '<p class="hint">' + esc(t.hint) + "</p>" : "") +
        '<div class="row2"><div class="field"><label for="q-n-' + id + '">' + esc(t.numberLabel) + ' <span class="hint">as on the document</span></label><div class="inp"><input type="text" id="q-n-' + id + '" maxlength="120"></div></div>' +
        (t.extraLabel ? '<div class="field"><label for="q-x-' + id + '">' + esc(t.extraLabel) + '</label><div class="inp"><input type="text" id="q-x-' + id + '" maxlength="120"></div></div>' : "") + "</div>" +
        (t.expires ? '<div class="row2"><div class="field"><label for="q-f-' + id + '">Valid from <span class="hint">' + (t.fromRequired ? "required" : "if printed") + '</span></label><div class="inp"><input type="date" id="q-f-' + id + '"></div></div>' +
          '<div class="field"><label for="q-e-' + id + '">Expiry date <span class="hint">as printed</span></label><div class="inp"><input type="date" id="q-e-' + id + '"></div></div></div>' +
          '<label class="check"><input type="checkbox" id="q-ne-' + id + '"> No expiry date is printed on this document</label>' : "") +
        (s.plates.length ? '<fieldset class="plates"><legend>Tick each vehicle the document names</legend>' + s.plates.map(function (pl) {
          return '<label class="check"><input type="checkbox" name="qp-' + id + '" value="' + esc(pl) + '"> ' + esc(pl) + "</label>";
        }).join("") + "</fieldset>" : "") +
        '<div class="btnrow"><button class="btn primary" type="submit">Verify</button></div>' +
        '<div class="row2"><div class="field"><label for="q-r-' + id + '">Reason, to reject</label><div class="inp"><input type="text" id="q-r-' + id + '" maxlength="300" placeholder="The carrier is shown this"></div></div><div class="field end"><button class="btn ghost" type="button" data-reject="' + id + '">Reject</button></div></div></form>';
    }).join("");
  }
  $("#queue-list").addEventListener("submit", function (e) {
    e.preventDefault();
    var f = e.target, id = f.dataset.sub, v = function (k) { var el = document.getElementById(k + id); return el ? el.value : ""; };
    act(async function () {
      var ne = document.getElementById("q-ne-" + id);
      var d = await api("POST", "api/decision", {
        submissionId: id, action: "verify", by: me(), number: v("q-n-"), extra: v("q-x-"), validFrom: v("q-f-"), expiry: v("q-e-"),
        noExpiry: !!(ne && ne.checked), plates: Array.from(f.querySelectorAll('input[name="qp-' + id + '"]:checked')).map(function (i) { return i.value; })
      });
      await load(); await loadQueue();
      flash(id + " verified as " + d.id + "." + (d.mismatch && d.mismatch.length ? " Your reading differs from the upload: " + d.mismatch.join("; ") + "." : " Your reading matches the upload."), d.mismatch && d.mismatch.length ? "" : "ok");
    });
  });
  $("#queue-list").addEventListener("click", function (e) {
    var b = e.target.closest("[data-reject]");
    if (!b) return;
    var id = b.dataset.reject;
    act(async function () {
      await api("POST", "api/decision", { submissionId: id, action: "reject", by: me(), reason: document.getElementById("q-r-" + id).value });
      await load(); await loadQueue(); flash(id + " rejected.", "ok");
    });
  });

  // ---------- board ----------
  async function loadBoard() {
    var b = await api("GET", "api/board"), counts = { red: 0, amber: 0, green: 0, grey: 0 };
    $("#warn-text").textContent = b.warnDays;
    $("#board-empty").hidden = b.rows.length > 0;
    $("#board-table tbody").innerHTML = b.rows.map(function (r) {
      counts[STATE_CLASS[r.state]]++;
      var thr = r.coveredThrough === "9999-12-31" ? "no expiry" : (r.coveredThrough || "—");
      return '<tr class="' + STATE_CLASS[r.state] + '"><td data-label="Status">' + chip(r.state) + '</td><td data-label="Carrier">' + esc(r.carrierName) + ' <span class="mono">' + esc(r.carrierId) + '</span></td><td data-label="Document">' + esc(r.label) +
        '</td><td data-label="For">' + esc(subject(r)) + '</td><td data-label="Verified through" class="mono">' + esc(thr) + '</td><td data-label="Days left" class="num">' + (r.daysLeft == null ? "—" : esc(r.daysLeft)) + '</td><td data-label="Detail">' + esc(r.detail) + "</td></tr>";
    }).join("");
    $("#board-counts").innerHTML = [["red", "failing"], ["amber", "expiring soon"], ["green", "verified"], ["grey", "not checked"]].map(function (k) {
      return '<div class="c ' + k[0] + '"><div class="n">' + counts[k[0]] + '</div><div class="l">' + k[1] + "</div></div>";
    }).join("");
  }

  // ---------- log ----------
  async function loadLog() {
    var t = await api("GET", "api/tenders");
    $("#log-empty").hidden = t.length > 0;
    $("#log-table tbody").innerHTML = t.map(function (x) {
      return '<tr class="' + (x.allowed ? "green" : "red") + '"><td data-label="Tender" class="mono">' + esc(x.id) + '</td><td data-label="Recorded">' + esc(when(x.recordedAt)) + "<br>" + esc(x.by) + '</td><td data-label="Load">' + esc(x.loadRef) +
        '</td><td data-label="Carrier">' + esc(x.carrierName) + '</td><td data-label="Truck" class="mono">' + esc(x.plate) + '</td><td data-label="Trip">' + esc(x.start) + (x.end !== x.start ? " to " + esc(x.end) : "") +
        '</td><td data-label="Result">' + (x.allowed ? '<span class="chip green">tendered</span>' : '<span class="chip red">blocked</span>') + '</td><td data-label="Reasons">' + esc(x.reasons.join("; ")) + (x.warnings.length ? '<br><span class="hint">' + esc(x.warnings.join("; ")) + "</span>" : "") + "</td></tr>";
    }).join("");
  }
  $("#log-print").addEventListener("click", function () { window.print(); });

  // ---------- settings ----------
  function renderSettings() {
    $("#warn-days").value = state.settings.warnDays;
    $("#req-list").innerHTML = ["IN", "PH"].map(function (m) {
      return '<fieldset class="reqs"><legend>' + (m === "IN" ? "India" : "Philippines") + "</legend>" + state.requirements.filter(function (r) { return r.market === m; }).map(function (r) {
        return '<label class="check req"><input type="checkbox" data-group="' + esc(r.group) + '"' + (r.required ? " checked" : "") + "> <span><strong>" + esc(r.label) + "</strong> · " + esc(r.scope === "vehicle" ? "each truck" : "the carrier") + '<span class="hint block">' + esc(r.basis) + " Accepted: " + esc(r.types.map(function (c) { return typeOf(c).label; }).join(" or ")) + "</span></span></label>";
      }).join("") + "</fieldset>";
    }).join("");
    $("#change-log").innerHTML = state.changes.length ? '<ul class="reasons">' + state.changes.slice().reverse().map(function (c) {
      return "<li>" + esc(when(c.at) + " " + c.by + ": " + c.what + " from " + c.from + " to " + c.to) + "</li>";
    }).join("") + "</ul>" : '<p class="empty">No changes yet: every line is required.</p>';
  }
  $("#req-list").addEventListener("change", function (e) {
    var i = e.target.closest("[data-group]");
    if (!i) return;
    act(async function () {
      try {
        var r = await api("PUT", "api/settings", { by: me(), group: i.dataset.group, required: i.checked });
        await load();
        flash("Saved. Trucks clear for a trip today: " + r.clearedBefore + " before, " + r.clearedAfter + " now.", r.clearedAfter > r.clearedBefore ? "" : "ok");
      } catch (err) { i.checked = !i.checked; throw err; }
    });
  });
  $("#warn-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var raw = $("#warn-days").value.trim();
    if (!/^\d+$/.test(raw)) { flash("Type a whole number of days, for example 30.", "bad"); return; }
    act(async function () { await api("PUT", "api/settings", { by: me(), warnDays: parseInt(raw, 10) }); await load(); flash("Saved.", "ok"); });
  });

  // ---------- tabs ----------
  var loaders = { queue: loadQueue, board: loadBoard, log: loadLog };
  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () {
      document.querySelectorAll("[data-tab]").forEach(function (x) { x.setAttribute("aria-pressed", x === b ? "true" : "false"); });
      document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + b.dataset.tab; });
      flash("");
      act(async function () { await load(); if (loaders[b.dataset.tab]) await loaders[b.dataset.tab](); });
    });
  });

  try { $("#me").value = localStorage.getItem("ccdg-me") || ""; } catch (e) {}
  $("#me").addEventListener("change", function () { try { localStorage.setItem("ccdg-me", me()); } catch (e) {} });
  act(load);
})();
