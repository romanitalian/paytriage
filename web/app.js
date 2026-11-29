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
    if (b.dataset.tab === "chat") loadSessions();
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

// Feedback widget: helpful / not helpful + optional reason, and a link to export the answer as a golden-set case.
function renderFeedback(box, answerId) {
  box.replaceChildren();
  if (!answerId) {
    box.append(el("span", "Not stored (database unavailable), so it cannot be rated.", "muted"));
    return;
  }
  const reason = el("input");
  reason.placeholder = "What was wrong or missing? (optional)";
  reason.setAttribute("aria-label", "What was wrong or missing");
  reason.maxLength = 1000;
  const status = el("span", "", "status");
  const send = (helpful) => async () => {
    try {
      await api("POST", "/v1/feedback", { answer_id: answerId, helpful, reason: reason.value });
      status.className = "status ok";
      status.textContent = helpful ? "Thanks, marked helpful." : "Thanks, added to knowledge gaps.";
    } catch (e) {
      status.className = "status err";
      status.textContent = e.message;
    }
  };
  const up = button("Helpful", "ghost", send(true));
  const down = button("Not helpful", "ghost", send(false));
  const golden = el("a", "Export the question as an eval case", "muted");
  golden.href = `/v1/answers/${encodeURIComponent(answerId)}/golden`;
  box.append(up, down, reason, status, golden);
}

function button(text, cls, onClick) {
  const b = el("button", text, cls);
  b.type = "button";
  if (onClick) b.addEventListener("click", onClick);
  return b;
}

async function copy(text, status) {
  try {
    await navigator.clipboard.writeText(text);
    if (status) { status.className = "status ok"; status.textContent = "Copied."; }
  } catch {
    if (status) { status.className = "status err"; status.textContent = "Copy failed — select and copy by hand."; }
  }
}

// ---------- Chat ----------
const chat = { id: null, turn: null }; // turn: { id, text, controller, live, partial, steps, start } while a reply runs

const path = (id, rest = "") => `/v1/sessions/${encodeURIComponent(id)}${rest}`;

async function loadSessions() {
  try {
    const list = await api("GET", "/v1/sessions");
    $("#c-list").replaceChildren(
      ...list.map((s) => {
        const li = el("li");
        const b = button(s.title || "Untitled", "session" + (s.id === chat.id ? " active" : ""), () => openSession(s.id));
        b.append(el("span", new Date(s.updated_at).toLocaleString([], { dateStyle: "medium", timeStyle: "short" }), "muted"));
        if (s.id === chat.id) b.setAttribute("aria-current", "true");
        li.append(b);
        return li;
      })
    );
    $("#c-empty").classList.toggle("hidden", list.length > 0);
  } catch (e) {
    $("#c-empty").textContent = e.message;
    $("#c-empty").classList.remove("hidden");
  }
}

function showHead(title) {
  $("#c-head").classList.toggle("hidden", !chat.id);
  $("#c-title").textContent = title || "";
  $("#c-title").classList.remove("hidden");
  $("#c-rename").classList.add("hidden");
  const tools = $("#c-tools");
  tools.replaceChildren(
    button("Rename", "ghost", () => {
      $("#c-name").value = $("#c-title").textContent;
      $("#c-title").classList.add("hidden");
      $("#c-rename").classList.remove("hidden");
      $("#c-name").focus();
    }),
    button("Delete", "ghost", () => {
      tools.replaceChildren(
        el("span", "Delete this conversation for good?", "muted"),
        button("Delete", "danger", deleteSession),
        button("Keep", "ghost", () => showHead($("#c-title").textContent))
      );
    })
  );
}

function composer(followUp) {
  $("#c-label").textContent = followUp ? "Follow-up" : "Merchant's message or a question";
  $("#c-text").placeholder = followUp ? "Was the customer charged? What about the second payment? Write a short reply to the merchant." : "Hi, payment pay_7Hq2 failed for our customer last night, can you tell us why?";
  $("#c-text").rows = followUp ? 2 : 3;
  $("#c-examples").classList.toggle("hidden", followUp);
}

function newSession(text) {
  chat.id = null;
  history.replaceState(null, "", location.pathname);
  showHead("");
  $("#c-log").replaceChildren();
  composer(false);
  setStatus("");
  $("#c-text").value = text || "";
  $("#c-text").focus();
  loadSessions();
}

async function openSession(id) {
  try {
    const s = await api("GET", path(id));
    chat.id = id;
    history.replaceState(null, "", "#" + id);
    showHead(s.title);
    composer(true);
    const running = chat.turn && chat.turn.id === id;
    renderLog(s.messages, running);
    if (running) attachLive();
    if (!chat.turn) setStatus("");
    loadSessions();
  } catch (e) {
    newSession();
    setStatus(e.message, "err");
  }
}

async function deleteSession() {
  try {
    await api("DELETE", path(chat.id));
    newSession();
  } catch (e) {
    showHead($("#c-title").textContent);
    setStatus(e.message, "err");
  }
}

function setStatus(text, cls) {
  $("#c-status").className = "status" + (cls ? " " + cls : "");
  $("#c-status").textContent = text;
}

function renderLog(messages, running) {
  const log = $("#c-log");
  log.replaceChildren();
  messages.forEach((m, i) => {
    if (m.role === "user") {
      log.append(userBubble(m.text));
      const next = messages[i + 1];
      if ((!next || next.role === "user") && !(running && !next)) log.append(note("No reply was stored. Send the message again."));
    } else log.append(replyCard(m, i > 0 ? messages[i - 1].text : ""));
  });
  scrollDown();
}

function userBubble(text) {
  const d = el("div", null, "msg user");
  d.append(el("span", "You", "who"), el("div", text, "answer"));
  return d;
}

const note = (text) => el("p", text, "muted note");

function scrollDown() {
  const last = $("#c-log").lastElementChild;
  if (last) last.scrollIntoView({ block: last.classList.contains("live") ? "nearest" : "start" });
}

const kinds = { diagnosis: "Diagnosis", answer: "Answer", merchant_reply: "Draft for the merchant", out_of_case: "Another case" };

function replyCard(m, question) {
  const p = m.payload || {};
  const card = el("div", null, "msg card reply");
  const who = el("span", kinds[m.kind] || "Answer", "who");
  if (m.status === "stopped") who.append(el("span", "stopped", "badge"));
  if (p.latency_ms) who.append(el("span", ` ${Math.round(p.latency_ms / 1000)} s`, "muted"));
  card.append(who);

  if (m.status === "failed") {
    card.append(note("The answer failed. Send the message again."));
    return card;
  }
  if (p.root_cause) card.append(el("p", p.root_cause, "root"));
  const sources = el("ol", null, "sources");
  renderSources(sources, p.sources, p.cited);

  if (m.kind === "merchant_reply") {
    card.append(draft(m.text));
  } else {
    const text = el("div", null, "answer");
    renderCited(text, m.text || (m.status === "stopped" ? "(stopped before any text)" : ""), sources);
    card.append(text);
  }
  if (p.merchant_reply) card.append(fold("Draft for the merchant", draft(p.merchant_reply)));
  if (p.timeline && p.timeline.length) card.append(fold("Timeline", timelineTable(p.timeline)));
  if (p.sources && p.sources.length) card.append(fold(`Sources (${(p.cited || []).length} cited)`, sources));
  if (p.steps && p.steps.length) {
    const ol = el("ol", null, "mono");
    ol.append(...p.steps.map((s) => el("li", `${s.auto ? "[auto] " : ""}${s.tool} ${s.args}${s.error ? " (error: " + s.error + ")" : ""}`)));
    const box = el("div");
    if (p.playbooks && p.playbooks.length) box.append(note("Playbooks: " + p.playbooks.join(", ")));
    box.append(ol);
    card.append(fold(`Data looked up (${p.steps.length})`, box));
  }
  if (m.kind === "out_of_case" && p.outside && p.outside.length) {
    const row = el("div", null, "row");
    row.append(button("Start a new conversation", "", () => newSession(question)));
    card.append(row);
  }
  if (p.shortened) card.append(note("Older messages are shortened in the assistant's context; the case facts are kept."));
  if (m.correctable) card.append(correctionBox(m));
  if (m.answer_id) {
    const fb = el("div", null, "feedback");
    renderFeedback(fb, m.answer_id);
    card.append(fb);
  }
  return card;
}

// correctionBox shows the specialist's correction of a reply, or a button to write one.
function correctionBox(m) {
  const box = el("div", null, "correction");
  const base = path(chat.id, `/messages/${m.seq}`);
  const id = chat.id;
  const view = () => {
    box.replaceChildren();
    if (!m.correction) {
      box.append(button("Correct this answer", "ghost", edit));
      return;
    }
    box.append(el("span", "Your correction", "who"), el("div", m.correction, "answer"), note("Used in this conversation only, from the next message on."));
    const row = el("div", null, "row");
    const link = (text, as) => {
      const a = el("a", text);
      a.href = `${base}/export?as=${as}`;
      return a;
    };
    row.append(button("Change", "ghost", edit), button("Remove", "ghost", () => save("")), link("Export the conversation as an eval case", "eval"), link("Export as document draft", "document"));
    box.append(row);
  };
  const edit = () => {
    const area = el("textarea");
    area.rows = 3;
    area.maxLength = 800;
    area.value = m.correction || "";
    area.placeholder = "What is right? For example: the bank confirmed that the card was reported lost.";
    area.setAttribute("aria-label", "Correction");
    const row = el("div", null, "row");
    row.append(button("Save correction", "", () => area.value.trim() && save(area.value.trim())), button("Cancel", "ghost", view), el("span", "", "status"));
    box.replaceChildren(area, row);
    area.focus();
  };
  const save = async (text) => {
    try {
      await api(text ? "PUT" : "DELETE", `${base}/correction`, text ? { text } : undefined);
      // Read it back: the server stores it redacted.
      const s = await api("GET", path(id));
      const fresh = s.messages.find((x) => x.seq === m.seq);
      m.correction = fresh ? fresh.correction : "";
      view();
    } catch (e) {
      const status = box.querySelector(".status") || box.appendChild(el("span", "", "status"));
      status.className = "status err";
      status.textContent = e.message;
    }
  };
  view();
  return box;
}

function fold(title, content) {
  const d = el("details");
  d.append(el("summary", title), content);
  return d;
}

// Only drafts can be copied for the merchant: they are filtered, chat text is not.
function draft(text) {
  const box = el("div");
  const area = el("textarea");
  area.rows = Math.min(12, 2 + Math.ceil(text.length / 70));
  area.value = text;
  area.setAttribute("aria-label", "Draft for the merchant");
  const status = el("span", "", "status");
  const row = el("div", null, "row");
  row.append(button("Copy draft", "ghost", () => copy(area.value, status)), status, el("span", "No internal names, card masked. Check it before sending.", "muted"));
  box.append(area, row);
  return box;
}

function timelineTable(entries) {
  const t = el("table"), head = el("tr"), body = el("tbody"), th = el("thead");
  for (const h of ["Time (UTC)", "Payment", "Event", "Detail"]) head.append(el("th", h));
  th.append(head);
  for (const e of entries) {
    const tr = el("tr");
    tr.append(el("td", e.at.replace("T", " ").replace(/\.\d+Z$|Z$/, ""), "mono"), el("td", e.payment_id, "mono"), el("td", e.type), el("td", e.detail || "", "mono"));
    body.append(tr);
  }
  t.append(th, body);
  return t;
}

// attachLive shows the running reply at the end of the log.
function attachLive() {
  const t = chat.turn;
  t.live = el("div", null, "msg card reply live");
  t.stepEl = el("p", t.steps.length ? "Looked up: " + t.steps.join(", ") : "", "muted note");
  t.textEl = el("div", t.partial || "", "answer");
  t.live.setAttribute("aria-busy", "true");
  t.live.append(el("span", "Answering…", "who"), t.stepEl, t.textEl);
  $("#c-log").append(t.live);
  scrollDown();
}

const shown = (t) => chat.turn === t && chat.id === t.id;

$("#c-form").addEventListener("submit", async (ev) => {
  ev.preventDefault();
  const text = $("#c-text").value.trim();
  if (!text || chat.turn) return;
  const t = { id: chat.id, controller: new AbortController(), partial: "", steps: [], start: Date.now() };
  chat.turn = t;
  $("#c-send").disabled = true;
  $("#c-stop").classList.remove("hidden");
  const tick = setInterval(() => setStatus(`Answering with the local model… ${Math.round((Date.now() - t.start) / 1000)} s`), 1000);
  setStatus("Answering with the local model…");
  let failed = "";
  try {
    if (!t.id) t.id = chat.id = (await api("POST", "/v1/sessions")).id;
    $("#c-text").value = "";
    $("#c-examples").classList.add("hidden");
    $("#c-log").append(userBubble(text));
    attachLive();
    await sendMessage(t, text);
  } catch (e) {
    if (e.name !== "AbortError") failed = e.message;
    if (!t.accepted && !$("#c-text").value) $("#c-text").value = text;
  } finally {
    clearInterval(tick);
    chat.turn = null;
    $("#c-send").disabled = false;
    $("#c-stop").classList.add("hidden");
    // The server stores a stopped reply a moment after the connection closes.
    if (t.controller.signal.aborted) await new Promise((r) => setTimeout(r, 400));
    if (chat.id === t.id && t.id && t.accepted) await openSession(t.id);
    else if (chat.id === t.id && t.live) t.live.remove();
    setStatus(failed || (t.controller.signal.aborted ? "Stopped." : `Done in ${Math.round((Date.now() - t.start) / 1000)} s`), failed ? "err" : "");
    $("#c-text").focus();
  }
});

$("#c-stop").addEventListener("click", () => chat.turn && chat.turn.controller.abort());

$("#c-text").addEventListener("keydown", (ev) => {
  if (ev.key === "Enter" && !ev.shiftKey && !ev.isComposing) {
    ev.preventDefault();
    $("#c-form").requestSubmit();
  }
});

$("#c-new").addEventListener("click", () => newSession());

$("#c-rename").addEventListener("submit", async (ev) => {
  ev.preventDefault();
  try {
    await api("PATCH", path(chat.id), { title: $("#c-name").value.trim() });
    showHead($("#c-name").value.trim());
    loadSessions();
  } catch (e) {
    setStatus(e.message, "err");
  }
});

document.querySelectorAll("[data-example]").forEach((b) =>
  b.addEventListener("click", () => {
    $("#c-text").value = b.dataset.example;
    $("#c-text").focus();
  })
);

// sendMessage reads the server-sent events of one turn.
async function sendMessage(t, text) {
  const res = await fetch(path(t.id, "/messages"), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ text }),
    signal: t.controller.signal,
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
      if (name === "accepted") {
        t.accepted = true;
        if (shown(t)) {
          history.replaceState(null, "", "#" + t.id);
          showHead(data.title);
          loadSessions();
        }
      } else if (name === "step") {
        t.steps.push(data.tool);
        if (shown(t)) t.stepEl.textContent = "Looked up: " + t.steps.join(", ");
      } else if (name === "partial") {
        t.partial = data.text;
        if (shown(t)) {
          t.textEl.textContent = data.text;
          scrollDown();
        }
      } else if (name === "final") return;
      else if (name === "error") throw new Error(data.error);
    }
  }
  throw new Error("the connection closed before the answer was complete");
}

if (/^#ses_[a-z0-9]+$/.test(location.hash)) openSession(location.hash.slice(1));
else newSession();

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
    renderFeedback($("#i-feedback"), r.id);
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
