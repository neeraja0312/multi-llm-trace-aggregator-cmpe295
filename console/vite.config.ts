import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In dev, /v1 goes to the query service so the browser never needs CORS.
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: { "/v1": process.env.CLEW_QUERY_URL ?? "http://localhost:8080" },
  },
});
