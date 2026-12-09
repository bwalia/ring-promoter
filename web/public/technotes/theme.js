/* Light / dark mode for the static pages (technotes, /compare/).
 *
 * Shares the choice with the Next.js pages: next-themes stores it in
 * localStorage "theme" as "light", "dark" or "system", on the same origin.
 * Load this file in <head> without async/defer so the mode is applied
 * before first paint; the toggle button is added once the header exists.
 */
(function () {
  var KEY = "theme";
  var root = document.documentElement;
  var media = window.matchMedia ? window.matchMedia("(prefers-color-scheme: light)") : null;

  function stored() {
    try { return localStorage.getItem(KEY); } catch (e) { return null; }
  }
  function resolved() {
    var t = stored();
    if (t === "light" || t === "dark") return t;
    return media && media.matches ? "light" : "dark";
  }
  function apply() {
    var t = resolved();
    root.setAttribute("data-theme", t);
    root.style.colorScheme = t;
    var b = document.getElementById("theme-switch");
    if (b) {
      var dark = t === "dark";
      b.setAttribute("aria-label", dark ? "Switch to light mode" : "Switch to dark mode");
      b.title = dark ? "Light mode" : "Dark mode";
      b.innerHTML = dark ? SUN : MOON;
    }
  }

  var SUN = '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>';
  var MOON = '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9z"/></svg>';

  apply();
  if (media && media.addEventListener) media.addEventListener("change", apply);
  window.addEventListener("storage", function (e) { if (e.key === KEY) apply(); });

  function mount() {
    var header = document.querySelector("header.top");
    if (!header || document.getElementById("theme-switch")) return;
    var host = header.querySelector(".wrap") || header;
    var b = document.createElement("button");
    b.type = "button";
    b.id = "theme-switch";
    b.className = "theme-switch";
    b.addEventListener("click", function () {
      var next = resolved() === "dark" ? "light" : "dark";
      try { localStorage.setItem(KEY, next); } catch (e) {}
      apply();
    });
    var before = host.querySelector("a.console");
    if (before) host.insertBefore(b, before); else host.appendChild(b);
    apply();
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", mount);
  else mount();
})();
