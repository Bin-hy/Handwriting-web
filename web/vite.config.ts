import { createReadStream, existsSync, statSync } from "node:fs";
import path from "node:path";
import { fileURLToPath, URL } from "node:url";
import { defineConfig } from "vite";
import type { Plugin } from "vite";
import vue from "@vitejs/plugin-vue";

const LOCAL_FONTS_DIR = fileURLToPath(new URL("../web-assets/fonts", import.meta.url));

// 字体在线上由 CDN 提供；开发态直接读取未入库的 web-assets/fonts，
// 这样后端未配置 FONT_CDN_BASE 时清单里的 /fonts/ 相对路径仍可用。
function localFontsPlugin(): Plugin {
  return {
    name: "local-fonts",
    configureServer(server) {
      server.middlewares.use("/fonts", (req, res, next) => {
        const rel = decodeURIComponent((req.url || "").split("?")[0]);
        const file = path.resolve(LOCAL_FONTS_DIR, `.${rel}`);
        if (!file.startsWith(LOCAL_FONTS_DIR + path.sep) || !existsSync(file) || !statSync(file).isFile()) {
          next();
          return;
        }
        res.setHeader("Content-Type", file.endsWith(".otf") ? "font/otf" : "font/ttf");
        res.setHeader("Cache-Control", "no-cache");
        createReadStream(file).pipe(res);
      });
    },
  };
}

// Web 客户端：预览走本地 WASM，后端 API/资产由 Go 服务提供。
export default defineConfig({
  plugins: [vue(), localFontsPlugin()],
  clearScreen: false,
  resolve: {
    alias: {
      "@api": fileURLToPath(new URL("./src/modules/handwriting/api.web.ts", import.meta.url)),
    },
  },
  optimizeDeps: {
    include: ["naive-ui", "@vueuse/core", "vue"],
  },
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      "/api": "http://127.0.0.1:8082",
      "/assets": "http://127.0.0.1:8082",
    },
  },
  envPrefix: ["VITE_"],
  build: {
    target: "chrome110",
    sourcemap: false,
    outDir: "dist",
  },
});
