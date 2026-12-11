import type { ThemePackage } from "../types";

import defaultTheme from "../default";

// Original FLVX branding and licensing stay intact. This is a local visual theme.
const opsConsole: ThemePackage = {
  id: "ops-console",
  name: "深海蓝 · 运维工作台",
  author: "FLVX Plus contributors",
  version: "1.0.0",
  description: "海军蓝导航、清晰的指标卡、低干扰的亮暗双主题",
  tokens: {
    light: {
      ...defaultTheme.tokens?.light,
      "--background": "#f1f5fa",
      "--foreground": "#14243b",
      "--content1": "#ffffff",
      "--border": "#dce5ef",
      "--divider": "#e3eaf2",
      "--primary": "#2459ce",
      "--secondary": "#0f766e",
      "--ring": "#6395f0",
    },
    dark: {
      ...defaultTheme.tokens?.dark,
      "--background": "#0a1424",
      "--foreground": "#e8eef8",
      "--content1": "#132237",
      "--border": "#2b3c53",
      "--divider": "#2b3c53",
      "--primary": "#83b0ff",
      "--primary-foreground": "#10213a",
      "--secondary": "#5eead4",
      "--ring": "#83b0ff",
    },
  },
  css: `
    :root:not(.has-custom-bg) .flvx-ops-shell { background: var(--background); }
    :root:not(.has-custom-bg) .flvx-ops-shell::before { background: none; }
    .flvx-ops-shell { font-variant-numeric: tabular-nums; }
    .flvx-ops-sidebar { background: #10233e !important; border-color: #233a58 !important; border-radius: 16px !important; box-shadow: 0 12px 32px #0a17351a !important; backdrop-filter: none !important; }
    .flvx-ops-sidebar h1 { color: #f4f8ff !important; }
    .flvx-ops-sidebar nav button { color: #c3d3e8 !important; border-radius: 10px !important; }
    .flvx-ops-sidebar nav button[aria-current=page] { color: #ffffff !important; }
    .flvx-ops-sidebar nav button[aria-current=page] > div:first-child { background: #2856a0 !important; border: 1px solid #4774bd !important; box-shadow: none !important; border-radius: 10px !important; }
    .flvx-ops-sidebar nav button:not([aria-current=page]) > div:first-child { background: #ffffff15 !important; border-radius: 10px !important; }
    .flvx-ops-sidebar nav button:focus-visible { outline: 2px solid #93c5fd; outline-offset: -2px; }
    .flvx-ops-sidebar [class*="text-gray-400"], .flvx-ops-sidebar [class*="text-gray-500"] { color: #aebfd7 !important; }
    .flvx-ops-shell [data-slot=card] { background: var(--content1) !important; border: 1px solid var(--border) !important; border-radius: 15px !important; box-shadow: 0 3px 12px #10213a08 !important; backdrop-filter: none !important; }
    .dark .flvx-ops-shell [data-slot=card] { box-shadow: none !important; }
    .flvx-ops-shell .flvx-metric { border-top: 3px solid var(--primary) !important; }
    .flvx-ops-shell .flvx-metric-value { letter-spacing: -0.04em; }
    @media (prefers-reduced-motion: reduce) { .flvx-ops-shell *, .flvx-ops-shell *::before { scroll-behavior: auto !important; transition-duration: 0.01ms !important; } }
  `,
};

export default opsConsole;
