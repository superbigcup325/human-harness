import { defineConfig } from "vite";
export default defineConfig({
  base: "/app/",
  server: { proxy: { "/api": "http://127.0.0.1:8080", "/login": "http://127.0.0.1:8080", "/logout": "http://127.0.0.1:8080" } },
});
