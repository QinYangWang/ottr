import { copy, type CopyKey } from "@/copy";
import { initTabs } from "@/tabs";

type Channel = "stable" | "nightly";
interface Asset { name: string; browser_download_url: string }
interface Release { tag_name: string; html_url: string; assets: Asset[]; draft: boolean; prerelease: boolean }
interface ChannelState { release?: Release | null; status?: CopyKey }

const channels: Record<Channel, ChannelState> = { stable: {}, nightly: {} };
const releasesAPI = "https://api.github.com/repos/QinYangWang/ottr/releases";
let lang: keyof typeof copy;

function renderRelease(channel: Channel) {
  const panel = document.getElementById(channel + "-downloads");
  if (!panel) return;
  const { release, status = "release_checking" } = channels[channel];
  const statusText = panel.querySelector("[data-release-status]");
  if (statusText) statusText.textContent = release?.tag_name || copy[lang][status];
  const assets = release?.assets || [];
  const installers = {
    arm: assets.find((asset) => /-arm64\.dmg$/i.test(asset.name)),
    intel: assets.find((asset) => /-amd64\.dmg$/i.test(asset.name)),
    windows: assets.find((asset) => /\.exe$/i.test(asset.name)) || assets.find((asset) => /\.msix(?:bundle)?$/i.test(asset.name)),
  };
  const fallbackURL = release?.html_url || (channel === "stable"
    ? "https://github.com/QinYangWang/ottr/releases/latest"
    : "https://github.com/QinYangWang/ottr/releases?q=nightly-v");
  for (const [platform, installer] of Object.entries(installers)) {
    const link = panel.querySelector<HTMLAnchorElement>(`[data-platform="${platform}"]`);
    if (link) {
      link.hidden = false;
      link.href = installer ? installer.browser_download_url : fallbackURL;
    }
  }
  const fallback = panel.querySelector<HTMLAnchorElement>("[data-release-link]");
  if (fallback) {
    fallback.href = fallbackURL;
    fallback.hidden = false;
  }
}

async function fetchRelease(channel: Channel): Promise<Release | null> {
  const headers = { Accept: "application/vnd.github+json" };
  if (channel === "stable") {
    const response = await fetch(releasesAPI + "/latest", { headers });
    if (response.status === 404) return null;
    if (!response.ok) throw new Error(String(response.status));
    return response.json();
  }
  let next: string | undefined = releasesAPI + "?per_page=100";
  while (next) {
    const response: Response = await fetch(next, { headers });
    if (!response.ok) throw new Error(String(response.status));
    const releases: Release[] = await response.json();
    const nightly = releases.find((release) => !release.draft && release.prerelease && release.tag_name.startsWith("nightly-v"));
    if (nightly) return nightly;
    next = response.headers.get("Link")?.match(/<([^>]+)>; rel="next"/)?.[1];
  }
  return null;
}

function applyLanguage() {
  const strings = copy[lang];
  const zh = lang === "zh";
  document.documentElement.lang = zh ? "zh-CN" : "en";
  const toggle = document.getElementById("lang-toggle");
  if (toggle) toggle.textContent = zh ? "EN" : "中文";
  document.querySelectorAll<HTMLElement>("[data-i18n]").forEach((el) => {
    el.textContent = strings[el.dataset.i18n as CopyKey];
  });
  for (const [key, attribute] of [["label", "aria-label"], ["alt", "alt"]]) {
    document.querySelectorAll(`[data-i18n-${key}]`).forEach((el) => {
      el.setAttribute(attribute, strings[el.getAttribute(`data-i18n-${key}`) as CopyKey]);
    });
  }
  const en = document.getElementById("doc-en"), cn = document.getElementById("doc-zh");
  if (en && cn) {
    en.hidden = zh;
    cn.hidden = !zh;
  }
  document.querySelectorAll<HTMLAnchorElement>("[data-privacy-anchor]").forEach((link) => {
    const anchor = link.dataset.privacyAnchor || "";
    link.href = "#" + (zh ? "zh-" : "") + anchor;
  });
  renderRelease("stable");
  renderRelease("nightly");
}

export function initSite() {
  const saved = localStorage.getItem("ottr_lang");
  lang = saved === "en" || saved === "zh" ? saved : navigator.language.toLowerCase().startsWith("zh") ? "zh" : "en";
  document.getElementById("lang-toggle")?.addEventListener("click", () => {
    lang = lang === "zh" ? "en" : "zh";
    localStorage.setItem("ottr_lang", lang);
    applyLanguage();
  });
  applyLanguage();
  initTabs();
  const header = document.querySelector(".site-header.overlay");
  if (header) {
    const updateHeader = () => header.classList.toggle("is-scrolled", window.scrollY > 24);
    updateHeader();
    window.addEventListener("scroll", updateHeader, { passive: true });
  }
  if (!document.getElementById("downloads")) return;
  for (const channel of ["stable", "nightly"] as const) {
    fetchRelease(channel)
      .then((release) => { channels[channel] = { release, status: "release_soon" }; })
      .catch(() => { channels[channel] = { status: "release_error" }; })
      .finally(() => renderRelease(channel));
  }
}
