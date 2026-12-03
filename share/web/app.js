// The viewer around a shared page, and the list of pages. No framework: one
// file, DOM built with h().
"use strict";

const EMOJI = ["👍", "👎", "❤️", "🎉", "😄", "🤔", "👀", "🙏", "✅", "❌", "🔥", "🚀"];
const app = document.getElementById("app");
const put = (el, ...kids) => el.replaceChildren(...kids.flat().filter((k) => k != null && k !== false));

function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k === "class") el.className = v;
    else if (k in el && k !== "list") el[k] = v;
    else el.setAttribute(k, v);
  }
  el.append(...kids.flat(2).filter((k) => k != null && k !== false));
  return el;
}

async function api(method, path, body) {
  const res = await fetch("/api" + path, {
    method,
    headers: body ? { "Content-Type": "application/json" } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  if (res.status === 204) return null;
  const data = await res.json();
  if (!res.ok) throw Object.assign(new Error(data.error), { status: res.status });
  return data;
}

function toast(text) {
  document.querySelector(".toast")?.remove();
  const t = h("div", { class: "toast", role: "status" }, text);
  document.body.append(t);
  setTimeout(() => t.remove(), 3500);
}
const fail = (e) => toast(e.message);

const handle = (name) => (name.includes("@") ? name : "@" + name);
function avatar(name) {
  let n = 0;
  for (const c of name) n = (n * 31 + c.charCodeAt(0)) % 360;
  const a = h("span", { class: "avatar", title: handle(name) }, name[0] || "?");
  a.style.background = `hsl(${n} 55% 45%)`;
  return a;
}
function ago(iso) {
  const s = (Date.now() - new Date(iso)) / 1000;
  if (s < 60) return "just now";
  if (s < 3600) return Math.floor(s / 60) + "m ago";
  if (s < 86400) return Math.floor(s / 3600) + "h ago";
  return Math.floor(s / 86400) + "d ago";
}
const when = (iso) => h("time", { title: new Date(iso).toLocaleString() }, ago(iso));

// Comment text: plain, with `code`, links and @mentions picked out.
function rich(text) {
  const out = [];
  const re = /(`[^`\n]+`)|(https?:\/\/[^\s)]+)|(@[a-zA-Z0-9_.-]+)/g;
  let last = 0;
  for (let m; (m = re.exec(text));) {
    out.push(text.slice(last, m.index));
    if (m[1]) out.push(h("code", null, m[1].slice(1, -1)));
    else if (m[2]) out.push(h("a", { href: m[2], target: "_blank", rel: "noreferrer" }, m[2]));
    else out.push(h("span", { class: "mention" + (m[3] === "@shelley" ? " agent" : "") }, m[3]));
    last = re.lastIndex;
  }
  out.push(text.slice(last));
  return out;
}

// --- popovers: one at a time ---
let pop = null;
function closePop() { pop?.remove(); pop = null; }
function openPop(el, anchor, place) {
  closePop();
  pop = el;
  document.body.append(el);
  const r = anchor instanceof Element ? anchor.getBoundingClientRect() : anchor;
  const w = el.offsetWidth, ht = el.offsetHeight;
  let left = place === "left" ? r.left : r.right - w;
  let top = r.bottom + 8;
  if (top + ht > innerHeight - 8) top = Math.max(8, r.top - ht - 8);
  el.style.left = Math.max(8, Math.min(left, innerWidth - w - 8)) + "px";
  el.style.top = top + "px";
  el.querySelector("[autofocus]")?.focus();
}
document.addEventListener("mousedown", (e) => { if (pop && !pop.contains(e.target)) closePop(); });
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  if (pop) closePop(); else if (S.pin) setPin(false);
});

// ===================== dashboard =====================

async function dashboard() {
  const [me, list] = await Promise.all([api("GET", "/me"), api("GET", "/artifacts")]);
  document.title = "Shared pages";
  app.replaceChildren(h("div", { class: "dash" },
    h("h1", null, "🐚 Shared pages"),
    h("p", { class: "me" }, "You are ", h("b", null, handle(me.name)), ". ",
      me.name.includes("@")
        ? ["To see the pages of your own account on this machine, run ", h("code", null, "shelley share link"), " in a terminal there and open the link it prints."]
        : "Pages you published, and pages shared with you."),
    list.length === 0 && h("p", { class: "empty" }, "Nothing here yet. Ask Shelley to “share this page”, or press Share on a page it shows you."),
    list.map((a) => h("a", { class: "item", href: `/@${a.owner}/${a.slug}` },
      avatar(a.owner),
      h("div", { class: "main" },
        h("div", { class: "t" }, a.title),
        h("div", { class: "d" }, handle(a.owner), a.description ? " · " + a.description : "")),
      a.status && h("span", { class: "chip working" }, h("span", { class: "dot" }), "Shelley is working"),
      a.open_comments > 0 && h("span", { class: "chip" }, "💬 " + a.open_comments),
      h("span", { class: "chip" }, a.access === "everyone" ? "🌐 Everyone" : a.role === "owner" ? "🔒 Private" : "👥 Shared with you"),
      h("span", { class: "sub" }, ago(a.updated_at)))),
  ));
}

// ===================== viewer =====================

const S = {
  path: "", me: null, art: null, threads: [], viewing: null, shown: null,
  rail: false, pin: false, showResolved: false, focus: null, frameReady: false,
};
let frame, barEl, railEl, overlayEl, stage, composerBox;

async function viewer(owner, slug) {
  S.path = `/a/${owner}/${slug}`;
  try {
    [S.me, S.art, S.threads] = await Promise.all([api("GET", "/me"), api("GET", S.path), api("GET", S.path + "/comments")]);
  } catch (e) {
    app.replaceChildren(h("div", { class: "dash" }, h("h1", null, "🐚 Can't open this page"), h("p", { class: "me" }, e.message), h("a", { href: "/" }, "Your shared pages")));
    return;
  }
  frame = h("iframe", { title: "Shared page", sandbox: "allow-scripts allow-forms allow-popups allow-downloads allow-modals" });
  barEl = h("div", { class: "bar" });
  railEl = h("aside", { class: "rail hidden", "aria-label": "Comments" });
  overlayEl = h("div");
  stage = h("div", { class: "stage" }, frame, railEl);
  composerBox = h("textarea", { rows: 1, placeholder: "Comment on the page… @shelley asks the agent", "aria-label": "Comment on the whole page" });
  composerBox.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); post({ body: composerBox.value }).then(() => { composerBox.value = ""; }); }
  });
  app.replaceChildren(stage, barEl, overlayEl);
  const want = new URLSearchParams(location.search);
  if (want.get("comment")) { S.rail = true; S.focus = Number(want.get("comment")); }
  if (want.get("comments") === "show") S.rail = true;
  render();
  const events = new EventSource("/api" + S.path + "/events");
  events.addEventListener("change", refresh);
  setInterval(() => S.art.status && renderOverlay(), 1000);
}

async function refresh() {
  try {
    [S.art, S.threads] = await Promise.all([api("GET", S.path), api("GET", S.path + "/comments")]);
  } catch (e) {
    if (e.status === 404) location.href = "/";
    return;
  }
  render();
}

function render() {
  document.title = S.art.title;
  document.body.classList.toggle("rail-open", S.rail);
  const version = S.viewing || S.art.version;
  if (version !== S.shown) {
    S.shown = version;
    S.frameReady = false;
    if (version) frame.src = `/c/@${S.art.owner}/${S.art.slug}/${version}/`;
  }
  renderBar(); renderRail(); renderOverlay(); pushState();
}

// What the page's own script needs to draw markers; no comment text goes in.
function pushState() {
  if (!S.frameReady) return;
  frame.contentWindow.postMessage({
    shelleyShare: true, type: "state", pin: S.pin, markers: true,
    threads: S.threads.filter((t) => t.block).map((t) => ({ id: t.id, block: t.block, quote: t.quote || "", resolved: t.resolved, count: 1 + t.replies.length })),
  }, "*");
}

window.addEventListener("message", (e) => {
  if (!frame || e.source !== frame.contentWindow || !e.data?.shelleyShare) return;
  const m = e.data;
  if (m.type === "ready") { S.frameReady = true; pushState(); }
  if (m.type === "toggle-pin") setPin(!S.pin);
  if (m.type === "escape") { if (pop) closePop(); else setPin(false); }
  if (m.type === "open-thread") { S.rail = true; S.focus = m.id; render(); }
  if (m.type === "pin") pinComposer(m);
});

function setPin(on) { S.pin = on; render(); }

const canEdit = () => S.art.role === "owner" || S.art.role === "edit";
const openCount = () => S.threads.filter((t) => !t.resolved).length;

function renderBar() {
  const a = S.art;
  const n = openCount();
  put(barEl,
    h("a", { class: "icon", href: "/", title: "All shared pages", "aria-label": "All shared pages" }, "←"),
    h("button", { class: "title", title: canEdit() ? "Rename" : a.title, onclick: canEdit() ? rename : null }, a.title),
    h("span", { class: "owner" }, handle(a.owner)),
    h("button", { class: "chip", title: "Who can open this. Opens sharing.", onclick: shareDialog },
      a.access === "everyone" ? "🌐 Everyone here" : (a.grants?.length || a.role !== "owner") ? "👥 Shared" : "🔒 Private"),
    a.status && a.version > 0 && h("span", { class: "chip working wide", title: a.status.text }, h("span", { class: "dot" }), "Shelley is editing"),
    a.listening && h("span", { class: "chip wide", title: "Mention @shelley in a comment and the conversation that made this page will get it." }, "🐚 @shelley listens"),
    h("span", { class: "spacer" }),
    a.version > 0 && h("button", { class: "chip wide", title: "Version history", onclick: versionsMenu }, "v" + (S.viewing || a.version)),
    h("button", { class: "icon", title: "Comments", "aria-label": `Comments, ${n} open`, onclick: () => { S.rail = !S.rail; render(); } },
      "💬", n > 0 && h("span", { class: "badge" }, n)),
    h("button", { class: "icon", title: "More", "aria-label": "More", onclick: moreMenu }, "⋯"),
    h("button", { class: "btn primary", onclick: shareDialog }, "Share"),
  );
}

async function rename() {
  const input = h("input", { class: "input", value: S.art.title, autofocus: true, "aria-label": "Title" });
  const save = async () => {
    try { S.art = await api("PATCH", S.path, { title: input.value }); closePop(); render(); } catch (e) { fail(e); }
  };
  input.addEventListener("keydown", (e) => e.key === "Enter" && save());
  openPop(h("div", { class: "pop" }, h("h2", null, "Rename"), h("div", { class: "row" }, input, h("button", { class: "btn primary", onclick: save }, "Save"))),
    barEl.querySelector(".title"), "left");
}

function copyLink(extra) {
  navigator.clipboard.writeText(location.origin + location.pathname + (extra || "")).then(() => toast("Link copied"), () => toast(location.href));
}

function moreMenu(e) {
  const item = (label, fn) => h("button", { onclick: () => { closePop(); fn(); } }, label);
  openPop(h("div", { class: "pop menu" },
    item("Version history", () => versionsMenu({ currentTarget: e.currentTarget })),
    item("Copy link", () => copyLink()),
    item("Open without the viewer", () => window.open(frame.src, "_blank", "noopener")),
    S.art.role === "owner" && item("Delete this page…", confirmDelete),
  ), e.currentTarget);
}

function confirmDelete() {
  openPop(h("div", { class: "pop" },
    h("h2", null, `Delete “${S.art.title}”?`),
    h("p", { class: "sub" }, "All its versions and comments go with it. This cannot be undone."),
    h("div", { class: "row" }, h("span", { class: "spacer" }),
      h("button", { class: "btn", onclick: closePop }, "Cancel"),
      h("button", { class: "btn danger", onclick: () => api("DELETE", S.path).then(() => { location.href = "/"; }, fail) }, "Delete")),
  ), barEl.querySelector(".btn.primary"));
}

// --- sharing ---

function shareDialog() {
  const a = S.art;
  const owner = a.role === "owner";
  const anchor = barEl.querySelector(".btn.primary");
  const who = h("input", { class: "input", placeholder: "username, or tailnet login", autofocus: true, "aria-label": "Who to add" });
  const role = h("select", { class: "select", "aria-label": "Role" }, h("option", { value: "view" }, "Can view"), h("option", { value: "edit" }, "Can edit"));
  const apply = (p) => p.then((art) => { S.art = art; render(); shareDialog(); }, fail);
  const add = () => who.value.trim() && apply(api("PUT", S.path + "/grants", { principal: who.value, role: role.value }));
  who.addEventListener("keydown", (e) => e.key === "Enter" && add());
  const access = h("select", { class: "select", "aria-label": "General access", onchange: () => apply(api("PATCH", S.path, { access: access.value })) },
    h("option", { value: "restricted" }, "🔒 Restricted"), h("option", { value: "everyone" }, "🌐 Everyone here"));
  access.value = a.access;
  access.disabled = !owner;
  openPop(h("div", { class: "pop" },
    h("h2", null, `Share “${a.title}”`),
    owner && h("div", { class: "row" }, who, role, h("button", { class: "btn primary", onclick: add }, "Add")),
    h("div", { class: "label" }, "People with access"),
    h("div", { class: "person" }, avatar(a.owner), h("span", { class: "who" }, handle(a.owner)), h("span", { class: "sub" }, "Owner")),
    owner
      ? (a.grants || []).map((g) => {
        const sel = h("select", { class: "select", "aria-label": "Role of " + g.principal,
          onchange: () => apply(api("PUT", S.path + "/grants", { principal: g.principal, role: sel.value })) },
        h("option", { value: "view" }, "Can view"), h("option", { value: "edit" }, "Can edit"));
        sel.value = g.role;
        return h("div", { class: "person" }, avatar(g.principal), h("span", { class: "who" }, handle(g.principal)), sel,
          h("button", { class: "icon", title: "Remove " + handle(g.principal), "aria-label": "Remove " + handle(g.principal),
            onclick: () => apply(api("DELETE", S.path + "/grants/" + encodeURIComponent(g.principal))) }, "✕"));
      })
      : h("div", { class: "person" }, avatar(S.me.name), h("span", { class: "who" }, handle(S.me.name) + " (you)"), h("span", { class: "sub" }, "Can " + a.role)),
    h("div", { class: "label" }, "General access"),
    h("div", { class: "row" }, access, h("span", { class: "sub" },
      a.access === "everyone" ? "Anyone who can reach this service can view and comment." : "Only the people added can open it.")),
    h("div", { class: "row", style: "margin-top:18px" },
      h("button", { class: "btn", onclick: () => copyLink() }, "🔗 Copy link"), h("span", { class: "spacer" }),
      h("button", { class: "btn primary", onclick: closePop }, "Done")),
  ), anchor);
}

// --- versions ---

async function versionsMenu(e) {
  const anchor = e.currentTarget;
  const list = await api("GET", S.path + "/versions");
  openPop(h("div", { class: "pop" },
    h("h2", null, "Version history"),
    list.map((v, i) => h("div", { class: "version", role: "button", tabindex: 0, onclick: () => { S.viewing = i === 0 ? null : v.number; closePop(); render(); } },
      avatar(v.author),
      h("div", { class: "who" },
        h("div", null, h("b", null, "v" + v.number), v.message ? " · " + v.message : "", " ", i === 0 && h("span", { class: "tag latest" }, "LATEST")),
        h("div", { class: "sub" }, handle(v.author), v.agent ? " · Shelley" : "", " · ", ago(v.created_at), " · ", new Date(v.created_at).toLocaleString()))))),
  anchor);
}

function renderOverlay() {
  const a = S.art;
  const kids = [];
  if (S.viewing) {
    kids.push(h("div", { class: "banner", role: "status" },
      h("span", null, h("b", null, `Viewing v${S.viewing}`), ". Comments still apply to the latest version."),
      canEdit() && h("button", { class: "link", onclick: () => api("POST", S.path + "/restore", { version: S.viewing }).then(() => { S.viewing = null; toast("Restored as a new version"); }, fail) }, "Restore this version"),
      h("button", { class: "link", onclick: () => { S.viewing = null; render(); } }, "Back to latest")));
  } else if (S.pin) {
    kids.push(h("div", { class: "hint", role: "status" },
      h("span", null, h("b", null, "Click"), " anything to pin a comment · ", h("b", null, "Select words"), " to quote them"),
      h("button", { class: "link", onclick: () => setPin(false) }, "Done")));
  }
  if (a.version === 0) {
    const st = a.status || { text: "Getting started", done: [], since: a.updated_at };
    const secs = Math.max(0, Math.floor((Date.now() - new Date(st.since)) / 1000));
    kids.push(h("div", { class: "working-card" }, h("div", { class: "card" },
      h("span", { class: "shell" }, "🐚"),
      h("h1", null, "Shelley is working on it"),
      h("div", { class: "sub" }, a.title, a.description ? " — " + a.description : ""),
      h("div", { class: "step" }, st.text, "…"),
      h("ul", null, st.done.map((d) => h("li", null, "✓ " + d))),
      h("p", { class: "sub" }, `${Math.floor(secs / 60)}:${String(secs % 60).padStart(2, "0")} · this page fills in by itself`))));
  }
  kids.push(h("button", { class: "fab" + (S.pin ? " on" : ""), title: "Pin a comment (C)", "aria-label": "Pin a comment", "aria-pressed": String(S.pin),
    onclick: () => setPin(!S.pin) }, "📌"));
  put(overlayEl, kids);
}

// --- comments ---

async function post(c) {
  if (!c.body.trim()) return;
  try { await api("POST", S.path + "/comments", c); } catch (e) { fail(e); throw e; }
}

function pinComposer(m) {
  const fr = frame.getBoundingClientRect();
  const rect = { left: fr.left + m.rect.left, right: fr.left + Math.max(m.rect.right, m.rect.left + 340), top: fr.top + m.rect.top, bottom: fr.top + m.rect.bottom };
  const box = h("textarea", { rows: 2, placeholder: "Comment… @shelley asks the agent", autofocus: true, "aria-label": "Comment" });
  const send = () => post({ block: m.block, block_text: m.blockText, quote: m.quote, body: box.value }).then(() => { closePop(); S.rail = true; setPin(false); });
  box.addEventListener("keydown", (e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); send(); } });
  openPop(h("div", { class: "pop pin-composer" },
    h("div", { class: "where" }, h("span", { class: "blk" }, m.block ? "ON" : "WHOLE PAGE"), m.block && h("q", null, m.quote || m.blockText)),
    box,
    h("div", { class: "foot" }, h("span", null, "↵ post · esc cancel"), h("button", { class: "btn primary small", onclick: send }, "Post")),
  ), rect, "left");
}

function commentEl(c, thread) {
  const mine = (r) => r.by.includes(S.me.name);
  const react = (emoji) => api("POST", `${S.path}/comments/${c.id}/reactions`, { emoji }).catch(fail);
  return h("div", { class: "comment" },
    h("div", { class: "head" }, avatar(c.author), h("b", null, handle(c.author)),
      c.agent && h("span", { class: "tag", title: `Posted by ${handle(c.author)}'s Shelley` }, "AGENT"), when(c.created_at)),
    h("div", { class: "body" }, rich(c.body)),
    h("div", { class: "acts" },
      c.reactions.map((r) => h("button", { class: "react" + (mine(r) ? " mine" : ""), title: r.by.map(handle).join(", "), onclick: () => react(r.emoji) }, `${r.emoji} ${r.by.length}`)),
      h("button", { class: "link muted", "aria-label": "Add a reaction", onclick: (e) => openPop(h("div", { class: "pop emoji" },
        EMOJI.map((x) => h("button", { "aria-label": x, onclick: () => { closePop(); react(x); } }, x))), e.currentTarget, "left") }, "☺ React"),
      c === thread && h("button", { class: "link muted", onclick: () => api("PATCH", `${S.path}/comments/${c.id}`, { resolved: !c.resolved }).catch(fail) }, c.resolved ? "Reopen" : "Resolve"),
      c === thread && h("button", { class: "link muted", onclick: () => copyLink("?comment=" + c.id) }, "Copy link"),
      (c.author === S.me.name || S.art.role === "owner") && h("button", { class: "link muted", onclick: () => api("DELETE", `${S.path}/comments/${c.id}`).catch(fail) }, "Delete"),
      // Shelley acts with its owner's powers, so a reader's request waits for the owner.
      c.asked && h("span", { class: "sub", title: c.delivered ? "The conversation that made this page has it" : "Waiting for that conversation to pick it up" }, c.delivered ? "🐚 Shelley has it" : "🐚 sending…"),
      !c.asked && S.art.listening && S.art.role === "owner" && !(c.agent && c.author === S.art.owner)
        && h("button", { class: "link", onclick: () => api("POST", `${S.path}/comments/${c.id}/ask`).catch(fail) }, "Send to Shelley"),
      !c.asked && S.art.listening && S.art.role !== "owner" && c.body.includes("@shelley")
        && h("span", { class: "sub" }, `Waiting for ${handle(S.art.owner)} to pass it to Shelley`)));
}

const drafts = new Map(); // thread id -> reply being typed, kept across redraws

function threadEl(t) {
  const reply = h("textarea", { rows: 1, placeholder: "Reply…", "aria-label": "Reply", value: drafts.get(t.id) || "" });
  reply.addEventListener("input", () => drafts.set(t.id, reply.value));
  reply.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); drafts.delete(t.id); post({ parent_id: t.id, body: reply.value }); }
  });
  return h("div", { class: "thread" + (S.focus === t.id ? " focus" : ""), "data-thread": t.id },
    t.resolved && h("div", { class: "resolvedbar" }, "✔ Resolved"),
    t.block && h("button", { class: "where", title: "Show on the page",
      onclick: () => frame.contentWindow.postMessage({ shelleyShare: true, type: "scroll-to", block: t.block }, "*") },
    h("span", { class: "blk" }, "ON"), h("q", null, t.quote || t.block_text || t.block), "↗"),
    commentEl(t, t),
    t.replies.length > 0 && h("div", { class: "replies" }, t.replies.map((r) => commentEl(r, t))),
    h("div", { style: "margin-top:8px" }, reply));
}

function renderRail() {
  railEl.classList.toggle("hidden", !S.rail);
  if (!S.rail) return;
  const typing = railEl.contains(document.activeElement) && document.activeElement.tagName === "TEXTAREA" ? document.activeElement : null;
  const typingIn = typing?.closest("[data-thread]")?.dataset.thread;
  const scroll = railEl.querySelector(".threads")?.scrollTop;
  const open = S.threads.filter((t) => !t.resolved), done = S.threads.filter((t) => t.resolved);
  const pinSwitch = h("input", { type: "checkbox", checked: S.pin, onchange: () => setPin(pinSwitch.checked) });
  put(railEl,
    h("header", null, `Comments (${open.length})`, h("span", { class: "spacer" }),
      h("label", { class: "switch" }, pinSwitch, "Pin comments"),
      h("button", { class: "icon", title: "Close", "aria-label": "Close comments", onclick: () => { S.rail = false; render(); } }, "✕")),
    h("div", { class: "threads" },
      S.threads.length === 0 && h("div", { class: "empty" }, h("p", null, h("b", null, "Three ways to comment")),
        "Pin a spot (📌 or press C), select words to quote them, or write about the whole page below."),
      S.threads.length > 0 && open.length === 0 && h("div", { class: "empty" }, "✔ Nothing open — every thread here is resolved."),
      open.map(threadEl),
      done.length > 0 && h("button", { class: "divider", onclick: () => { S.showResolved = !S.showResolved; renderRail(); } },
        `${S.showResolved ? "▾" : "▸"} RESOLVED (${done.length})`),
      (S.showResolved || done.some((t) => t.id === S.focus)) && done.map(threadEl)),
    h("div", { class: "composer" }, composerBox, h("div", { class: "foot" }, h("span", null, "↵ post · shift+↵ new line"),
      S.art.listening && h("span", null, "@shelley asks the agent"))),
  );
  if (scroll != null) railEl.querySelector(".threads").scrollTop = scroll;
  if (typing === composerBox) composerBox.focus();
  else if (typingIn) railEl.querySelector(`[data-thread="${typingIn}"] textarea`)?.focus();
  if (S.focus) {
    railEl.querySelector(`[data-thread="${S.focus}"]`)?.scrollIntoView({ block: "nearest" });
    const t = S.threads.find((x) => x.id === S.focus);
    if (t?.block && S.frameReady) frame.contentWindow.postMessage({ shelleyShare: true, type: "scroll-to", block: t.block }, "*");
    setTimeout(() => { S.focus = null; }, 0);
  }
}

// --- start ---
const m = location.pathname.match(/^\/(@[^/]+)\/([^/]+)$/);
(m ? viewer(m[1], m[2]) : dashboard()).catch((e) => { app.textContent = e.message; });
