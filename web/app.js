// paytriage support workspace. Plain JS, no dependencies.
// All server text is inserted with textContent, never innerHTML, so model output cannot inject markup.
"use strict";

const $ = (sel, root = document) => root.querySelector(sel);
const el = (tag, text, cls) => {
  const e = document.createElement(tag);
  if (text !== undefined && text !== null) e.textContent = text;
  if (cls) e.className = cls;
  return e;
};

async function api(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: body ? { "Content-Type": "application/json" } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  if (res.status === 204) return null;
  const type = res.headers.get("Content-Type") || "";
  const data = type.includes("json") ? await res.json() : await res.text();
  if (!res.ok) throw new Error((data && data.error) || `HTTP ${res.status}`);
  return data;
}

// ---------- tabs ----------
document.querySelectorAll("nav button").forEach((b) =>
  b.addEventListener("click", () => {
    document.querySelectorAll("nav button").forEach((x) => x.classList.toggle("active", x === b));
    document.querySelectorAll(".tab").forEach((t) => t.classList.toggle("active", t.id === "tab-" + b.dataset.tab));
    if (b.dataset.tab === "gaps") loadGaps();
    if (b.dataset.tab === "quality") loadQuality();
  })
);

// ---------- shared rendering ----------

// Render text with [n] markers as clickable superscripts that open the matching source.
function renderCited(container, text, sourcesList) {
  container.replaceChildren();
  const re = /\[(\d+)\]/g;
  let last = 0, m;
  while ((m = re.exec(text)) !== null) {
    container.append(document.createTextNode(text.slice(last, m.index)));
    const n = Number(m[1]);
    const sup = el("span", `[${n}]`, "cite");
    sup.title = "Show source " + n;
    sup.addEventListener("click", () => openSource(sourcesList, n));
    container.append(sup);
    last = re.lastIndex;
  }
  container.append(document.createTextNode(text.slice(last)));
}

function renderSources(list, sources, cited) {
  list.replaceChildren();
  const citedSet = new Set(cited || []);
  for (const s of sources || []) {
    const li = el("li");
    li.value = s.n;
    li.dataset.n = s.n;
    const head = el("button", `${s.heading}`, "link");
    head.type = "button";
    head.addEventListener("click", () => li.classList.toggle("open"));
    li.append(head, el("span", ` — ${s.document_id}${citedSet.has(s.n) ? " · cited" : ""}`, "muted"));
    if (s.body) li.append(el("div", s.body, "body"));
    list.append(li);
  }
}

function openSource(list, n) {
  const li = list.querySelector(`li[data-n="${n}"]`);
  if (!li) return;
  const details = list.closest("details");
  if (details) details.open = true;
  li.classList.add("open", "flash");
  li.scrollIntoView({ behavior: "smooth", block: "center" });
  setTimeout(() => li.classList.remove("flash"), 1500);
}

function fillList(list, items) {
  list.replaceChildren(...(items || []).map((x) => el("li", x)));
  if (!items || items.length === 0) list.replaceChildren(el("li", "—", "muted"));
}

async function busy(button, status, label, fn) {
  button.disabled = true;
  status.className = "status";
  status.textContent = label;
  const t0 = Date.now();
  const tick = setInterval(() => (status.textContent = `${label} ${Math.round((Date.now() - t0) / 1000)} s`), 1000);
  try {
    await fn();
    status.textContent = `done in ${Math.round((Date.now() - t0) / 1000)} s`;
  } catch (e) {
    status.className = "status err";
    status.textContent = e.message;
  } finally {
    clearInterval(tick);
    button.disabled = false;
  }
}

// Feedback widget: 👍 / 👎 + optional reason, and a link to export the answer as a golden-set case.
function renderFeedback(target, answerId) {
  const box = document.querySelector(`.feedback[data-target="${target}"]`);
  box.replaceChildren();
  if (!answerId) {
    box.append(el("span", "Not stored (database unavailable) — rating disabled.", "muted"));
    return;
  }
  const reason = el("input");
  reason.placeholder = "What was wrong or missing? (optional)";
  reason.maxLength = 1000;
  const status = el("span", "", "status");
  const send = (helpful) => async () => {
    try {
      await api("POST", "/v1/feedback", { answer_id: answerId, helpful, reason: reason.value });
      status.className = "status ok";
      status.textContent = helpful ? "Thanks — marked helpful." : "Thanks — added to knowledge gaps.";
    } catch (e) {
      status.className = "status err";
      status.textContent = e.message;
    }
  };
  const up = el("button", "Helpful", "ghost");
  const down = el("button", "Not helpful", "ghost");
  up.type = down.type = "button";
  up.addEventListener("click", send(true));
  down.addEventListener("click", send(false));
  const golden = el("a", "Export as eval case");
  golden.href = `/v1/answers/${encodeURIComponent(answerId)}/golden`;
  golden.className = "muted";
  box.append(up, down, reason, status, golden);
}

async function copy(text, status) {
  try {
    await navigator.clipboard.writeText(text);
    if (status) { status.className = "status ok"; status.textContent = "Copied."; }
  } catch {
    if (status) { status.className = "status err"; status.textContent = "Copy failed — select and copy by hand."; }
  }
}

// ---------- Ticket ----------
document.querySelectorAll("[data-example]").forEach((b) =>
  b.addEventListener("click", () => ($("#ticket").value = b.dataset.example))
);

$("#ticket-form").addEventListener("submit", (ev) => {
  ev.preventDefault();
  const button = ev.submitter || $("#ticket-form button[type=submit]");
  busy(button, $("#ticket-status"), "Diagnosing with the local model…", async () => {
    const d = await api("POST", "/v1/diagnose", { ticket: $("#ticket").value });
    $("#ticket-result").classList.remove("hidden");
    $("#t-root").textContent = d.root_cause || "—";
    const tbody = $("#t-timeline tbody");
    tbody.replaceChildren(
      ...(d.timeline || []).map((e) => {
        const tr = el("tr");
        tr.append(el("td", e.at.replace("T", " ").replace(/\.\d+Z$|Z$/, ""), "mono"), el("td", e.payment_id, "mono"), el("td", e.type), el("td", e.detail || "", "mono"));
        return tr;
      })
    );
    if (!d.timeline || d.timeline.length === 0) tbody.replaceChildren(el("tr", null)), tbody.firstChild.append(el("td", "No payment id in the ticket — merchant-level diagnosis.", "muted"));
    fillList($("#t-evidence"), d.evidence);
    fillList($("#t-actions"), d.actions);
    renderSources($("#t-sources"), d.sources, d.cited);
    renderCited($("#t-text"), d.text, $("#t-sources"));
    $("#t-steps").replaceChildren(...(d.steps || []).map((s) => el("li", `${s.auto ? "[auto] " : ""}${s.tool} ${s.args}${s.error ? " — error: " + s.error : ""}`)));
    $("#t-playbooks").textContent = d.playbooks && d.playbooks.length ? "Playbooks applied: " + d.playbooks.join(", ") : "No playbook matched.";
    $("#t-reply").value = d.merchant_reply || "";
    renderFeedback("ticket", d.id);
  });
});
$("#t-copy").addEventListener("click", () => copy($("#t-reply").value, $("#t-copy-status")));

// ---------- Ask ----------
$("#ask-form").addEventListener("submit", (ev) => {
  ev.preventDefault();
  const button = ev.submitter || $("#ask-form button[type=submit]");
  busy(button, $("#ask-status"), "Answering…", async () => {
    $("#ask-result").classList.remove("hidden");
    $("#a-sources").replaceChildren();
    $("#a-text").textContent = "";
    const a = await askStream($("#question").value, (partial) => ($("#a-text").textContent = partial));
    renderSources($("#a-sources"), a.sources, a.cited);
    renderCited($("#a-text"), a.text, $("#a-sources"));
    renderFeedback("ask", a.id);
  });
});

// askStream reads the server-sent events of /v1/ask/stream: "partial" updates, then "final" or "error".
async function askStream(question, onPartial) {
  const res = await fetch("/v1/ask/stream", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ question }),
  });
  if (!res.ok || !res.body) {
    const data = await res.json().catch(() => ({}));
    throw new Error(data.error || `HTTP ${res.status}`);
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buf = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += decoder.decode(value, { stream: true });
    let cut;
    while ((cut = buf.indexOf("\n\n")) >= 0) {
      const block = buf.slice(0, cut);
      buf = buf.slice(cut + 2);
      const name = (block.match(/^event: (.+)$/m) || [])[1];
      const data = JSON.parse((block.match(/^data: (.*)$/m) || [, "{}"])[1]);
      if (name === "partial") onPartial(data.text);
      else if (name === "final") return data;
      else if (name === "error") throw new Error(data.error);
    }
  }
  throw new Error("stream ended without an answer");
}

// ---------- Incident ----------
$("#incident-form").addEventListener("submit", (ev) => {
  ev.preventDefault();
  const button = ev.submitter || $("#incident-form button[type=submit]");
  busy(button, $("#incident-status"), "Drafting…", async () => {
    const r = await api("POST", "/v1/incidents/updates/draft", { facts: $("#facts").value, severity: $("#severity").value });
    $("#incident-result").classList.remove("hidden");
    $("#i-sev").textContent = r.severity;
    $("#i-update").value = r.status_update;
    $("#i-handover").value = r.handover_note;
    $("#i-next").textContent = r.next_update_minutes ? `Next update due in ${r.next_update_minutes} min.` : "SEV3: message the merchant directly, no status page.";
    fillList($("#i-similar"), (r.similar || []).map((s) => `${s.heading} — ${s.document_id}`));
    renderFeedback("incident", r.id);
  });
});
$("#i-copy").addEventListener("click", () => copy($("#i-update").value));

// ---------- Gaps & quality ----------
async function loadGaps() {
  const tbody = $("#gaps tbody");
  try {
    const groups = await api("GET", "/v1/gaps?days=30");
    tbody.replaceChildren(
      ...groups.map((g) => {
        const tr = el("tr");
        const qs = el("td");
        qs.append(...(g.questions || []).map((q) => el("div", q)));
        tr.append(el("td", g.topic), el("td", String(g.count)), qs);
        return tr;
      })
    );
    $("#gaps-empty").textContent = groups.length ? "" : "No gaps yet: nothing unanswered or rated unhelpful in the last 30 days.";
  } catch (e) {
    $("#gaps-empty").textContent = e.message;
  }
}

async function loadQuality() {
  const tbody = $("#quality tbody");
  const pct = (x) => `${Math.round(x * 100)} %`;
  try {
    const days = await api("GET", "/v1/quality?days=30");
    tbody.replaceChildren(
      ...days.map((d) => {
        const tr = el("tr");
        tr.append(el("td", d.day, "mono"), el("td", String(d.answers)), el("td", String(d.rated)),
          el("td", d.rated ? pct(d.helpful_rate) : "—"), el("td", pct(d.dont_know_rate)), el("td", `${(d.p95_latency_ms / 1000).toFixed(1)} s`));
        return tr;
      })
    );
    $("#quality-empty").textContent = days.length ? "" : "No answers in the last 30 days.";
  } catch (e) {
    $("#quality-empty").textContent = e.message;
  }
}
