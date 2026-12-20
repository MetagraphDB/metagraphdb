"use strict";
// Shared by the connection shell and each independent query frame.
const menus = (() => {
  const popup = document.createElement("div");
  popup.className = "actionMenu";
  popup.setAttribute("role", "menu");
  popup.hidden = true;
  document.body.append(popup);
  let anchor;

  function close(restore = false) {
    if (popup.hidden) return;
    popup.hidden = true;
    popup.replaceChildren();
    anchor?.removeAttribute("aria-expanded");
    if (restore) anchor?.focus({ preventScroll: true });
    anchor = null;
  }
  function show(target, entries, point) {
    close();
    anchor = target;
    if (anchor?.hasAttribute("aria-haspopup")) anchor.setAttribute("aria-expanded", "true");
    for (const entry of entries.filter(Boolean)) {
      const [label, run, disabled, checked] = entry;
      const item = document.createElement("button");
      item.type = "button";
      item.setAttribute("role", checked === undefined ? "menuitem" : "menuitemcheckbox");
      if (checked !== undefined) item.setAttribute("aria-checked", String(checked));
      item.textContent = label;
      item.disabled = !!disabled;
      item.onclick = () => {
        close(true);
        run();
      };
      popup.append(item);
    }
    popup.style.left = popup.style.top = "0";
    popup.hidden = false;
    const rect = target.getBoundingClientRect();
    const x = point ? point.clientX : rect.left;
    const y = point ? point.clientY : rect.bottom + 3;
    popup.style.left = Math.max(5, Math.min(x, innerWidth - popup.offsetWidth - 5)) + "px";
    popup.style.top = Math.max(5, Math.min(y, innerHeight - popup.offsetHeight - 5)) + "px";
    popup.querySelector(":enabled")?.focus({ preventScroll: true });
  }
  function bind(trigger, entries, context) {
    if (trigger) {
      trigger.setAttribute("aria-haspopup", "menu");
      trigger.onclick = (event) => {
        event.preventDefault();
        event.stopPropagation();
        if (anchor === trigger) close(true);
        else show(trigger, entries());
      };
    }
    if (!context) return;
    context.oncontextmenu = (e) => {
      e.preventDefault();
      show(trigger || context, entries(e), e.clientX || e.clientY ? e : null);
    };
  }
  function dismissOutside(e) {
    if (popup.hidden || popup.contains(e.target)) return;
    if (anchor?.hasAttribute("aria-haspopup") && anchor.contains(e.target)) return;
    close();
  }
  document.addEventListener("pointerdown", dismissOutside, true);
  document.addEventListener("focusin", dismissOutside);
  document.addEventListener(
    "keydown",
    (e) => {
      if (popup.hidden) return;
      if (e.key === "Tab") return close(true);
      if (!["ArrowDown", "ArrowUp", "Home", "End", "Escape"].includes(e.key)) return;
      e.stopPropagation();
      e.preventDefault();
      if (e.key === "Escape") return close(true);
      const list = [...popup.querySelectorAll(":enabled")];
      const next = list.indexOf(document.activeElement) + (e.key === "ArrowDown" ? 1 : -1);
      list[
        e.key === "Home" ? 0 : e.key === "End" ? list.length - 1 : (next + list.length) % list.length
      ]?.focus();
    },
    true,
  );
  window.addEventListener("blur", () => close());
  window.addEventListener("resize", () => close());
  return { bind, close };
})();
