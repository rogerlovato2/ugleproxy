import { fileURLToPath } from "node:url";
import { defineConfig } from "@playwright/test";

process.env.UGLEPROXY_PASTA_TESTE ??= fileURLToPath(new URL("node_modules/.painel-de-teste", import.meta.url));

const tamanhos = { celular: { width: 390, height: 844 }, mesa: { width: 1440, height: 900 } };

export default defineConfig({
  testDir: "../testes",
  testMatch: "*.spec.ts",
  outputDir: "node_modules/.playwright",
  forbidOnly: true,
  fullyParallel: true,
  reporter: "list",
  use: { baseURL: "https://127.0.0.1:9443", ignoreHTTPSErrors: true, locale: "pt-BR", timezoneId: "America/Sao_Paulo" },
  projects: Object.entries(tamanhos).flatMap(([nome, viewport]) =>
    (["light", "dark"] as const).map((colorScheme) => ({
      name: `${nome}-${colorScheme === "light" ? "claro" : "escuro"}`,
      use: { viewport, colorScheme, hasTouch: nome === "celular" },
    })),
  ),
  // O servidor é o programa de verdade: a política de conteúdo testada é a que vai ao ar.
  webServer: {
    command: "../testes/painel-local.sh",
    url: "https://127.0.0.1:9443/api/inicio",
    ignoreHTTPSErrors: true,
    reuseExistingServer: false,
    stderr: "ignore",
    timeout: 180_000,
    gracefulShutdown: { signal: "SIGTERM", timeout: 10_000 },
  },
});
