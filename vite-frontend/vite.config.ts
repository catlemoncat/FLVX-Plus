import path from "path";

import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { VitePWA } from "vite-plugin-pwa";

const debugBuild = process.env.FLVX_DEBUG_BUILD === "1";

export default defineConfig({
  plugins: [
    react(),
    VitePWA({
      registerType: "prompt",
      injectRegister: "auto",
      includeAssets: ["favicon.ico", "apple-touch-icon.png"],
      manifest: {
        name: "FLVX",
        short_name: "FLVX",
        description: "FLVX forwarding management panel",
        id: "/",
        lang: "zh-CN",
        dir: "ltr",
        theme_color: "#176bde",
        background_color: "#f4f6fa",
        display: "standalone",
        start_url: "/",
        scope: "/",
        icons: [
          {
            src: "pwa-192x192.png",
            sizes: "192x192",
            type: "image/png",
          },
          {
            src: "pwa-512x512.png",
            sizes: "512x512",
            type: "image/png",
          },
          {
            src: "pwa-maskable-512x512.png",
            sizes: "512x512",
            type: "image/png",
            purpose: "maskable",
          },
        ],
      },
      workbox: {
        navigateFallback: "/index.html",
        // Never answer API / agent / websocket paths with index.html when the
        // service worker handles a navigation request for them.
        navigateFallbackDenylist: [/^\/api\//, /^\/system-info/, /^\/flow\//],
        cleanupOutdatedCaches: true,
        maximumFileSizeToCacheInBytes: 5 * 1024 * 1024,
      },
    }),
  ],
  base: "/",
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  server: {
    port: 3000,
    host: "0.0.0.0",
  },
  build: {
    outDir: "dist",
    // 默认压缩 + tree-shaking；需要排查线上问题时，用 FLVX_DEBUG_BUILD=1
    // 构建，可得到未压缩、带 sourcemap 的产物。
    sourcemap: debugBuild,
    minify: !debugBuild,
    rollupOptions: {
      treeshake: !debugBuild,
    },
  },
});
