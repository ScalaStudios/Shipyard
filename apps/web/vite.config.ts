import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

const api = process.env.SHIPYARD_API_PROXY ?? "http://127.0.0.1:8080";

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      "/api": api,
      "/v2": api,
      "/auth": api,
      "/repository": api,
      "/healthz": api,
      "/readyz": api,
    },
  },
});
