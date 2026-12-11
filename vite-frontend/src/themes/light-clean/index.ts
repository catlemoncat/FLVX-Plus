import type { ThemePackage } from "../types";

/**
 * 浅色 · 清爽
 * 全浅色界面：白色侧栏 + 浅灰画布。深色模式下不注入任何变量，
 * 直接沿用 globals.css 里的默认深色配色。
 */
const lightClean: ThemePackage = {
  id: "light-clean",
  name: "浅色 · 清爽",
  author: "FLVX Plus contributors",
  version: "1.0.0",
  description: "白色侧栏、浅灰画布，整页浅色",
  tokens: {
    light: {
      "--background": "#f5f7fb",
      "--sidebar": "#ffffff",
      "--sidebar-border": "#e6ebf2",
      "--sidebar-fg": "#33435a",
      "--sidebar-title": "#142238",
      "--sidebar-muted": "#65758a",
      "--sidebar-label": "#8a99ad",
      "--sidebar-item": "#4a5a70",
      "--sidebar-hover-bg": "#f1f5fa",
      "--sidebar-active-bg": "#e8f1ff",
      "--sidebar-active-fg": "#1257b8",
    },
    dark: {},
  },
  css: `
    :root:not(.dark) .flvx-ops-sidebar { box-shadow: 1px 0 0 var(--sidebar-border); }
  `,
};

export default lightClean;
