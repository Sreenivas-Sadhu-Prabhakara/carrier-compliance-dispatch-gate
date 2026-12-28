/* Carrier portal: the carrier's own checklist, vehicles and uploads. The link
   secret is the part after #, sent in a header and never in the address. */
(function () {
  "use strict";
  var $ = function (s) { return document.querySelector(s); };
  var token = location.hash.slice(1), me = null;

  function esc(v) {
    return String(v == null ? "" : v).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }
  function flash(msg, level) { var f = $("#flash"); f.textContent = msg; f.dataset.level = level || ""; f.hidden = !msg; if (msg) f.scrollIntoView({ block: "nearest" }); }
  async function api(method, url, body) {
    var opt = { method: method, headers: { "X-Carrier-Token": token } };
    if (body instanceof FormData) opt.body = body;
    else if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
    var res, data;
    try { res = await fetch(url, opt); } catch (e) { throw new Error("The company's computer is not answering. Try again later."); }
    try { data = await res.json(); } catch (e) { throw new Error("The answer could not be read (" + res.status + ")."); }
    if (!res.ok) throw new Error(data.error || ("Error " + res.status));
    return data;
  }
  function act(fn) { flash(""); return fn().catch(function (e) { flash(e.message, "bad"); }); }

  var TEXT = { ok: "verified", soon: "verified, expires soon", off: "not asked for", missing: "not uploaded", pending: "waiting for the company to check", rejected: "rejected: upload again", lapsed: "expired or not yet valid: upload the current one" };
  var CLS = { ok: "green", soon: "amber", off: "grey", missing: "red", pending: "amber", rejected: "red", lapsed: "red" };

  async function load() {
    me = await api("GET", "api/portal/me");
    var c = me.carrier, types = me.docTypes;
    $("#p-title").textContent = c.name + ": your documents";
    var lines = me.checklist.map(function (l) {
      return '<li class="ln ' + CLS[l.state] + '"><div class="ln-h"><span class="chip ' + CLS[l.state] + '">' + esc(TEXT[l.state]) + "</span> <strong>" + esc(l.label) + '</strong> <span class="for">' + esc(l.subject === "carrier" ? "your business" : l.subject) + "</span></div>" +
        (l.state === "ok" || l.state === "soon" ? '<div class="ln-d">' + esc(l.coveredThrough === "9999-12-31" ? "no expiry" : "valid through " + l.coveredThrough) + "</div>" : "") + "</li>";
    }).join("");
    var subs = me.submissions.slice().reverse().map(function (s) {
      var verified = s.status === "verified" ? (s.noExpiry ? " · no expiry" : s.verifiedExpiry ? " · verified expiry " + s.verifiedExpiry : "") : "";
      return "<li><strong>" + esc(s.label) + "</strong> " + esc(s.id) + (s.plates && s.plates.length ? " · " + esc(s.plates.join(", ")) : "") + " · " + esc(s.status) + esc(verified) + (s.reason ? " · reason: " + esc(s.reason) : "") + "</li>";
    }).join("");
    $("#p-body").innerHTML = '<h2>What the company needs from you</h2>' +
      (me.suspended ? '<p class="bad-t">The company has paused loads to you. Contact them.</p>' : "") +
      (lines ? '<ul class="lines">' + lines + "</ul>" : "") +
      (me.vehicles.length ? "" : '<p class="note">Add your trucks first: each truck needs its own registration, insurance and permit or franchise.</p>') +
      '<h3 class="sub">Your trucks</h3><p class="hint">' + (me.vehicles.length ? me.vehicles.map(function (v) { return esc(v.plateKey); }).join(", ") : "None yet.") + "</p>" +
      '<form id="pv" class="row2" autocomplete="off"><div class="field"><label for="pv-plate">Plate number</label><div class="inp"><input type="text" id="pv-plate" maxlength="20" placeholder="Plate number"></div></div><div class="field end"><button class="btn ghost" type="submit">Add truck</button></div></form>' +
      '<h3 class="sub">Upload a document</h3>' +
      '<form id="pu" class="upform" autocomplete="off"><div class="row2"><div class="field"><label for="pu-type">Document</label><select id="pu-type" required><option value="">Choose a document</option>' +
      types.map(function (t) { return '<option value="' + esc(t.code) + '">' + esc(t.label) + "</option>"; }).join("") + "</select></div>" +
      '<div class="field"><label for="pu-file">Photo or PDF <span class="hint">under 10 MB</span></label><input type="file" id="pu-file" accept="application/pdf,image/jpeg,image/png" required></div></div>' +
      '<p class="hint" id="pu-hint"></p>' +
      '<fieldset class="plates" id="pu-plates" hidden><legend>Trucks this document covers</legend>' + (me.vehicles.length ? me.vehicles.map(function (v) {
        return '<label class="check"><input type="checkbox" value="' + esc(v.plateKey) + '"> ' + esc(v.plateKey) + "</label>";
      }).join("") : '<span class="hint">Add a truck first.</span>') + "</fieldset>" +
      '<div class="row2"><div class="field"><label for="pu-number" id="pu-nl">Number on the document</label><div class="inp"><input type="text" id="pu-number" maxlength="120" required></div></div>' +
      '<div class="field" id="pu-xf" hidden><label for="pu-extra" id="pu-xl">Second identifier</label><div class="inp"><input type="text" id="pu-extra" maxlength="120"></div></div></div>' +
      '<div class="row2" id="pu-dates" hidden><div class="field"><label for="pu-from">Valid from <span class="hint">if printed</span></label><div class="inp"><input type="date" id="pu-from"></div></div>' +
      '<div class="field"><label for="pu-exp">Expiry date <span class="hint">as printed</span></label><div class="inp"><input type="date" id="pu-exp"></div></div></div>' +
      '<div class="btnrow"><button class="btn primary" type="submit">Upload</button></div></form>' +
      '<h3 class="sub">What you have uploaded</h3>' + (subs ? '<ul class="reasons">' + subs + "</ul>" : '<p class="empty">Nothing yet.</p>');

    var sel = $("#pu-type");
    sel.addEventListener("change", function () {
      var t = types.find(function (x) { return x.code === sel.value; }) || {};
      $("#pu-plates").hidden = t.scope !== "vehicle";
      $("#pu-dates").hidden = !t.expires;
      $("#pu-xf").hidden = !t.extraLabel;
      $("#pu-nl").textContent = t.numberLabel || "Number on the document";
      $("#pu-xl").textContent = t.extraLabel || "Second identifier";
      $("#pu-hint").textContent = t.hint || "";
      ["#pu-number", "#pu-extra", "#pu-from", "#pu-exp"].forEach(function (k) { $(k).value = ""; });
    });
    $("#pv").addEventListener("submit", function (e) {
      e.preventDefault();
      act(async function () { await api("POST", "api/portal/vehicle", { plate: $("#pv-plate").value }); await load(); flash("Truck added.", "ok"); });
    });
    $("#pu").addEventListener("submit", function (e) {
      e.preventDefault();
      act(async function () {
        var t = types.find(function (x) { return x.code === sel.value; }) || {};
        var fd = new FormData();
        fd.append("type", sel.value); fd.append("number", $("#pu-number").value);
        if (t.extraLabel) fd.append("extra", $("#pu-extra").value);
        if (t.expires) { fd.append("validFrom", $("#pu-from").value); fd.append("expiry", $("#pu-exp").value); }
        if (t.scope === "vehicle") document.querySelectorAll("#pu-plates input:checked").forEach(function (i) { fd.append("plates", i.value); });
        var f = $("#pu-file").files[0];
        if (f) fd.append("file", f);
        var r = await api("POST", "api/portal/submit", fd);
        await load();
        flash("Uploaded as " + r.id + ". The company will check it; it does not count until then.", "ok");
      });
    });
  }

  if (!token) {
    $("#p-body").innerHTML = '<h2>This link is incomplete</h2><p class="hint">The link you were sent ends with a # and a long code. Open the whole link, or ask the company that sent it for a new one. This page asks for documents only through such a link.</p>';
  } else {
    act(load).then(function () {
      if (!me) $("#p-body").innerHTML = '<h2>This link does not work</h2><p class="hint">It may have been replaced by a newer one. Ask the company that sent it for the current link.</p>';
    });
  }
})();
