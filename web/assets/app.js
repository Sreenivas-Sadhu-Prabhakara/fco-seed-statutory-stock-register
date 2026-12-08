/* FCO & Seed Statutory Stock Register — the local interface.
 *
 * Every rule lives in the Go package behind /api: balances, first-expiry-first
 * allocation, the expiry and negative-stock refusals, the inspection check.
 * This file reads the answers and draws them.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * purchaser's name is whatever was typed, and it goes in as text. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function val(id) { return byId(id).value.trim(); }
  function setVal(id, v) { byId(id).value = v === undefined || v === null ? "" : v; }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (k) {
      var v = params[k];
      if (v === undefined || v === null || v === "") return;
      parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(v));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (method !== "GET") flash("");
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  function table(node, headers, rows) {
    clear(node);
    var thead = el("thead"), tr = el("tr");
    headers.forEach(function (h) {
      var th = el("th", h.num ? "num" : "", h.label || h);
      tr.appendChild(th);
    });
    thead.appendChild(tr);
    node.appendChild(thead);
    var tbody = el("tbody");
    rows.forEach(function (r) { tbody.appendChild(r); });
    node.appendChild(tbody);
  }
  function td(text, cls) { return el("td", cls || "", text); }
  function num(text) { return el("td", "num", text); }
  function button(label, cls, onClick) {
    var b = el("button", cls || "", label);
    b.type = "button";
    b.addEventListener("click", onClick);
    return b;
  }

  /* ---------- state ---------- */

  var state = null;

  function product(id) {
    for (var i = 0; i < state.products.length; i++) if (state.products[i].id === id) return state.products[i];
    return null;
  }
  function source(id) {
    for (var i = 0; i < state.sources.length; i++) if (state.sources[i].id === id) return state.sources[i];
    return null;
  }
  function title(p) {
    var t = p.name + (p.grade ? " · " + p.grade : "");
    return p.maker ? t + " (" + p.maker + ")" : t;
  }
  function sourceLabel(s) { return s.principal + (s.certNo ? " — " + s.certNo : ""); }

  function fillSelect(select, options, keep) {
    var before = select.value;
    clear(select);
    options.forEach(function (o) {
      var opt = el("option", "", o.label);
      opt.value = o.value;
      select.appendChild(opt);
    });
    if (keep && options.some(function (o) { return o.value === before; })) select.value = before;
  }

  function productOptions(kind) {
    return state.products
      .filter(function (p) { return !kind || p.kind === kind; })
      .map(function (p) { return { value: p.id, label: (p.kind === "seed" ? "Seed: " : "Fert: ") + title(p) }; });
  }

  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      byId("data-file-full").textContent = s.dataFile;
      ["inspect-asof", "board-asof", "ver-asof", "in-date", "out-date"].forEach(function (id) {
        if (!byId(id).value) byId(id).value = s.today;
      });
      if (!byId("abs-month").value) byId("abs-month").value = s.today.slice(0, 7);
      fillSelect(byId("in-type"), s.types.filter(function (t) { return t.in; }).map(function (t) { return { value: t.code, label: t.label }; }), true);
      fillSelect(byId("out-type"), s.types.filter(function (t) { return !t.in; }).map(function (t) { return { value: t.code, label: t.label }; }), true);
      ["in-product", "out-product", "reg-product"].forEach(function (id) { fillSelect(byId(id), productOptions(), true); });
      drawInLots();
      drawOutLots();
      drawMasters();
      drawDealer();
      refreshCurrent();
    });
  }

  /* ---------- tabs ---------- */

  var current = "inspect";
  function show(tab) {
    current = tab;
    document.querySelectorAll("[data-tab]").forEach(function (b) {
      b.setAttribute("aria-pressed", String(b.getAttribute("data-tab") === tab));
    });
    document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + tab; });
    flash("");
    refreshCurrent();
  }
  function refreshCurrent() {
    var draw = { inspect: drawInspect, register: drawRegister, board: drawBoard, abstract: drawAbstract, verify: drawVerify }[current];
    if (draw) draw();
  }

  function sheetHead(node, heading, extra) {
    var b = state.business, box = el("div", "sheethead");
    box.appendChild(el("h3", "", heading));
    box.appendChild(el("p", "", (b.name || "Dealer name not entered") + (b.address ? ", " + b.address : "")));
    var lic = [];
    if (b.fertLicenceNo) lic.push("Fertilizer reg. " + b.fertLicenceNo + (b.fertLicenceValidTo ? " valid to " + b.fertLicenceValidTo : ""));
    if (b.seedLicenceNo) lic.push("Seed licence " + b.seedLicenceNo + (b.seedLicenceValidTo ? " valid to " + b.seedLicenceValidTo : ""));
    if (lic.length) box.appendChild(el("p", "", lic.join(" · ")));
    if (extra) box.appendChild(el("p", "", extra));
    node.appendChild(box);
  }

  /* ---------- inspection ---------- */

  function drawInspect() {
    api("GET", "api/inspect" + query({ asOf: val("inspect-asof") })).then(function (r) {
      var body = byId("inspect-body");
      clear(body);
      var counts = el("div", "counts");
      [[r.objections, "Objections", r.objections ? "red" : "green"], [r.warnings, "Warnings", r.warnings ? "amber" : "green"], [state.entries, "Entries in the book", ""]]
        .forEach(function (c) {
          var box = el("div", "c " + c[2]);
          box.appendChild(el("div", "n", c[0]));
          box.appendChild(el("div", "l", c[1]));
          counts.appendChild(box);
        });
      body.appendChild(counts);
      if (!state.products.length) {
        body.appendChild(el("p", "empty", "The register is empty. Start under Products & certificates, then enter your opening stock as receipts."));
        return;
      }
      if (!r.findings.length) {
        body.appendChild(el("p", "", "Nothing in the book needs attention on " + r.asOf + "."));
        return;
      }
      var list = el("ul", "findings");
      r.findings.forEach(function (f) {
        var li = el("li", f.severity);
        var what = el("div", "what");
        what.appendChild(el("span", "chip " + f.severity, f.severity));
        what.appendChild(document.createTextNode(f.what));
        li.appendChild(what);
        li.appendChild(el("div", "act", f.action));
        list.appendChild(li);
      });
      body.appendChild(list);
    }).catch(fail);
  }

  /* ---------- entry ---------- */

  function lotsOf(productID) {
    return state.lots.filter(function (l) { return l.productId === productID; });
  }
  function lotLabel(l) {
    var bal = state.balances[l.id] || "0";
    return l.lotNo + " — " + bal + " on hand" + (l.expiry ? " · valid to " + l.expiry : "");
  }

  function drawInLots() {
    var pid = byId("in-product").value, p = product(pid);
    var opts = [{ value: "", label: "A new lot" }].concat(lotsOf(pid).map(function (l) { return { value: l.id, label: lotLabel(l) }; }));
    fillSelect(byId("in-lot"), opts, true);
    byId("in-newlot").hidden = byId("in-lot").value !== "";
    var srcs = [{ value: "", label: "Not recorded" }].concat(state.sources
      .filter(function (s) { return p && s.kind === p.kind; })
      .map(function (s) { return { value: s.id, label: sourceLabel(s) }; }));
    fillSelect(byId("nl-source"), srcs, true);
    byId("in-unit").textContent = p ? "in " + p.unit : "";
  }

  function drawOutLots() {
    var pid = byId("out-product").value, p = product(pid);
    var opts = [{ value: "", label: "First to expire first (automatic)" }].concat(lotsOf(pid)
      .filter(function (l) { return state.balances[l.id] && state.balances[l.id] !== "0"; })
      .map(function (l) { return { value: l.id, label: lotLabel(l) }; }));
    fillSelect(byId("out-lot"), opts, true);
    byId("out-unit").textContent = p ? "in " + p.unit : "";
    if (p && !byId("out-rate").value && byId("out-type").value === "sale" && p.rate !== "0.00") byId("out-rate").value = p.rate;
    clear(byId("out-preview"));
  }

  function setDir(dir) {
    document.querySelectorAll("[data-dir]").forEach(function (b) { b.setAttribute("aria-pressed", String(b.getAttribute("data-dir") === dir)); });
    byId("in-form").hidden = dir !== "in";
    byId("out-form").hidden = dir !== "out";
  }

  function submitIn(e) {
    e.preventDefault();
    var body = {
      txn: {
        date: val("in-date"), type: byId("in-type").value, lotId: byId("in-lot").value, qty: val("in-qty"),
        party: val("in-party"), docNo: val("in-doc"), docDate: val("in-docdate"), rate: val("in-rate"), remarks: val("in-remarks")
      },
      newLot: {
        productId: byId("in-product").value, lotNo: val("nl-lotno"), sourceId: byId("nl-source").value,
        mfgDate: val("nl-mfg"), testDate: val("nl-test"), expiry: val("nl-expiry"), notes: val("nl-notes")
      }
    };
    api("POST", "api/receipt", body).then(function (t) {
      ["in-qty", "in-doc", "in-docdate", "in-remarks", "in-rate", "nl-lotno", "nl-mfg", "nl-test", "nl-expiry", "nl-notes"].forEach(function (id) { setVal(id, ""); });
      return load().then(function () {
        byId("in-lot").value = t.lotId;
        drawInLots();
        flash("Booked in: " + t.qty + " on " + t.date + ".", "ok");
      });
    }).catch(fail);
  }

  function outBody() {
    return {
      productId: byId("out-product").value,
      txn: {
        date: val("out-date"), type: byId("out-type").value, lotId: byId("out-lot").value, qty: val("out-qty"),
        party: val("out-party"), place: val("out-place"), docNo: val("out-doc"), docDate: val("out-docdate"),
        rate: val("out-rate"), remarks: val("out-remarks")
      }
    };
  }

  function previewOut() {
    var b = outBody(), box = byId("out-preview");
    clear(box);
    if (b.txn.lotId) { box.textContent = "It will take the lot you chose."; return; }
    api("GET", "api/allocate" + query({ product: b.productId, qty: b.txn.qty, asOf: b.txn.date, type: b.txn.type })).then(function (plan) {
      box.textContent = "It will take " + plan.map(function (a) { return a.qty + " from lot " + a.lotNo + (a.expiry ? " (valid to " + a.expiry + ")" : ""); }).join(", then ") + ".";
    }).catch(fail);
  }

  function submitOut(e) {
    e.preventDefault();
    api("POST", "api/issue", outBody()).then(function (lines) {
      ["out-qty", "out-party", "out-place", "out-doc", "out-docdate", "out-remarks"].forEach(function (id) { setVal(id, ""); });
      return load().then(function () {
        flash("Booked out on " + lines.length + " line" + (lines.length > 1 ? "s" : "") + ": " +
          lines.map(function (l) { return l.qty; }).join(" + ") + ".", "ok");
      });
    }).catch(fail);
  }

  /* ---------- register ---------- */

  function drawRegister() {
    var params = { product: byId("reg-product").value, from: val("reg-from"), to: val("reg-to") };
    byId("reg-csv").href = "api/register.csv" + query(params);
    var body = byId("reg-body");
    if (!params.product) { clear(body); body.appendChild(el("p", "empty", "Add a product first.")); return; }
    api("GET", "api/register" + query(params)).then(function (r) {
      clear(body);
      var pg = r.page, p = pg.product;
      sheetHead(body, (p.kind === "seed" ? "Seed" : "Fertilizer") + " stock register — " + title(p),
        "Unit: " + p.unit + (p.class ? " · Class: " + p.class : "") + " · Period: " + (pg.from || "start") + " to " + (pg.to || "date"));
      var rows = [];
      var open = el("tr", "total");
      open.appendChild(el("td", "", "Opening balance"));
      for (var i = 0; i < 8; i++) open.appendChild(td(""));
      open.appendChild(num(pg.opening));
      for (var j = 0; j < 7; j++) open.appendChild(td(""));
      rows.push(open);
      pg.rows.forEach(function (row) {
        var tr = el("tr");
        tr.appendChild(td(row.date, "mono"));
        tr.appendChild(td(row.typeLabel));
        var lot = td(row.lotNo);
        if (row.expiry) lot.appendChild(el("span", "sub2", "to " + row.expiry));
        tr.appendChild(lot);
        tr.appendChild(td(row.source));
        var party = td(row.party);
        if (row.place) party.appendChild(el("span", "sub2", row.place));
        tr.appendChild(party);
        var doc = td(row.docNo);
        if (row.docDate) doc.appendChild(el("span", "sub2", row.docDate));
        tr.appendChild(doc);
        tr.appendChild(num(row.in !== "0" ? row.in : ""));
        tr.appendChild(num(row.total));
        tr.appendChild(num(row.out !== "0" ? row.out : ""));
        tr.appendChild(num(row.closing));
        tr.appendChild(num(row.lotClosing));
        tr.appendChild(num(row.rate !== "0.00" ? row.rate : ""));
        tr.appendChild(num(row.amount !== "0.00" ? row.amount : ""));
        tr.appendChild(td(row.remarks));
        tr.appendChild(td(""));
        tr.appendChild(td(""));
        var acts = td("", "acts");
        acts.appendChild(button("Remove", "danger", function () {
          if (!window.confirm("Remove this line from the book? Only do this to correct a wrong entry.")) return;
          api("DELETE", "api/txn" + query({ id: row.txnId })).then(load).then(function () { flash("Line removed.", "ok"); }).catch(fail);
        }));
        tr.appendChild(acts);
        rows.push(tr);
      });
      var close = el("tr", "total");
      close.appendChild(el("td", "", "Closing balance"));
      for (var k = 0; k < 5; k++) close.appendChild(td(""));
      close.appendChild(num(pg.received));
      close.appendChild(td(""));
      close.appendChild(num(pg.issued));
      close.appendChild(num(pg.closing));
      for (var m = 0; m < 7; m++) close.appendChild(td(""));
      rows.push(close);
      var wrap = el("div", "tablewrap"), t = el("table", "breakdown board register");
      table(t, ["Date", "Particulars", "Lot / batch", "Source certificate", "Received from / sold to", "Invoice / memo",
        { label: "Received", num: true }, { label: "Total", num: true }, { label: "Issued", num: true }, { label: "Closing", num: true },
        { label: "Lot bal.", num: true }, { label: "Rate ₹", num: true }, { label: "Amount ₹", num: true }, "Remarks", "Signature", "Inspector", ""], rows);
      wrap.appendChild(t);
      body.appendChild(wrap);
      if (!pg.rows.length) body.appendChild(el("p", "empty", "No entries in this period."));
    }).catch(fail);
  }

  /* ---------- board ---------- */

  function drawBoard() {
    api("GET", "api/stock" + query({ asOf: val("board-asof"), kind: byId("board-kind").value })).then(function (r) {
      var body = byId("board-body");
      clear(body);
      sheetHead(body, "Stock position and prices as on " + r.asOf);
      var rows = [];
      r.products.forEach(function (ps) {
        var tr = el("tr");
        tr.appendChild(td(ps.product.kind === "seed" ? "Seed" : "Fertilizer"));
        var name = td(title(ps.product));
        if (ps.product.class) name.appendChild(el("span", "sub2", ps.product.class));
        tr.appendChild(name);
        tr.appendChild(td(ps.product.unit));
        tr.appendChild(num(ps.saleable));
        tr.appendChild(num(ps.product.rate !== "0.00" ? ps.product.rate : "—"));
        tr.appendChild(num(ps.expired !== "0" ? ps.expired : ""));
        var lots = td(ps.lots.map(function (l) { return l.lot.lotNo + ": " + l.qty + (l.lot.expiry ? " (to " + l.lot.expiry + ")" : ""); }).join("; "));
        tr.appendChild(lots);
        if (ps.expired !== "0") tr.className = "gone";
        rows.push(tr);
      });
      var wrap = el("div", "tablewrap"), t = el("table", "breakdown board");
      table(t, ["Register", "Product", "Unit", { label: "In stock for sale", num: true }, { label: "Rate ₹", num: true },
        { label: "Expired, not for sale", num: true }, "Lots on hand"], rows);
      wrap.appendChild(t);
      body.appendChild(wrap);
      if (!r.products.length) body.appendChild(el("p", "empty", "No products yet."));
    }).catch(fail);
  }

  /* ---------- abstract ---------- */

  function drawAbstract() {
    api("GET", "api/abstract" + query({ month: val("abs-month"), kind: byId("abs-kind").value })).then(function (r) {
      var body = byId("abs-body");
      clear(body);
      sheetHead(body, "Monthly stock abstract — " + r.month);
      var rows = r.lines.map(function (a) {
        var tr = el("tr");
        tr.appendChild(td(title(a.product)));
        tr.appendChild(td(a.product.unit));
        [a.opening, a.received, a.otherIn, a.sold, a.otherOut, a.closing, a.saleAmount].forEach(function (v) { tr.appendChild(num(v)); });
        return tr;
      });
      var wrap = el("div", "tablewrap"), t = el("table", "breakdown board");
      table(t, ["Product", "Unit", { label: "Opening", num: true }, { label: "Received", num: true }, { label: "Returns / excess in", num: true },
        { label: "Sold", num: true }, { label: "Other out", num: true }, { label: "Closing", num: true }, { label: "Sales ₹", num: true }], rows);
      wrap.appendChild(t);
      body.appendChild(wrap);
    }).catch(fail);
  }

  /* ---------- verification ---------- */

  function drawVerify() {
    var body = byId("ver-body");
    clear(body);
    clear(byId("ver-result"));
    var lots = state.lots.filter(function (l) { return state.balances[l.id] && state.balances[l.id] !== "0"; });
    if (!lots.length) { body.appendChild(el("p", "empty", "No stock on hand to count.")); return; }
    var rows = lots.map(function (l) {
      var p = product(l.productId), tr = el("tr");
      tr.appendChild(td(title(p)));
      tr.appendChild(td(l.lotNo));
      tr.appendChild(td(p.unit));
      var cell = el("td", "num"), input = el("input");
      input.type = "text";
      input.inputMode = "decimal";
      input.setAttribute("data-lot", l.id);
      input.setAttribute("aria-label", "Counted quantity of lot " + l.lotNo);
      cell.appendChild(input);
      tr.appendChild(cell);
      return tr;
    });
    var wrap = el("div", "tablewrap"), t = el("table", "breakdown board");
    table(t, ["Product", "Lot", "Unit", { label: "Counted", num: true }], rows);
    wrap.appendChild(t);
    body.appendChild(wrap);
  }

  function counts() {
    var out = [];
    document.querySelectorAll("#ver-body input[data-lot]").forEach(function (i) {
      if (i.value.trim() !== "") out.push({ lotId: i.getAttribute("data-lot"), counted: i.value.trim() });
    });
    return out;
  }

  function compare() {
    api("POST", "api/variance", { asOf: val("ver-asof"), counts: counts(), remarks: val("ver-remarks") }).then(function (lines) {
      var box = byId("ver-result");
      clear(box);
      if (!lines.length) { box.appendChild(el("p", "empty", "Type at least one count.")); return; }
      var rows = lines.map(function (v) {
        var tr = el("tr");
        tr.appendChild(td(v.product));
        tr.appendChild(td(v.lotNo));
        tr.appendChild(num(v.book));
        tr.appendChild(num(v.counted));
        var d = num(v.diff === "0" ? "matches" : (v.diff.charAt(0) === "-" ? "short " + v.diff.slice(1) : "excess " + v.diff));
        if (v.diff !== "0") tr.className = "gone";
        tr.appendChild(d);
        return tr;
      });
      var wrap = el("div", "tablewrap"), t = el("table", "breakdown board");
      table(t, ["Product", "Lot", { label: "Book", num: true }, { label: "Counted", num: true }, { label: "Difference", num: true }], rows);
      wrap.appendChild(t);
      box.appendChild(wrap);
    }).catch(fail);
  }

  function applyVariance() {
    if (!window.confirm("Book every difference as an excess or shortage on " + val("ver-asof") + "?")) return;
    api("POST", "api/variance/apply", { asOf: val("ver-asof"), counts: counts(), remarks: val("ver-remarks") }).then(function (written) {
      return load().then(function () { flash((written ? written.length : 0) + " adjustment line(s) booked.", "ok"); });
    }).catch(fail);
  }

  /* ---------- masters ---------- */

  function drawMasters() {
    var prodRows = state.products.map(function (p) {
      var tr = el("tr");
      tr.appendChild(td(p.kind === "seed" ? "Seed" : "Fertilizer"));
      tr.appendChild(td(title(p)));
      tr.appendChild(td(p.class));
      tr.appendChild(td(p.unit));
      tr.appendChild(num(p.rate));
      var acts = td("", "acts");
      acts.appendChild(button("Edit", "", function () {
        setVal("pr-id", p.id); setVal("pr-kind", p.kind); setVal("pr-name", p.name); setVal("pr-grade", p.grade);
        setVal("pr-maker", p.maker); setVal("pr-class", p.class); setVal("pr-unit", p.unit); setVal("pr-rate", p.rate);
        byId("pr-name").focus();
      }));
      acts.appendChild(button("Delete", "danger", function () {
        api("DELETE", "api/product" + query({ id: p.id })).then(load).catch(fail);
      }));
      tr.appendChild(acts);
      return tr;
    });
    table(byId("prod-table"), ["Register", "Product", "Class", "Unit", { label: "Rate ₹", num: true }, ""], prodRows);

    drawSourceProducts([]);
    var srcRows = state.sources.map(function (s) {
      var tr = el("tr");
      tr.appendChild(td(s.kind === "seed" ? "Principal cert." : "O-form"));
      tr.appendChild(td(sourceLabel(s)));
      tr.appendChild(td((s.validFrom || "—") + " to " + (s.validTo || "no end date")));
      tr.appendChild(td(s.productIds.map(function (id) { var p = product(id); return p ? title(p) : ""; }).join("; ") || "not recorded"));
      tr.appendChild(td(s.endorsed ? "yes" : "no"));
      var acts = td("", "acts");
      acts.appendChild(button("Edit", "", function () {
        setVal("sr-id", s.id); setVal("sr-kind", s.kind); setVal("sr-principal", s.principal); setVal("sr-cert", s.certNo);
        setVal("sr-from", s.validFrom); setVal("sr-to", s.validTo); setVal("sr-notes", s.notes);
        byId("sr-endorsed").checked = s.endorsed;
        drawSourceProducts(s.productIds);
        byId("sr-principal").focus();
      }));
      acts.appendChild(button("Delete", "danger", function () {
        api("DELETE", "api/source" + query({ id: s.id })).then(load).catch(fail);
      }));
      tr.appendChild(acts);
      return tr;
    });
    table(byId("src-table"), ["Type", "Principal — certificate", "Validity", "Products named", "On licence", ""], srcRows);

    var lotRows = state.lots.map(function (l) {
      var p = product(l.productId), s = source(l.sourceId), tr = el("tr");
      tr.appendChild(td(p ? title(p) : ""));
      tr.appendChild(td(l.lotNo));
      tr.appendChild(td(s ? sourceLabel(s) : "not recorded"));
      tr.appendChild(td(l.expiry || "none printed"));
      tr.appendChild(num(state.balances[l.id] || "0"));
      var acts = td("", "acts");
      acts.appendChild(button("Edit", "", function () { editLot(l); }));
      tr.appendChild(acts);
      return tr;
    });
    table(byId("lot-table"), ["Product", "Lot", "Bought under", "Valid up to", { label: "On hand", num: true }, ""], lotRows);
  }

  function drawSourceProducts(selected) {
    var box = byId("sr-products"), kind = byId("sr-kind").value;
    clear(box);
    state.products.filter(function (p) { return p.kind === kind; }).forEach(function (p) {
      var label = el("label"), input = el("input");
      input.type = "checkbox";
      input.value = p.id;
      input.checked = selected.indexOf(p.id) >= 0;
      label.appendChild(input);
      label.appendChild(document.createTextNode(" " + title(p)));
      box.appendChild(label);
    });
    if (!box.children.length) box.appendChild(el("p", "empty", "No " + kind + " products yet."));
  }

  function editLot(l) {
    var p = product(l.productId);
    byId("lot-form").hidden = false;
    setVal("lt-id", l.id); setVal("lt-product", l.productId); setVal("lt-lotno", l.lotNo); setVal("lt-mfg", l.mfgDate);
    setVal("lt-test", l.testDate); setVal("lt-expiry", l.expiry); setVal("lt-notes", l.notes);
    fillSelect(byId("lt-source"), [{ value: "", label: "Not recorded" }].concat(state.sources
      .filter(function (s) { return p && s.kind === p.kind; })
      .map(function (s) { return { value: s.id, label: sourceLabel(s) }; })));
    byId("lt-source").value = l.sourceId || "";
    byId("lt-lotno").focus();
  }

  function drawDealer() {
    var b = state.business;
    setVal("bz-name", b.name); setVal("bz-address", b.address); setVal("bz-fno", b.fertLicenceNo);
    setVal("bz-fto", b.fertLicenceValidTo); setVal("bz-sno", b.seedLicenceNo); setVal("bz-sto", b.seedLicenceValidTo);
    setVal("st-expiry", state.settings.expiryWarnDays); setVal("st-cert", state.settings.certWarnDays);
  }

  function saved(msg) { return function () { return load().then(function () { flash(msg, "ok"); }); }; }

  /* ---------- wiring ---------- */

  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () { show(b.getAttribute("data-tab")); });
  });
  document.querySelectorAll("[data-dir]").forEach(function (b) {
    b.addEventListener("click", function () { setDir(b.getAttribute("data-dir")); });
  });
  document.querySelectorAll("[data-print]").forEach(function (b) {
    b.addEventListener("click", function () { window.print(); });
  });

  byId("in-product").addEventListener("change", drawInLots);
  byId("in-lot").addEventListener("change", function () { byId("in-newlot").hidden = byId("in-lot").value !== ""; });
  byId("out-product").addEventListener("change", function () { setVal("out-rate", ""); drawOutLots(); });
  byId("out-type").addEventListener("change", function () { setVal("out-rate", ""); drawOutLots(); });
  byId("in-form").addEventListener("submit", submitIn);
  byId("out-form").addEventListener("submit", submitOut);
  byId("out-check").addEventListener("click", previewOut);

  byId("inspect-asof").addEventListener("change", drawInspect);
  ["reg-product", "reg-from", "reg-to"].forEach(function (id) { byId(id).addEventListener("change", drawRegister); });
  ["board-asof", "board-kind"].forEach(function (id) { byId(id).addEventListener("change", drawBoard); });
  ["abs-month", "abs-kind"].forEach(function (id) { byId(id).addEventListener("change", drawAbstract); });
  byId("ver-compare").addEventListener("click", compare);
  byId("ver-apply").addEventListener("click", applyVariance);

  byId("prod-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("PUT", "api/product", {
      id: val("pr-id"), kind: byId("pr-kind").value, name: val("pr-name"), grade: val("pr-grade"),
      maker: val("pr-maker"), class: val("pr-class"), unit: val("pr-unit"), rate: val("pr-rate")
    }).then(function () { byId("prod-form").reset(); setVal("pr-id", ""); }).then(saved("Product saved.")).catch(fail);
  });
  byId("pr-clear").addEventListener("click", function () { byId("prod-form").reset(); setVal("pr-id", ""); });

  byId("sr-kind").addEventListener("change", function () { drawSourceProducts([]); });
  byId("src-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var ids = [];
    byId("sr-products").querySelectorAll("input:checked").forEach(function (i) { ids.push(i.value); });
    api("PUT", "api/source", {
      id: val("sr-id"), kind: byId("sr-kind").value, principal: val("sr-principal"), certNo: val("sr-cert"),
      validFrom: val("sr-from"), validTo: val("sr-to"), productIds: ids, endorsed: byId("sr-endorsed").checked, notes: val("sr-notes")
    }).then(function () { byId("src-form").reset(); setVal("sr-id", ""); }).then(saved("Certificate saved.")).catch(fail);
  });
  byId("sr-clear").addEventListener("click", function () { byId("src-form").reset(); setVal("sr-id", ""); drawSourceProducts([]); });

  byId("lot-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("PUT", "api/lot", {
      id: val("lt-id"), productId: val("lt-product"), lotNo: val("lt-lotno"), sourceId: byId("lt-source").value,
      mfgDate: val("lt-mfg"), testDate: val("lt-test"), expiry: val("lt-expiry"), notes: val("lt-notes")
    }).then(function () { byId("lot-form").hidden = true; }).then(saved("Lot saved.")).catch(fail);
  });
  byId("lt-cancel").addEventListener("click", function () { byId("lot-form").hidden = true; });

  byId("biz-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("PUT", "api/business", {
      name: val("bz-name"), address: val("bz-address"), fertLicenceNo: val("bz-fno"),
      fertLicenceValidTo: val("bz-fto"), seedLicenceNo: val("bz-sno"), seedLicenceValidTo: val("bz-sto")
    }).then(saved("Dealer details saved.")).catch(fail);
  });
  byId("set-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("PUT", "api/settings", { expiryWarnDays: Number(val("st-expiry")), certWarnDays: Number(val("st-cert")) })
      .then(saved("Warning windows saved.")).catch(fail);
  });

  load().catch(fail);
})();
