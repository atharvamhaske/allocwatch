package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
)

// writeHTML writes a single-file report. The JSON is placed in a script
// tag and read with textContent, so report strings are never treated as HTML.
func writeHTML(path string, doc Document) error {
	if path == "" {
		return nil
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	// Keep a benchmark name or path from closing the script tag.
	safe := bytes.ReplaceAll(raw, []byte("<"), []byte("\\u003c"))
	page := strings.Replace(htmlPage, "/*REPORT_JSON*/", string(safe), 1)
	return os.WriteFile(path, []byte(page), 0o644)
}

const htmlPage = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>AllocWatch report</title>
<style>
  :root { color-scheme: light; }
  body { margin: 0; background: #FAFAFA; color: #232323; font: 15px/1.6 Inter, system-ui, sans-serif; }
  main { max-width: 800px; margin: 0 auto; border-left: 1px solid #E5E5E5; border-right: 1px solid #E5E5E5; min-height: 100vh; padding: 28px 20px 64px; }
  h1 { font: 500 34px/1.15 ui-monospace, monospace; letter-spacing: -1.3px; margin: 8px 0 12px; }
  .kicker { font-size: 10px; letter-spacing: 0.08em; text-transform: uppercase; color: #646464; }
  .muted { color: #666; }
  .row { display: flex; flex-wrap: wrap; gap: 12px 20px; margin: 16px 0 28px; }
  .card { border-top: 1px solid #E5E5E5; padding-top: 16px; margin-top: 16px; }
  table { width: 100%; border-collapse: collapse; font-size: 13px; }
  th, td { text-align: left; padding: 8px 6px; border-bottom: 1px solid #E5E5E5; vertical-align: top; }
  .fail { color: #C2410C; }
  .bar { height: 8px; background: #E5E5E5; margin-top: 4px; }
  .bar > span { display: block; height: 8px; background: #EA580C; }
  code { font-family: ui-monospace, monospace; font-size: 12px; }
  a { color: #EA580C; }
</style>
</head>
<body>
<main>
  <div class="kicker">AllocWatch report</div>
  <h1 id="verdict">Report</h1>
  <p class="muted" id="meta"></p>
  <div class="row" id="thresholds"></div>
  <section class="card"><h2>Benchmarks</h2><div id="benches"></div></section>
  <section class="card"><h2>Goroutines</h2><div id="leaks"></div></section>
  <section class="card"><h2>Fix hints</h2><ul id="hints"></ul></section>
  <section class="card"><h2>gofunc</h2><div id="gofunc"></div></section>
</main>
<script type="application/json" id="report">/*REPORT_JSON*/</script>
<script>
(function () {
  var raw = document.getElementById("report").textContent;
  var doc;
  try { doc = JSON.parse(raw); } catch (err) {
    document.getElementById("verdict").textContent = "Could not read the report.";
    return;
  }
  if (!doc || doc.schema !== 1 || !Array.isArray(doc.benchmarks)) {
    document.getElementById("verdict").textContent = "This file is not an AllocWatch schema 1 report.";
    return;
  }
  function text(el, value) { el.textContent = value == null ? "" : String(value); }
  function num(v) { return v == null ? "-" : String(v); }
  text(document.getElementById("verdict"), String(doc.verdict || "report"));
  text(document.getElementById("meta"),
    "base " + (doc.meta && doc.meta.baseSha || "-") +
    "  head " + (doc.meta && doc.meta.headSha || "-") +
    "  " + (doc.meta && doc.meta.goVersion || ""));
  var th = doc.thresholds || {};
  text(document.getElementById("thresholds"),
    "allocs " + th.allocsPct + "% and " + th.allocsMin +
    "   B/op " + th.bytesPct + "% and " + th.bytesMin +
    "   goroutine slack " + th.goroutineSlack);

  var benches = document.getElementById("benches");
  var table = document.createElement("table");
  var head = document.createElement("tr");
  ["benchmark", "allocs", "B/op", "ns/op", "verdict"].forEach(function (label) {
    var thEl = document.createElement("th");
    text(thEl, label);
    head.appendChild(thEl);
  });
  table.appendChild(head);
  doc.benchmarks.forEach(function (row) {
    var tr = document.createElement("tr");
    if (row.verdict === "regressed") tr.className = "fail";
    [row.name, num(row.allocs && row.allocs.base) + " -> " + num(row.allocs && row.allocs.head),
     num(row.bytes && row.bytes.base) + " -> " + num(row.bytes && row.bytes.head),
     num(row.ns && row.ns.base) + " -> " + num(row.ns && row.ns.head),
     row.verdict].forEach(function (value) {
      var td = document.createElement("td");
      text(td, value);
      tr.appendChild(td);
    });
    table.appendChild(tr);
    var chart = document.createElement("div");
    chart.className = "muted";
    var max = Math.max(Number(row.allocs && row.allocs.base) || 0, Number(row.allocs && row.allocs.head) || 0, 1);
    var bar = document.createElement("div");
    bar.className = "bar";
    var fill = document.createElement("span");
    fill.style.width = Math.round(100 * (Number(row.allocs && row.allocs.head) || 0) / max) + "%";
    bar.appendChild(fill);
    text(chart, row.name + " allocs/op");
    chart.appendChild(bar);
    benches.appendChild(chart);
  });
  benches.appendChild(table);

  var leaks = document.getElementById("leaks");
  (doc.leaks || []).forEach(function (row) {
    var p = document.createElement("p");
    text(p, row.package + "  " + num(row.baseDelta) + " -> " + num(row.headDelta) + "  " + row.verdict + (row.reason ? "  " + row.reason : ""));
    leaks.appendChild(p);
  });
  (doc.skipped || []).forEach(function (row) {
    var p = document.createElement("p");
    text(p, (row.package || "repository") + ": " + row.reason);
    leaks.appendChild(p);
  });

  var hints = document.getElementById("hints");
  (doc.hints || []).forEach(function (hint) {
    var li = document.createElement("li");
    text(li, hint);
    hints.appendChild(li);
  });

  var gf = document.getElementById("gofunc");
  var note = document.createElement("p");
  text(note, doc.gofunc && doc.gofunc.available ? "gofunc was found on this machine." : "gofunc was not required and was not found.");
  gf.appendChild(note);
  ((doc.gofunc && doc.gofunc.steps) || []).forEach(function (step) {
    var block = document.createElement("div");
    var title = document.createElement("p");
    text(title, step.title);
    var cli = document.createElement("code");
    text(cli, step.cli);
    block.appendChild(title);
    block.appendChild(cli);
    if (step.openUrl) {
      var link = document.createElement("p");
      var a = document.createElement("a");
      a.href = step.openUrl;
      text(a, "Open the gofunc lab");
      link.appendChild(a);
      block.appendChild(link);
    }
    gf.appendChild(block);
  });
})();
</script>
</body>
</html>
`
