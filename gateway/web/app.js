"use strict";
(() => {
  const $ = (id) => document.getElementById(id);
  const form = $("ask"), input = $("realm"), err = $("err"), result = $("result"), signEl = $("sign"), actions = $("actions");
  const seal = $("trust"), tip = $("trust-tip");
  const home = "gno.land/r/gnoland/wugnot";
  const origin = location.origin;
  const tips = {
    VERIFIED: "VERIFIED: the realm publishes this card itself, through the Shingle package.",
    APPROVED: "APPROVED: a community draft that the address in the realm path approved on chain.",
    DRAFT: "DRAFT: written by Shingle's drafting service from the realm's source; its author has not approved it yet.",
    UNVERIFIED: "UNVERIFIED: built automatically from the realm's public function list.",
  };
  const pathRe = /^gno\.land\/r\/[a-z][a-z0-9_-]*(\/[a-z][a-z0-9_-]*)+$/;
  let current = "", seq = 0;

  // Turn pasted input (a gnoweb URL, a path with $help, spaces) into a path.
  const normalise = (v) => {
    v = v.trim().replace(/^https?:\/\//, "").replace(/[?#$:].*$/, "").replace(/\/+$/, "");
    if (v.startsWith("r/")) v = "gno.land/" + v;
    if (/^[a-z0-9.-]*gno\.land\/r\//.test(v)) v = v.replace(/^[a-z0-9.-]*gno\.land/, "gno.land");
    return v;
  };

  // Install name: last path segment that isn't a version (boards2/v0 -> boards2).
  const shortName = (p) => {
    const segs = p.split("/");
    let s = segs[segs.length - 1];
    for (let i = segs.length - 1; i > 2; i--) if (!/^v\d+$/.test(segs[i])) { s = segs[i]; break; }
    return s.replace(/[^a-z0-9-]/g, "-").replace(/-+/g, "-").replace(/^-|-$/g, "").slice(0, 40) || "realm";
  };

  const showErr = (msg) => { err.textContent = msg; err.hidden = !msg; };

  const copy = async (text, btn, label) => {
    try { await navigator.clipboard.writeText(text); }
    catch {
      const t = document.createElement("textarea");
      t.value = text; t.setAttribute("readonly", ""); t.style.position = "fixed"; t.style.opacity = "0";
      document.body.append(t); t.select(); document.execCommand("copy"); t.remove();
    }
    btn.textContent = "Copied";
    clearTimeout(btn._t);
    btn._t = setTimeout(() => { btn.textContent = label; }, 1800);
  };

  const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; };

  // push: add a history entry; false: replace it; null: leave the URL alone.
  async function load(raw, push) {
    const p = normalise(raw);
    input.value = p;
    if (!pathRe.test(p)) { showErr("That isn't a realm path. Realm paths look like gno.land/r/<namespace>/<name>."); return; }
    showErr("");
    const my = ++seq;
    const t0 = performance.now();
    form.setAttribute("aria-busy", "true");
    let card, svg;
    try {
      const [cr, sr] = await Promise.all([
        fetch("/card/" + p, { headers: { Accept: "application/json" } }),
        fetch("/sign/" + p + ".svg?fonts=0"),
      ]);
      if (my !== seq) return;
      if (!cr.ok) {
        showErr(cr.status === 404 ? "No realm at that path on mainnet."
          : cr.status === 400 ? "That isn't a realm path. Realm paths look like gno.land/r/<namespace>/<name>."
          : cr.status === 429 ? "Too many lookups from here. Wait a minute and try again."
          : "The chain didn't answer. Try again in a moment.");
        result.hidden = true; actions.hidden = true;
        return;
      }
      card = await cr.json();
      svg = sr.ok ? await sr.text() : "";
    } catch {
      if (my === seq) showErr("Couldn't reach the gateway. Check your connection and try again.");
      return;
    } finally {
      if (my === seq) form.removeAttribute("aria-busy");
    }
    render(p, card, svg);
    // The path is [a-z0-9_/.-] only (checked above): readable in the URL as is.
    if (push !== null) history[push ? "pushState" : "replaceState"]({ r: p }, "", location.pathname + "?r=" + p);
    document.title = (card.card && card.card.name ? card.card.name + " · " : "") + "Shingle: hang out your shingle";
    const ms = Math.round(performance.now() - t0);
    window.shingleLastLoadMs = ms;
    if (push && !matchMedia("(min-width: 960px)").matches) result.scrollIntoView({ behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth", block: "start" });
  }

  function render(p, data, svg) {
    current = p;
    const c = data.card || {}, trust = data.trust || "UNVERIFIED";
    // The SVG comes from our own /sign endpoint; card text in it is escaped
    // server-side. Parse it as XML, not HTML, so nothing in it can run.
    signEl.replaceChildren();
    if (svg) {
      const doc = new DOMParser().parseFromString(svg, "image/svg+xml");
      const root = doc.documentElement;
      if (root && root.nodeName === "svg") {
        root.querySelectorAll("script,foreignObject").forEach((n) => n.remove());
        signEl.append(document.importNode(root, true));
      }
    }
    signEl.classList.remove("swing"); void signEl.offsetWidth; signEl.classList.add("swing");

    seal.textContent = "Trust seal: " + trust + ". What does this mean?";
    tip.textContent = tips[trust] || tips.UNVERIFIED;
    showTip(false);

    const mcp = origin + "/mcp/" + p;
    $("cmd").textContent = "claude mcp add --transport http shingle-" + shortName(p) + " " + mcp;
    $("mcp-url").textContent = mcp;
    $("a2a-link").href = "/r/" + p + "/.well-known/agent-card.json";
    $("raw-link").href = "/card/" + p;

    // Accessible, copyable menu with descriptions (not on the sign).
    const kinds = {};
    ((c.capabilities && c.capabilities.extensions) || []).forEach((e) =>
      ((e.params && e.params.functions) || []).forEach((f) => { kinds[f.skill] = f.kind; }));
    const ul = $("menu"); ul.replaceChildren();
    const skills = c.skills || [];
    skills.forEach((s) => {
      const op = (s.tags || []).includes("operator");
      const k = op ? "via Shingle" : kinds[s.id] === "write" ? "write, you sign" : "read";
      const li = el("li");
      li.append(el("span", "n", s.name || s.id), el("span", "k" + (kinds[s.id] === "write" ? " w" : ""), k));
      if (s.description) li.append(el("span", "d", s.description));
      ul.append(li);
    });
    $("menu-sum").textContent = skills.length === 1 ? "1 skill as text" : skills.length + " skills as text";
    document.querySelectorAll(".chips button").forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.r === p)));
    $("desktop").hidden = true; $("add-desktop").setAttribute("aria-expanded", "false");
    result.hidden = false; actions.hidden = false;
  }

  // The wax seal on the sign is the trust button: hover or focus shows the
  // explanation, a click pins it, Escape closes it.
  let pinned = false;
  function showTip(on) {
    tip.hidden = !on;
    seal.setAttribute("aria-expanded", String(on));
    if (!on) pinned = false;
  }

  form.addEventListener("submit", (e) => { e.preventDefault(); load(input.value, true); });
  document.querySelectorAll(".chips button").forEach((b) => b.addEventListener("click", () => load(b.dataset.r, true)));
  seal.setAttribute("aria-describedby", "trust-tip");
  seal.addEventListener("mouseenter", () => showTip(true));
  seal.addEventListener("mouseleave", () => { if (!pinned) showTip(false); });
  seal.addEventListener("focus", () => showTip(true));
  seal.addEventListener("blur", () => showTip(false));
  seal.addEventListener("click", () => { pinned = !pinned || tip.hidden; showTip(pinned); });
  addEventListener("keydown", (e) => { if (e.key === "Escape" && !tip.hidden) { showTip(false); } });
  // A click anywhere outside the seal and its tip closes the tip.
  document.addEventListener("click", (e) => { if (!tip.hidden && !seal.contains(e.target) && !tip.contains(e.target)) showTip(false); });
  $("add-code").addEventListener("click", (e) => copy($("cmd").textContent, e.currentTarget, "Add to Claude Code"));
  $("add-desktop").addEventListener("click", (e) => {
    const d = $("desktop"), open = d.hidden;
    d.hidden = !open; e.currentTarget.setAttribute("aria-expanded", String(open));
  });
  $("copy-url").addEventListener("click", (e) => copy(origin + "/mcp/" + current, e.currentTarget, "Copy URL"));
  addEventListener("popstate", () => { const r = new URL(location.href).searchParams.get("r"); if (r) load(r, false); });

  const start = new URL(location.href).searchParams.get("r");
  // No realm asked for: hang wugnot's sign so the wall is never bare.
  if (start) load(start, false); else load(home, null);
})();
