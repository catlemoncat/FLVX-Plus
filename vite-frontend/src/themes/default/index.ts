/**
 * Default Theme
 * =============
 * This is the built-in "stock" FLVX theme.  It doesn't override any
 * components — it only declares the CSS tokens that match the colours
 * already defined in `globals.css`.  This serves as the **reference
 * implementation** that theme authors can copy and modify.
 *
 * When this theme is active, the frontend looks identical to an
 * unmodified FLVX install.
 */

import type { ThemePackage } from "../types";

const defaultTheme: ThemePackage = {
  id: "default",
  name: "默认主题",
  author: "FLVX Team",
  version: "1.0.0",
  description: "FLVX 内置默认主题（靛蓝 · 实色卡片）",

  // Tokens live in styles/globals.css (:root / .dark). Leaving them empty here
  // keeps the stock look defined in exactly one place.
  tokens: {
    light: {},
    dark: {},
  },

  // No component/layout/page overrides — uses all defaults.
};

export default defaultTheme;
