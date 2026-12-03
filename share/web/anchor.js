// Runs inside every shared page, which is sandboxed: it has no access to the
// viewer around it except postMessage. It names the page's blocks, draws
// comment markers and quote highlights, and reports clicks and selections.
(() => {
  if (window.parent === window) return;
  const shell = location.origin; // the frame's URL is on the service's host
  const send = (m) => window.parent.postMessage({ shelleyShare: true, ...m }, shell);
  const SEL = "h1,h2,h3,h4,h5,h6,p,li,pre,blockquote,table,figure,img,svg,canvas,dt,dd,[data-block]";
  let state = { pin: false, threads: [], markers: true };

  const hash = (s) => {
    let h = 5381;
    for (let i = 0; i < s.length; i++) h = ((h * 33) ^ s.charCodeAt(i)) >>> 0;
    return h.toString(36);
  };
  const textOf = (el) => (el.innerText || el.getAttribute("alt") || el.getAttribute("aria-label") || "").trim().replace(/\s+/g, " ");

  // A block's name is its tag and a hash of its words, so it survives new
  // versions that leave the block alone.
  function nameBlocks() {
    const seen = {};
    for (const el of document.querySelectorAll(SEL)) {
      if (el.closest("[data-share-chrome]")) continue;
      if (el.dataset.block) { seen[el.dataset.block] = 1; continue; }
      if (el.matches("svg *, table p, table li, li p, blockquote p, figure img, figure svg")) continue;
      let id = el.tagName.toLowerCase() + "-" + hash(textOf(el).slice(0, 200));
      if (seen[id]) id += "-" + ++seen[id]; else seen[id] = 1;
      el.dataset.block = id;
    }
  }
  const blockOf = (node) => {
    const el = node && (node.nodeType === 1 ? node : node.parentElement);
    return el && el.closest("[data-block]");
  };
  const find = (id) => id && document.querySelector(`[data-block="${CSS.escape(id)}"]`);

  const style = document.createElement("style");
  style.dataset.shareChrome = "";
  style.textContent = `
    body::before{content:"";display:block;height:68px}
    ::highlight(share-quote){background:#ffe58a;color:#1d1d1f}
    ::highlight(share-quote-done){background:#e9e7e1}
    .share-pin [data-block]{cursor:copy}
    .share-pin [data-block]:hover{outline:2px solid #5b5bd6;outline-offset:3px;border-radius:4px}
    .share-flash{animation:share-flash 1.6s ease-out}
    @keyframes share-flash{0%{outline:3px solid #5b5bd6;outline-offset:4px}100%{outline:3px solid transparent;outline-offset:4px}}
    .share-marker,.share-pill{position:absolute;z-index:2147483000;font:600 12px/1 system-ui,sans-serif;
      background:#fff;color:#1d1d1f;border:1px solid #dcd9d2;border-radius:999px;padding:5px 9px;cursor:pointer;
      box-shadow:0 2px 8px rgba(0,0,0,.12);user-select:none;white-space:nowrap}
    .share-marker:hover,.share-pill:hover{border-color:#5b5bd6;color:#5b5bd6}
    .share-marker.done{opacity:.55}
    .share-pill{background:#1d1d1f;color:#fff;border-color:#1d1d1f}
    .share-pill:hover{color:#fff;background:#5b5bd6}`;
  document.head.appendChild(style);
  const layer = document.createElement("div");
  layer.dataset.shareChrome = "";
  document.body.appendChild(layer);

  function rangeOf(el, quote) {
    if (!quote) return null;
    const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    let text = "", nodes = [];
    for (let n; (n = walker.nextNode());) { nodes.push([n, text.length]); text += n.data; }
    const at = text.indexOf(quote);
    if (at < 0) return null;
    const locate = (pos) => {
      for (let i = nodes.length - 1; i >= 0; i--) if (nodes[i][1] <= pos) return [nodes[i][0], pos - nodes[i][1]];
    };
    const r = document.createRange();
    r.setStart(...locate(at)); r.setEnd(...locate(at + quote.length));
    return r;
  }

  function draw() {
    layer.querySelectorAll(".share-marker").forEach((m) => m.remove());
    document.documentElement.classList.toggle("share-pin", state.pin);
    const open = [], done = [], perBlock = new Map();
    for (const t of state.threads) {
      const el = find(t.block);
      if (!el) continue;
      const r = rangeOf(el, t.quote);
      if (r) (t.resolved ? done : open).push(r);
      if (!t.resolved) perBlock.set(el, [...(perBlock.get(el) || []), t]);
    }
    if (window.Highlight && CSS.highlights) {
      CSS.highlights.set("share-quote", new Highlight(...open));
      CSS.highlights.set("share-quote-done", new Highlight(...done));
    }
    if (!state.markers) return;
    for (const [el, threads] of perBlock) {
      const rect = el.getBoundingClientRect();
      const m = document.createElement("div");
      m.className = "share-marker";
      m.textContent = "💬 " + threads.reduce((n, t) => n + t.count, 0);
      m.style.top = rect.top + scrollY + "px";
      m.style.left = Math.min(rect.right + scrollX + 8, document.documentElement.clientWidth + scrollX - 64) + "px";
      m.onclick = (e) => { e.stopPropagation(); send({ type: "open-thread", id: threads[0].id }); };
      layer.appendChild(m);
    }
  }

  function pin(el, quote, rect) {
    send({
      type: "pin", block: el ? el.dataset.block : "", blockText: el ? textOf(el).slice(0, 300) : "", quote,
      rect: { top: rect.top, left: rect.left, right: rect.right, bottom: rect.bottom },
    });
  }

  let pill;
  const dropPill = () => { if (pill) pill.remove(); pill = null; };
  document.addEventListener("mouseup", () => setTimeout(() => {
    dropPill();
    const sel = getSelection();
    const quote = sel.toString().trim();
    if (!quote || sel.rangeCount === 0) return;
    const el = blockOf(sel.anchorNode);
    const rect = sel.getRangeAt(0).getBoundingClientRect();
    pill = document.createElement("div");
    pill.className = "share-pill";
    pill.textContent = "💬 Comment";
    pill.style.top = rect.bottom + scrollY + 6 + "px";
    pill.style.left = rect.left + scrollX + "px";
    pill.onmousedown = (e) => e.preventDefault();
    pill.onclick = (e) => {
      e.stopPropagation();
      // Quote only what lies inside the block the comment hangs on.
      pin(el, el && rangeOf(el, quote) ? quote : quote.slice(0, 300), rect);
      dropPill();
    };
    layer.appendChild(pill);
  }));

  document.addEventListener("click", (e) => {
    if (!state.pin || e.target.closest("[data-share-chrome]")) return;
    if (e.target.closest("a,button,input,select,textarea,summary,label,[contenteditable]")) return;
    if (getSelection().toString().trim()) return;
    const el = blockOf(e.target);
    if (!el) return;
    e.preventDefault();
    pin(el, "", el.getBoundingClientRect());
  }, true);

  document.addEventListener("keydown", (e) => {
    if (e.target.closest("input,textarea,select,[contenteditable]") || e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.key === "c") send({ type: "toggle-pin" });
    if (e.key === "Escape") send({ type: "escape" });
  });

  window.addEventListener("message", (e) => {
    if (e.source !== window.parent || !e.data || !e.data.shelleyShare) return;
    if (e.data.type === "state") { state = e.data; nameBlocks(); draw(); }
    if (e.data.type === "scroll-to") {
      const el = find(e.data.block);
      if (!el) return;
      el.scrollIntoView({ behavior: "smooth", block: "center" });
      el.classList.remove("share-flash"); void el.offsetWidth; el.classList.add("share-flash");
    }
  });
  new ResizeObserver(draw).observe(document.body);
  nameBlocks();
  send({ type: "ready" });
})();
