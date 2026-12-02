import { fileURLToPath, URL } from "node:url";
import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";

// Web 客户端：预览走本地 WASM，后端 API/资产由 Go 服务提供。
export default defineConfig({
  plugins: [vue()],
  clearScreen: false,
  resolve: {
    alias: {
      "@api": fileURLToPath(new URL("./src/api.web.ts", import.meta.url)),
    },
  },
  optimizeDeps: {
    include: ["naive-ui", "@vueuse/core", "vue"],
  },
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      "/api": "http://127.0.0.1:8080",
      "/assets": "http://127.0.0.1:8080",
    },
  },
  envPrefix: ["VITE_"],
  build: {
    target: "chrome110",
    sourcemap: false,
    outDir: "dist",
  },
});
