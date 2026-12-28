import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

export default defineConfig({
  plugins: [react()],
  build: {
    // A política de conteúdo do painel recusa data:.
    assetsInlineLimit: 0,
    sourcemap: false,
  },
  test: { include: ["src/**/*.test.ts"] },
});
