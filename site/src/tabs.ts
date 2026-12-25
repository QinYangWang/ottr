/**
 * Accessible tabs for any `[data-tabs]` block: `[data-tab]` buttons and
 * `[data-panel]` panels in the same order.
 */
export function initTabs() {
  document.querySelectorAll<HTMLElement>("[data-tabs]").forEach((root) => {
    if (root.dataset.tabsReady) return;
    root.dataset.tabsReady = "true";

    const tabs = [...root.querySelectorAll<HTMLButtonElement>("[data-tab]")];
    const panels = [...root.querySelectorAll<HTMLElement>("[data-panel]")];
    if (!tabs.length || tabs.length !== panels.length) return;
    let index = Math.max(
      0,
      tabs.findIndex((tab) => tab.getAttribute("aria-selected") === "true"),
    );

    const select = (next: number, focus = false) => {
      index = (next + tabs.length) % tabs.length;
      tabs.forEach((tab, i) => {
        const on = i === index;
        tab.setAttribute("aria-selected", String(on));
        tab.tabIndex = on ? 0 : -1;
        if (on && focus) {
          tab.focus();
          tab.scrollIntoView({ block: "nearest", inline: "nearest" });
        }
      });
      panels.forEach((panel, i) => {
        const on = i === index;
        panel.hidden = !on;
        const video = panel.querySelector("video");
        if (video) {
          if (on) {
            video.loop = !window.matchMedia("(prefers-reduced-motion: reduce)").matches;
          } else if (!video.paused) {
            video.pause();
          }
        }
        if (on) {
          const media = panel.querySelector<HTMLImageElement | HTMLVideoElement>("img[data-src], video[data-src]");
          if (media?.dataset.src) {
            media.src = media.dataset.src;
            delete media.dataset.src;
          }
        }
      });
    };

    const keys: Record<string, number> = {
      ArrowRight: 1,
      ArrowLeft: -1,
    };

    tabs.forEach((tab, i) => {
      tab.addEventListener("click", () => select(i));
      tab.addEventListener("keydown", (event) => {
        if (event.key in keys) {
          event.preventDefault();
          select(index + keys[event.key], true);
        } else if (event.key === "Home" || event.key === "End") {
          event.preventDefault();
          select(event.key === "Home" ? 0 : tabs.length - 1, true);
        }
      });
    });
  });
}
