/* Hamali Loading-Gang Tally — the local interface.
 *
 * Every rule lives in the Go package behind /api: the shares, the limits, the
 * levy, the checks. This file reads the answers and draws them; it works no
 * money out for itself. Everything typed goes to the server as text and is
 * parsed there by one strict parser. Pages are built with createElement and
 * textContent, never innerHTML: names are whatever the owner typed. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */
  function el(tag, className, text) {
    var n = document.createElement(tag);
    if (className) n.className = className;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function td(text, className, label) {
    var c = el("td", className, text);
    if (label) c.setAttribute("data-label", label);
    return c;
  }
  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
    if (message) box.scrollIntoView({ block: "nearest" });
  }
  function api(method, path, body) {
    var opts = { method: method, headers: {} };
    if (body !== undefined) { opts.headers["Content-Type"] = "application/json"; opts.body = JSON.stringify(body); }
    return fetch(path, opts).then(function (res) {
      return res.json().then(function (data) {
        if (!res.ok) { var err = new Error((data && data.error) || ("the tool answered " + res.status)); err.data = data; err.status = res.status; throw err; }
        return data;
      });
    });
  }
  function fail(err) { flash("Not saved: " + err.message, "bad"); }

  // Display only: paise to "₹1,23,456.50". The server did the arithmetic.
  function rs(paise) {
    var neg = paise < 0, v = Math.abs(paise), r = Math.floor(v / 100), p = v % 100;
    var s = String(r), head = s.slice(0, -3), tail = s.slice(-3);
    if (head) head = head.replace(/\B(?=(\d{2})+(?!\d))/g, ",") + ",";
    return (neg ? "-" : "") + "₹" + head + tail + "." + (p < 10 ? "0" : "") + p;
  }
  function qty(milli) {
    var s = String(Math.floor(milli / 1000)), f = milli % 1000;
    return f ? s + "." + String(1000 + f).slice(1).replace(/0+$/, "") : s;
  }
  function pct(bp) { return (bp / 100).toFixed(2).replace(/\.?0+$/, "") + "%"; }
  function localToday() {
    var d = new Date();
    return d.getFullYear() + "-" + String(d.getMonth() + 1).padStart(2, "0") + "-" + String(d.getDate()).padStart(2, "0");
  }
  function recorded(iso) {
    var d = new Date(iso);
    return isNaN(d) ? iso : d.toLocaleString();
  }
  function option(value, label) { var o = el("option", null, label); o.value = String(value); return o; }

  /* "Today" is taken when the field is filled and checked again on save: a
     page left open overnight must not log today's work as yesterday's. */
  function fillToday(input) {
    if (!input.value || (input.dataset.auto && input.value === input.dataset.auto)) {
      input.value = localToday();
      input.dataset.auto = input.value;
    }
  }
  function staleDate(input) {
    if (input.dataset.auto && input.value === input.dataset.auto && input.value !== localToday()) {
      input.value = localToday();
      input.dataset.auto = input.value;
      flash("The date still read " + input.dataset.was + ", the day this page was opened. It now reads today, " + input.value + ". Check it and save again.", "bad");
      return true;
    }
    return false;
  }
  function markDate(input) { input.dataset.was = input.value; }

  var S = null; // the last /api/state
  var KIND = { advance: "Advance given", repaid: "Advance repaid in cash", fine: "Fine", damage: "Damage or loss", other: "Other deduction" };
  var KEYLABEL = { levy_bp: "Board levy", min_daily_wage: "Minimum daily wage", deduction_cap_pct: "Deduction limit", fine_cap_pct: "Fine limit" };
  function hamalName(id) { var h = (S.hamals || []).filter(function (x) { return x.id === id; })[0]; return h ? h.name : "hamal no. " + id; }
  function settingValue(key, v) { return key === "min_daily_wage" ? rs(v) + " a day" : key === "levy_bp" ? pct(v) : v + "%"; }

  function refresh() {
    return api("GET", "/api/state").then(function (st) {
      S = st;
      byId("data-file").textContent = st.dataFile;
      byId("data-path").textContent = st.dataFile;
      byId("register-notice").textContent = st.notice;
      var bad = byId("chain-bad");
      bad.hidden = st.chain.ok;
      bad.textContent = st.chain.ok ? "" : "The register's hash chain is broken at " + st.chain.problem + " Nothing can be added until the data file is restored from a backup.";
      fillSelects();
      renderCurrent();
    }).catch(function (e) { flash("Could not read the register: " + e.message, "bad"); });
  }

  function fillSelects() {
    [["job-gang", true], ["sheet-gang", false], ["hamal-gang", false]].forEach(function (pair) {
      var sel = byId(pair[0]), keep = sel.value;
      clear(sel);
      if (!S.gangs.length) sel.appendChild(option("", "Add a gang first"));
      S.gangs.forEach(function (g) { sel.appendChild(option(g.id, g.name + (g.board ? " · " + g.board : ""))); });
      if (keep && S.gangs.some(function (g) { return String(g.id) === keep; })) sel.value = keep;
    });
    var mh = byId("money-hamal"), keepH = mh.value;
    clear(mh);
    if (!S.hamals.length) mh.appendChild(option("", "Add a hamal first"));
    S.hamals.forEach(function (h) { if (!h.left) mh.appendChild(option(h.id, h.name + " (" + h.gangName + ")")); });
    if (keepH) mh.value = keepH;
    var rate = byId("job-rate"), keepR = rate.value;
    clear(rate);
    S.rates.forEach(function (r) { rate.appendChild(option(r.seq, r.work + " · " + rs(r.paise) + " per " + r.unit + " from " + r.from)); });
    rate.appendChild(option("typed", "Type a rate for this job only"));
    // "typed" is kept only if the user picked it, not because the card was empty when the page opened
    if (keepR && (keepR !== "typed" || rate.dataset.chosen === "1") && Array.prototype.some.call(rate.options, function (o) { return o.value === keepR; })) rate.value = keepR;
    ["job-unit", "rate-unit"].forEach(function (id) {
      var sel = byId(id), keep = sel.value;
      clear(sel);
      S.units.forEach(function (u) { sel.appendChild(option(u, u)); });
      if (keep) sel.value = keep;
    });
    var dl = byId("board-list");
    clear(dl);
    S.gangs.forEach(function (g) { if (g.board) dl.appendChild(option(g.board, g.board)); });
  }

  /* ---------- tabs ---------- */
  var current = "job";
  function show(tab) {
    current = tab;
    Array.prototype.forEach.call(document.querySelectorAll("[data-tab]"), function (b) {
      b.setAttribute("aria-pressed", b.getAttribute("data-tab") === tab ? "true" : "false");
    });
    Array.prototype.forEach.call(document.querySelectorAll(".panel"), function (p) { p.hidden = p.id !== "panel-" + tab; });
    flash("");
    refresh();
  }
  function renderCurrent() {
    ({ job: renderJob, sheet: loadSheet, money: renderMoney, register: renderRegister, people: renderPeople, rules: renderRules })[current]();
  }

  /* ---------- log a job ---------- */
  var correctingJob = 0, lastUnit = null;
  function jobUnit() {
    var v = byId("job-rate").value;
    if (v === "typed") return byId("job-unit").value;
    var r = S.rates.filter(function (x) { return String(x.seq) === v; })[0];
    return r ? r.unit : "";
  }
  function onRateChange() {
    byId("job-typed").hidden = byId("job-rate").value !== "typed";
    var unit = jobUnit();
    byId("job-qty-unit").textContent = unit ? "in " + unit + (unit === "bag" || unit === "truck" ? "s, whole" : "s, up to 3 decimals") : "";
    if (lastUnit !== null && unit !== lastUnit) byId("job-qty").value = ""; // a quantity typed for one unit means nothing in another
    lastUnit = unit;
  }
  function renderMembers(checked) {
    var box = byId("job-members"), gang = Number(byId("job-gang").value);
    clear(box);
    var list = S.hamals.filter(function (h) { return !h.left; });
    list.sort(function (a, b) { return (a.gang === gang ? 0 : 1) - (b.gang === gang ? 0 : 1) || a.id - b.id; });
    list.forEach(function (h) {
      var lab = el("label", "check"), cb = el("input");
      cb.type = "checkbox"; cb.value = h.id;
      cb.checked = (checked || []).indexOf(h.id) >= 0;
      lab.appendChild(cb);
      lab.appendChild(document.createTextNode(" " + h.name + (h.gang !== gang ? " (" + h.gangName + ")" : "")));
      box.appendChild(lab);
    });
    byId("job-members-empty").hidden = list.length > 0;
  }
  function renderJob() {
    fillToday(byId("job-date"));
    markDate(byId("job-date"));
    onRateChange();
    if (!correctingJob) renderMembers(checkedMembers());
    loadJobs();
  }
  function checkedMembers() {
    return Array.prototype.map.call(document.querySelectorAll("#job-members input:checked"), function (c) { return Number(c.value); });
  }
  function loadJobs() {
    var day = byId("job-date").value;
    byId("jobs-day").textContent = day;
    if (!day) return;
    api("GET", "/api/jobs?date=" + encodeURIComponent(day)).then(function (jobs) {
      var body = byId("jobs-table").tBodies[0];
      clear(body);
      jobs.forEach(function (j) {
        var tr = el("tr");
        tr.appendChild(td("Entry " + j.seq));
        var g = td(j.gangName + " · " + j.job.truck, null, "Gang · truck");
        tr.appendChild(g);
        var w = td(j.job.work, null, "Work");
        w.appendChild(el("span", "sub2", (j.job.direction === "load" ? "Loading" : "Unloading") + (j.job.rateId ? "" : " · rate typed for this job") + (j.job.note ? " · " + j.job.note : "")));
        tr.appendChild(w);
        tr.appendChild(td(qty(j.job.qtyMilli) + " " + j.job.unit + " × " + rs(j.job.rate), "num", "Qty × rate"));
        tr.appendChild(td(rs(j.amount), "num", "Amount"));
        tr.appendChild(td(j.shares.map(function (s) { return s.name + " " + rs(s.paise); }).join(", "), null, "Shares"));
        tr.appendChild(td(j.paidBy ? "Paid, entry " + j.paidBy : "Unpaid", null, "Paid"));
        var acts = td("", "acts");
        if (!j.paidBy) {
          var c = el("button", null, "Correct"); c.type = "button";
          c.addEventListener("click", function () { startJobCorrection(j); });
          var v = el("button", null, "Void"); v.type = "button";
          v.addEventListener("click", function () { voidEntry(j.seq, "job"); });
          acts.appendChild(c); acts.appendChild(v);
        }
        tr.appendChild(acts);
        body.appendChild(tr);
      });
      byId("jobs-empty").hidden = jobs.length > 0;
    }).catch(fail);
  }
  function startJobCorrection(j) {
    correctingJob = j.seq;
    byId("job-title").textContent = "Correct job, entry " + j.seq;
    byId("job-correcting").hidden = false;
    byId("job-correcting").textContent = "The correction is saved as a new entry that replaces entry " + j.seq + "; entry " + j.seq + " stays in the register, struck through.";
    byId("job-date").value = j.job.date; byId("job-date").dataset.auto = "";
    byId("job-gang").value = j.job.gang;
    byId("job-truck").value = j.job.truck;
    byId("job-dir").value = j.job.direction;
    lastUnit = null;
    if (j.job.rateId && S.rates.some(function (r) { return r.seq === j.job.rateId; })) {
      byId("job-rate").value = j.job.rateId;
    } else {
      byId("job-rate").value = "typed";
      byId("job-work").value = j.job.work; byId("job-unit").value = j.job.unit;
      byId("job-typed-rate").value = (j.job.rate / 100).toFixed(2);
    }
    onRateChange();
    byId("job-qty").value = qty(j.job.qtyMilli);
    byId("job-note").value = j.job.note || "";
    renderMembers(j.job.members);
    byId("job-reason-field").hidden = false;
    byId("job-cancel").hidden = false;
    byId("job-save").textContent = "Save the correction";
    byId("job-title").scrollIntoView({ block: "start" });
  }
  function endJobCorrection() {
    correctingJob = 0;
    byId("job-title").textContent = "Log a loading or unloading job";
    byId("job-correcting").hidden = true;
    byId("job-reason-field").hidden = true; byId("job-reason").value = "";
    byId("job-cancel").hidden = true;
    byId("job-save").textContent = "Log the job";
  }
  function saveJob(ev) {
    ev.preventDefault();
    if (!correctingJob && staleDate(byId("job-date"))) return;
    var rateSel = byId("job-rate").value, body = {
      date: byId("job-date").value, gang: Number(byId("job-gang").value), truck: byId("job-truck").value,
      direction: byId("job-dir").value, qty: byId("job-qty").value, members: checkedMembers(), note: byId("job-note").value,
      rateId: 0, work: "", unit: "", rate: "", supersedes: correctingJob, reason: byId("job-reason").value
    };
    if (rateSel === "typed") { body.work = byId("job-work").value; body.unit = byId("job-unit").value; body.rate = byId("job-typed-rate").value; }
    else body.rateId = Number(rateSel);
    api("POST", "/api/job", body).then(function (res) {
      var j = res.entry.job;
      byId("job-preview").textContent = "Saved as entry " + res.seq + ": " + qty(j.qtyMilli) + " " + j.unit + " × " + rs(j.rate) + ", shared among " + j.members.length + " hamal(s). The shares are listed below.";
      flash((correctingJob ? "Correction saved as entry " : "Job saved as entry ") + res.seq + ".", "ok");
      endJobCorrection();
      byId("job-qty").value = ""; byId("job-truck").value = ""; byId("job-note").value = "";
      renderMembers([]); // each job's hamals are ticked afresh: last truck's gang is not assumed
      refresh();
    }).catch(fail);
  }
  function voidEntry(seq, what) {
    var reason = window.prompt("Why is " + what + " entry " + seq + " being voided? It stays in the register, struck through.");
    if (reason === null) return;
    api("POST", "/api/void", { seq: seq, reason: reason }).then(function (res) {
      flash("Entry " + seq + " voided by entry " + res.seq + ".", "ok");
      refresh();
    }).catch(fail);
  }

  /* ---------- wage sheet ---------- */
  function totals(items) {
    var box = el("div", "totals");
    items.forEach(function (it) {
      var c = el("div", "c");
      c.appendChild(el("div", "n", it[1]));
      c.appendChild(el("div", "l", it[0]));
      box.appendChild(c);
    });
    return box;
  }
  function appliedText(a, label) {
    var line = el("div");
    line.appendChild(el("strong", null, label + ": "));
    line.appendChild(document.createTextNode(a.value + " from " + a.from + " · "));
    if (a.seq) {
      line.appendChild(document.createTextNode("entry " + a.seq + ", source: "));
      line.appendChild(a.source ? document.createTextNode(a.source) : el("span", "tagline warn", "none recorded: unverified"));
    } else {
      line.appendChild(document.createTextNode("the tool's default, source: " + a.source));
    }
    return line;
  }
  function figures(levyRates, minWage, dedCap, fineCap) {
    var box = el("div", "figures");
    (levyRates || []).forEach(function (a) { box.appendChild(appliedText({ value: pct(a.value) + " of gross wages", from: a.from, seq: a.seq, source: a.source }, "Levy")); });
    (minWage || []).forEach(function (a) { box.appendChild(appliedText({ value: rs(a.value) + " a day", from: a.from, seq: a.seq, source: a.source }, "Minimum daily wage")); });
    if (dedCap) box.appendChild(appliedText({ value: dedCap.value + "% of wages", from: dedCap.from, seq: dedCap.seq, source: dedCap.source }, "Deduction limit"));
    if (fineCap) box.appendChild(appliedText({ value: fineCap.value + "% of wages", from: fineCap.from, seq: fineCap.seq, source: fineCap.source }, "Fine limit"));
    return box;
  }
  function linesTable(lines, withNotes) {
    var wrap = el("div", "tablewrap"); wrap.tabIndex = 0;
    var t = el("table", "breakdown board"), head = el("tr");
    ["Hamal", "Gross", "Fines", "Damage", "Other", "Advance recovered", "Net to pay", "Advance still owed", "Deductions carried"].forEach(function (h, i) {
      head.appendChild(el("th", i ? "num" : null, h));
    });
    var thead = el("thead"); thead.appendChild(head); t.appendChild(thead);
    var body = el("tbody");
    lines.forEach(function (l) {
      var tr = el("tr", l.belowMinDays && l.belowMinDays.length ? "warn" : null), name = td(l.name);
      name.appendChild(el("span", "sub2", "no. " + l.hamal + (l.boardNo ? " · Board no. " + l.boardNo : "") + (l.jobs ? " · " + l.jobs + " job(s)" : "")));
      if (withNotes && l.notes && l.notes.length) {
        var ul = el("ul", "notes");
        l.notes.forEach(function (n) { ul.appendChild(el("li", null, n)); });
        name.appendChild(ul);
      }
      tr.appendChild(name);
      [["Gross", l.gross], ["Fines", l.fine], ["Damage", l.damage], ["Other", l.other], ["Advance recovered", l.advance], ["Net to pay", l.net], ["Advance still owed", l.advanceLeft], ["Deductions carried", l.pendingLeft]].forEach(function (p) {
        tr.appendChild(td(rs(p[1]), "num", p[0]));
      });
      body.appendChild(tr);
    });
    t.appendChild(body); wrap.appendChild(t);
    return wrap;
  }
  function msgList(items, cls, title) {
    var frag = document.createDocumentFragment();
    if (!items.length) return frag;
    frag.appendChild(el("h3", "sub", title));
    var ul = el("ul", "msgs " + cls);
    items.forEach(function (m) { ul.appendChild(el("li", null, m)); });
    frag.appendChild(ul);
    return frag;
  }
  function loadSheet() {
    fillToday(byId("sheet-through")); fillToday(byId("sheet-paid"));
    var out = byId("sheet-out"), gang = byId("sheet-gang").value;
    clear(out);
    if (!gang) { out.appendChild(el("p", "empty", "Add a gang and log a job first.")); return; }
    var q = "?gang=" + encodeURIComponent(gang) + "&through=" + encodeURIComponent(byId("sheet-through").value) + "&paidOn=" + encodeURIComponent(byId("sheet-paid").value);
    api("GET", "/api/sheet" + q).then(function (sh) { renderSheet(sh); }).catch(function (e) { out.appendChild(el("p", "flash", e.message)); });
  }
  function renderSheet(sh) {
    var out = byId("sheet-out");
    clear(out);
    out.appendChild(el("div", "stamp", "DRAFT · NOT POSTED"));
    out.appendChild(el("h3", "sub", sh.gangName + (sh.board ? " · " + sh.board : "") + " · work " + sh.from + " to " + sh.through + " · pay day " + sh.paidOn));
    out.appendChild(msgList(sh.blockers, "block", "Cannot be posted yet"));
    out.appendChild(msgList(sh.warnings, "", "Check before paying"));
    var t = [["Gross wages", rs(sh.gross)], ["Deducted", rs(sh.deducted)], ["Net to hamals", rs(sh.net)]];
    if (sh.board) { t.push(["Levy to the Board", rs(sh.levy)]); t.push(["Wages + levy", rs(sh.toRemit)]); }
    out.appendChild(totals(t));
    if (sh.board) out.appendChild(el("p", "hint", "Levy is worked out on gross wages at the rate in force on each job's date, rounded half up to the paisa once for the sheet. Whether your Board charges it on gross wages, and whether wages are paid through the Board, is in its own scheme: check it."));
    out.appendChild(figures(sh.levyRates, sh.minWage, sh.deductionCap, sh.fineCap));
    if (sh.lines.length) out.appendChild(linesTable(sh.lines, true));
    if (sh.jobs.length) {
      out.appendChild(el("h3", "sub", "Jobs on this sheet"));
      var wrap = el("div", "tablewrap"); wrap.tabIndex = 0;
      var tb = el("table", "breakdown board"), th = el("thead"), hr = el("tr");
      ["Entry", "Date · truck", "Work", "Qty × rate", "Amount", "Shares"].forEach(function (h, i) { hr.appendChild(el("th", i === 3 || i === 4 ? "num" : null, h)); });
      th.appendChild(hr); tb.appendChild(th);
      var body = el("tbody");
      sh.jobs.forEach(function (j) {
        var tr = el("tr", j.late ? "warn" : null), first = td("Entry " + j.seq);
        if (j.late) first.appendChild(el("span", "sub2", "late: recorded after this day was paid"));
        tr.appendChild(first);
        tr.appendChild(td(j.job.date + " · " + j.job.truck, null, "Date · truck"));
        tr.appendChild(td(j.job.work, null, "Work"));
        tr.appendChild(td(qty(j.job.qtyMilli) + " " + j.job.unit + " × " + rs(j.job.rate), "num", "Qty × rate"));
        tr.appendChild(td(rs(j.amount), "num", "Amount"));
        tr.appendChild(td(j.shares.map(function (s) { return s.name + " " + rs(s.paise); }).join(", "), null, "Shares"));
        body.appendChild(tr);
      });
      tb.appendChild(body); wrap.appendChild(tb); out.appendChild(wrap);
    }
    var box = el("div", "postbox");
    var lab = el("label", "check"), cb = el("input");
    cb.type = "checkbox"; cb.id = "post-checked";
    lab.appendChild(cb);
    lab.appendChild(document.createTextNode(" I have checked the levy rate, the minimum wage and the limits above against the current Board notice and State notification."));
    box.appendChild(lab);
    var f = el("div", "field"), l = el("label", null, "Your name"), inp = el("input");
    l.setAttribute("for", "post-by"); inp.type = "text"; inp.id = "post-by"; inp.autocomplete = "name";
    f.appendChild(l); f.appendChild(inp); box.appendChild(f);
    var row = el("div", "btnrow"), post = el("button", "btn primary", "Post this sheet as paid"), pr = el("button", "btn ghost", "Print the draft");
    post.type = "button"; pr.type = "button";
    post.disabled = sh.blockers.length > 0;
    post.addEventListener("click", function () {
      markDate(byId("sheet-paid"));
      if (staleDate(byId("sheet-paid"))) { byId("sheet-through").value = byId("sheet-paid").value; loadSheet(); return; }
      api("POST", "/api/pay", { gang: sh.gang, through: sh.through, paidOn: sh.paidOn, checked: cb.checked, confirmedBy: inp.value, seenGross: sh.gross, seenNet: sh.net })
        .then(function (res) {
          flash("Posted as entry " + res.seq + ". It is now in the wage register and cannot be edited; a mistake is put right by reversing it.", "ok");
          clear(out);
          var stamp = el("div", "stamp posted", "POSTED · ENTRY " + res.seq);
          out.appendChild(stamp);
          out.appendChild(paymentCard({ seq: res.seq, payment: res.entry.payment, recorded: res.entry.recorded }, false));
          refreshQuiet();
        }).catch(fail);
    });
    pr.addEventListener("click", function () { window.print(); });
    row.appendChild(post); row.appendChild(pr); box.appendChild(row);
    out.appendChild(box);
  }
  function refreshQuiet() { return api("GET", "/api/state").then(function (st) { S = st; fillSelects(); }); }

  /* ---------- advances & deductions ---------- */
  function renderMoney() {
    fillToday(byId("money-date")); markDate(byId("money-date"));
    var body = byId("bal-table").tBodies[0];
    clear(body);
    S.balances.forEach(function (b) {
      var tr = el("tr", b.left ? "gone" : null), n = td(b.name);
      n.appendChild(el("span", "sub2", "no. " + b.hamal + (b.left ? " · has left" : "")));
      tr.appendChild(n);
      tr.appendChild(td(b.gang, null, "Gang"));
      tr.appendChild(td(rs(b.unpaid), "num", "Unpaid work"));
      tr.appendChild(td(rs(b.advanceOwed), "num", "Advance owed"));
      tr.appendChild(td(rs(b.pending), "num", "Deductions waiting"));
      body.appendChild(tr);
    });
    byId("bal-empty").hidden = S.balances.length > 0;
    var mb = byId("money-table").tBodies[0];
    clear(mb);
    S.money.forEach(function (m) {
      var tr = el("tr");
      tr.appendChild(td("Entry " + m.seq));
      tr.appendChild(td(m.name, null, "Hamal"));
      tr.appendChild(td(m.money.date, null, "Date"));
      tr.appendChild(td(KIND[m.money.kind] || m.money.kind, null, "What"));
      tr.appendChild(td(rs(m.money.paise), "num", "Amount"));
      tr.appendChild(td(m.money.note || "", null, "Note"));
      var acts = td("", "acts"), v = el("button", null, "Void");
      v.type = "button";
      v.addEventListener("click", function () { voidEntry(m.seq, "this"); });
      acts.appendChild(v); tr.appendChild(acts);
      mb.appendChild(tr);
    });
    byId("money-empty").hidden = S.money.length > 0;
  }
  function saveMoney(ev) {
    ev.preventDefault();
    if (staleDate(byId("money-date"))) return;
    api("POST", "/api/money", { hamal: Number(byId("money-hamal").value), kind: byId("money-kind").value, amount: byId("money-amount").value, date: byId("money-date").value, note: byId("money-note").value, supersedes: 0, reason: "" })
      .then(function (res) {
        flash("Recorded as entry " + res.seq + ": " + (KIND[res.entry.money.kind]) + " " + rs(res.entry.money.paise) + " for " + hamalName(res.entry.money.hamal) + ".", "ok");
        byId("money-amount").value = ""; byId("money-note").value = "";
        refresh();
      }).catch(fail);
  }

  /* ---------- register ---------- */
  function paymentCard(pv, withReverse) {
    var p = pv.payment, card = el("div", "payment" + (pv.reversedBy ? " gone" : ""));
    var h = el("h3", null, "Payment entry " + pv.seq + " · " + p.gangName + (p.board ? " · " + p.board : ""));
    if (pv.reversedBy) { h.appendChild(document.createTextNode(" ")); h.appendChild(el("span", "tagline bad", "REVERSED by entry " + pv.reversedBy)); }
    card.appendChild(h);
    card.appendChild(el("p", "meta", "Work " + p.from + " to " + p.through + " · paid " + p.paidOn + " · " + p.jobs.length + " job(s) · recorded " + recorded(pv.recorded) + " · figures checked by " + p.confirmed));
    var t = [["Gross wages", rs(p.gross)], ["Deducted", rs(p.deducted)], ["Net paid", rs(p.net)]];
    if (p.board) { t.push(["Levy", rs(p.levy)]); t.push(["Wages + levy", rs(p.gross + p.levy)]); }
    card.appendChild(totals(t));
    var fig = figures(p.levyRates, p.minWage, null, null);
    fig.appendChild(el("div", null, "Limits applied: all deductions " + p.deductionCapPct + "% of wages, fines " + p.fineCapPct + "% of wages."));
    card.appendChild(fig);
    card.appendChild(linesTable(p.lines, false));
    var below = p.lines.filter(function (l) { return l.belowMinDays && l.belowMinDays.length; });
    below.forEach(function (l) { card.appendChild(el("p", "hint", l.name + " was below the minimum daily wage on " + l.belowMinDays.join(", ") + ".")); });
    var row = el("div", "btnrow"), pr = el("button", "btn ghost", "Print");
    pr.type = "button";
    pr.addEventListener("click", function () { window.print(); });
    row.appendChild(pr);
    if (withReverse && !pv.reversedBy) {
      var rv = el("button", "btn ghost", "Reverse this payment");
      rv.type = "button";
      rv.addEventListener("click", function () { voidEntry(pv.seq, "payment"); });
      row.appendChild(rv);
    }
    card.appendChild(row);
    return card;
  }
  function renderRegister() {
    var box = byId("payments");
    clear(box);
    S.payments.slice().reverse().forEach(function (pv) { box.appendChild(paymentCard(pv, true)); });
    byId("payments-empty").hidden = S.payments.length > 0;
    api("GET", "/api/entries").then(function (entries) {
      var body = byId("entries-table").tBodies[0];
      clear(body);
      entries.forEach(function (e) {
        var tr = el("tr", e.replacedBy ? "gone" : null), first = td("Entry " + e.seq);
        if (e.replacedBy) first.appendChild(el("span", "sub2", "replaced by entry " + e.replacedBy));
        tr.appendChild(first);
        tr.appendChild(td(recorded(e.recorded), null, "Recorded"));
        tr.appendChild(td(e.kind + (e.supersedes ? " (replaces " + e.supersedes + ")" : ""), null, "Kind"));
        var what = td(e.summary, null, "What");
        if (e.reason) what.appendChild(el("span", "sub2", "Reason: " + e.reason));
        tr.appendChild(what);
        body.appendChild(tr);
      });
    }).catch(fail);
  }
  function verify() {
    api("GET", "/api/state").then(function (st) {
      var r = byId("chain-result");
      r.className = "chainok " + (st.chain.ok ? "good" : "bad");
      r.textContent = st.chain.ok ? "The chain verifies: all " + st.chain.entries + " entries are as they were written." : "Broken at " + st.chain.problem;
    }).catch(fail);
  }

  /* ---------- gangs & hamals ---------- */
  var correctingGang = 0, correctingHamal = 0;
  function renderPeople() {
    var gb = byId("gang-table").tBodies[0];
    clear(gb);
    S.gangs.forEach(function (g) {
      var tr = el("tr");
      tr.appendChild(td(g.name));
      tr.appendChild(td(g.board || "No Board", null, "Board"));
      var a = td("", "acts"), b = el("button", null, "Correct");
      b.type = "button";
      b.addEventListener("click", function () {
        correctingGang = g.seq;
        byId("gang-name").value = g.name; byId("gang-board").value = g.board;
        byId("gang-title").textContent = "Correct gang " + g.name;
        byId("gang-reason-field").hidden = false; byId("gang-cancel").hidden = false;
        byId("gang-save").textContent = "Save the correction";
      });
      a.appendChild(b); tr.appendChild(a); gb.appendChild(tr);
    });
    var hb = byId("hamal-table").tBodies[0];
    clear(hb);
    S.hamals.forEach(function (h) {
      var tr = el("tr", h.left ? "gone" : null);
      tr.appendChild(td("No. " + h.id));
      tr.appendChild(td(h.name + (h.left ? " (has left)" : ""), null, "Name"));
      tr.appendChild(td(h.gangName, null, "Gang"));
      tr.appendChild(td(h.boardNo || "", null, "Board no."));
      var a = td("", "acts"), b = el("button", null, "Correct");
      b.type = "button";
      b.addEventListener("click", function () {
        correctingHamal = h.seq;
        byId("hamal-name").value = h.name; byId("hamal-gang").value = h.gang; byId("hamal-board").value = h.boardNo || "";
        byId("hamal-left").checked = !!h.left;
        byId("hamal-title").textContent = "Correct hamal no. " + h.id;
        byId("hamal-left-field").hidden = false; byId("hamal-reason-field").hidden = false; byId("hamal-cancel").hidden = false;
        byId("hamal-save").textContent = "Save the correction";
      });
      a.appendChild(b); tr.appendChild(a); hb.appendChild(tr);
    });
  }
  function resetGang() {
    correctingGang = 0; byId("gang-form").reset();
    byId("gang-title").textContent = "Add a gang"; byId("gang-reason-field").hidden = true; byId("gang-cancel").hidden = true;
    byId("gang-save").textContent = "Add the gang";
  }
  function resetHamal() {
    correctingHamal = 0; byId("hamal-name").value = ""; byId("hamal-board").value = ""; byId("hamal-left").checked = false; byId("hamal-reason").value = "";
    byId("hamal-title").textContent = "Add a hamal"; byId("hamal-left-field").hidden = true; byId("hamal-reason-field").hidden = true; byId("hamal-cancel").hidden = true;
    byId("hamal-save").textContent = "Add the hamal";
  }
  function saveGang(ev) {
    ev.preventDefault();
    api("POST", "/api/gang", { name: byId("gang-name").value, board: byId("gang-board").value, supersedes: correctingGang, reason: byId("gang-reason").value })
      .then(function (res) { flash("Gang saved as entry " + res.seq + ".", "ok"); resetGang(); refresh(); }).catch(fail);
  }
  function saveHamal(ev) {
    ev.preventDefault();
    api("POST", "/api/hamal", { name: byId("hamal-name").value, gang: Number(byId("hamal-gang").value), boardNo: byId("hamal-board").value, left: byId("hamal-left").checked, supersedes: correctingHamal, reason: byId("hamal-reason").value })
      .then(function (res) { flash("Hamal no. " + res.entry.hamal.id + " saved as entry " + res.seq + ".", "ok"); resetHamal(); refresh(); }).catch(fail);
  }

  /* ---------- rates & rules ---------- */
  function renderRules() {
    fillToday(byId("rate-from")); fillToday(byId("set-from"));
    onKeyChange();
    var rb = byId("rate-table").tBodies[0];
    clear(rb);
    S.rates.slice().sort(function (a, b) { return a.work.localeCompare(b.work) || (a.from < b.from ? -1 : 1); }).forEach(function (r) {
      var tr = el("tr");
      tr.appendChild(td("Entry " + r.seq));
      tr.appendChild(td(r.work, null, "Work"));
      tr.appendChild(td(r.unit, null, "Per"));
      tr.appendChild(td(rs(r.paise), "num", "Rate"));
      tr.appendChild(td(r.from, null, "From"));
      var a = td("", "acts"), v = el("button", null, "Void");
      v.type = "button"; v.addEventListener("click", function () { voidEntry(r.seq, "rate"); });
      a.appendChild(v); tr.appendChild(a); rb.appendChild(tr);
    });
    var sb = byId("set-table").tBodies[0];
    clear(sb);
    S.settings.forEach(function (s) {
      var tr = el("tr");
      tr.appendChild(td("Entry " + s.seq));
      tr.appendChild(td(KEYLABEL[s.key] + (s.board ? " · " + s.board : ""), null, "Figure"));
      tr.appendChild(td(settingValue(s.key, s.value), "num", "Value"));
      tr.appendChild(td(s.from, null, "From"));
      var src = td("", null, "Source");
      if (s.source) src.textContent = s.source; else src.appendChild(el("span", "tagline warn", "none recorded: unverified"));
      tr.appendChild(src);
      var a = td("", "acts"), v = el("button", null, "Void");
      v.type = "button"; v.addEventListener("click", function () { voidEntry(s.seq, "setting"); });
      a.appendChild(v); tr.appendChild(a); sb.appendChild(tr);
    });
    var d = byId("defaults");
    clear(d);
    d.className = "defaults";
    S.defaults.forEach(function (r) {
      var line = el("div");
      line.appendChild(el("strong", null, r.label + ": " + r.value + "%. "));
      line.appendChild(document.createTextNode(r.law + ". Source: " + r.source + " (checked " + r.checked + "). "));
      if (r.caution) line.appendChild(el("span", "tagline warn", r.caution));
      d.appendChild(line);
    });
  }
  function onKeyChange() {
    var k = byId("set-key").value;
    byId("set-board-field").hidden = k !== "levy_bp";
    byId("set-value").placeholder = k === "min_daily_wage" ? "rupees a day" : "per cent";
  }
  function saveRate(ev, acknowledge) {
    if (ev) ev.preventDefault();
    var box = byId("rate-affected");
    api("POST", "/api/rate", { work: byId("rate-work").value, unit: byId("rate-unit").value, rate: byId("rate-rate").value, from: byId("rate-from").value, acknowledge: !!acknowledge, supersedes: 0, reason: "" })
      .then(function (res) {
        clear(box);
        flash("Rate saved as entry " + res.seq + "." + (res.affected.length ? " Jobs still at their old rate: entries " + res.affected.join(", ") + ". Correct each one under Log a job if the new rate applies to it." : ""), "ok");
        byId("rate-work").value = ""; byId("rate-rate").value = "";
        refresh();
      }).catch(function (e) {
        clear(box);
        if (e.status === 409) {
          var list = el("ul", "msgs");
          list.appendChild(el("li", null, e.message));
          box.appendChild(list);
          var again = el("button", "btn", "Save anyway; I will correct those jobs");
          again.type = "button";
          again.addEventListener("click", function () { saveRate(null, true); });
          box.appendChild(again);
          return;
        }
        fail(e);
      });
  }
  function saveSetting(ev) {
    ev.preventDefault();
    api("POST", "/api/setting", { key: byId("set-key").value, board: byId("set-board").value, value: byId("set-value").value, from: byId("set-from").value, source: byId("set-source").value, supersedes: 0, reason: "" })
      .then(function (res) {
        flash("Figure saved as entry " + res.seq + "." + (res.entry.setting.source ? "" : " No source was given, so the sheet will show it as unverified."), res.entry.setting.source ? "ok" : "bad");
        byId("set-value").value = ""; byId("set-source").value = "";
        refresh();
      }).catch(fail);
  }

  /* ---------- wiring ---------- */
  Array.prototype.forEach.call(document.querySelectorAll("[data-tab]"), function (b) {
    b.addEventListener("click", function () { show(b.getAttribute("data-tab")); });
  });
  byId("job-form").addEventListener("submit", saveJob);
  byId("job-rate").addEventListener("change", function () { byId("job-rate").dataset.chosen = "1"; onRateChange(); });
  byId("job-unit").addEventListener("change", onRateChange);
  byId("job-gang").addEventListener("change", function () { renderMembers([]); }); // a new gang: tick again
  byId("job-date").addEventListener("change", loadJobs);
  byId("job-cancel").addEventListener("click", function () { endJobCorrection(); renderJob(); });
  ["sheet-gang", "sheet-through", "sheet-paid"].forEach(function (id) { byId(id).addEventListener("change", loadSheet); });
  byId("money-form").addEventListener("submit", saveMoney);
  byId("verify-btn").addEventListener("click", verify);
  byId("gang-form").addEventListener("submit", saveGang);
  byId("gang-cancel").addEventListener("click", resetGang);
  byId("hamal-form").addEventListener("submit", saveHamal);
  byId("hamal-cancel").addEventListener("click", resetHamal);
  byId("rate-form").addEventListener("submit", function (ev) { saveRate(ev, false); });
  byId("set-form").addEventListener("submit", saveSetting);
  byId("set-key").addEventListener("change", onKeyChange);
  refresh();
})();
