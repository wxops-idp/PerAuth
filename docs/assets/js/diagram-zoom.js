/*
 * An "Expand" button on every Mermaid diagram: it opens the diagram full screen, fitted to the window, with zoom (buttons, Ctrl or ⌘ + wheel)
 * and drag to pan. Esc, the close button or a click on the backdrop closes it. Styled by diagram-zoom.css.
 */
(function () {
  "use strict";

  var STEP = 1.25, MIN = 0.2, MAX = 8;
  var overlay, stage, scale = 1, base = { w: 0, h: 0 }, svg, opener;

  function button(label, title, onClick) {
    var b = document.createElement("button");
    b.type = "button";
    b.className = "diagram-zoom-btn";
    b.textContent = label;
    b.title = title;
    b.setAttribute("aria-label", title);
    b.addEventListener("click", onClick);
    return b;
  }

  function size() {
    svg.setAttribute("width", Math.round(base.w * scale));
    svg.setAttribute("height", Math.round(base.h * scale));
  }

  function zoom(factor) {
    scale = Math.min(MAX, Math.max(MIN, scale * factor));
    size();
  }

  function fit() {
    var w = stage.clientWidth - 32, h = stage.clientHeight - 32;
    scale = Math.min(w / base.w, h / base.h);
    size();
    stage.scrollTo(0, 0);
  }

  function close() {
    if (!overlay.classList.contains("is-open")) return;
    overlay.classList.remove("is-open");
    document.documentElement.classList.remove("diagram-zoom-lock");
    stage.innerHTML = "";
    if (opener) opener.focus();
  }

  function build() {
    overlay = document.createElement("div");
    overlay.className = "diagram-zoom";
    overlay.setAttribute("role", "dialog");
    overlay.setAttribute("aria-modal", "true");
    overlay.setAttribute("aria-label", "Diagram, full screen");

    var bar = document.createElement("div");
    bar.className = "diagram-zoom-bar";
    bar.appendChild(button("−", "Zoom out", function () { zoom(1 / STEP); }));
    bar.appendChild(button("Fit", "Fit to the window", fit));
    bar.appendChild(button("+", "Zoom in", function () { zoom(STEP); }));
    var closeBtn = button("✕", "Close (Esc)", close);
    closeBtn.classList.add("diagram-zoom-close");
    bar.appendChild(closeBtn);

    stage = document.createElement("div");
    stage.className = "diagram-zoom-stage";

    overlay.appendChild(bar);
    overlay.appendChild(stage);
    document.body.appendChild(overlay);

    overlay.addEventListener("click", function (e) { if (e.target === stage) close(); });
    document.addEventListener("keydown", function (e) {
      if (!overlay.classList.contains("is-open")) return;
      if (e.key === "Escape") close();
      else if (e.key === "+" || e.key === "=") zoom(STEP);
      else if (e.key === "-") zoom(1 / STEP);
      else if (e.key === "0") fit();
    });
    stage.addEventListener("wheel", function (e) {
      if (!e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      zoom(e.deltaY < 0 ? STEP : 1 / STEP);
    }, { passive: false });

    // Drag to pan: the stage scrolls, the pointer moves it
    var drag = null;
    stage.addEventListener("pointerdown", function (e) {
      if (e.button !== 0 || e.target === stage) return;
      drag = { x: e.clientX, y: e.clientY, left: stage.scrollLeft, top: stage.scrollTop };
      stage.classList.add("is-dragging");
      stage.setPointerCapture(e.pointerId);
    });
    stage.addEventListener("pointermove", function (e) {
      if (!drag) return;
      stage.scrollLeft = drag.left - (e.clientX - drag.x);
      stage.scrollTop = drag.top - (e.clientY - drag.y);
    });
    ["pointerup", "pointercancel"].forEach(function (t) {
      stage.addEventListener(t, function () { drag = null; stage.classList.remove("is-dragging"); });
    });
    return closeBtn;
  }

  function open(pre, from) {
    var drawn = pre.querySelector("code.language-mermaid svg, svg");
    if (!drawn) return; // not drawn yet
    var closeBtn = overlay ? overlay.querySelector(".diagram-zoom-close") : build();
    opener = from;
    svg = drawn.cloneNode(true);
    svg.removeAttribute("style"); // Mermaid caps the width with max-width
    var vb = (svg.getAttribute("viewBox") || "").split(/[\s,]+/).map(Number);
    var box = drawn.getBoundingClientRect();
    base = vb.length === 4 && vb[2] > 0 ? { w: vb[2], h: vb[3] } : { w: box.width, h: box.height };
    stage.innerHTML = "";
    stage.appendChild(svg);
    document.documentElement.classList.add("diagram-zoom-lock");
    overlay.classList.add("is-open");
    fit();
    closeBtn.focus();
  }

  function attach() {
    document.querySelectorAll("code.language-mermaid").forEach(function (code) {
      var pre = code.parentElement;
      if (!pre || pre.querySelector(".diagram-zoom-open")) return;
      pre.classList.add("diagram-zoom-host");
      var b = button("⤢ Expand", "Open the diagram full screen", function () { open(pre, b); });
      b.classList.add("diagram-zoom-open");
      pre.appendChild(b);
    });
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", attach);
  else attach();
})();
