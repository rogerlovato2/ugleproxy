import type { Page } from "@playwright/test";
import { expect, semRolagemLateral, test } from "./simulada";

const TELAS = ["/", "/sites", "/trafego", "/usuarios", "/certificados", "/configuracoes"];
// Palavras que só existem em português. O que vem da simulação, como nomes, não passa por aqui.
const PORTUGUES = /\b(não|você|são|endereços?|senhas?|painel|sites? no ar|últimos?|Configurações|[a-z]+ções|[a-z]+ção)\b/i;

const textos = (page: Page) => page.evaluate(() => [document.title, document.body.innerText,
  ...[...document.querySelectorAll("[aria-label], [title], [placeholder]")].flatMap((e) => ["aria-label", "title", "placeholder"].map((a) => e.getAttribute(a) ?? ""))].join("\n"));

// Só de pedir, a API simulada entra no lugar da de verdade.
test.beforeEach(({ api }) => void api);

for (const [idioma, titulo] of Object.entries({ en: "Certificates", es: "Certificados", fr: "Certificats", ru: "Сертификаты", zh: "证书" })) {
  test(`${idioma}: todas as telas traduzidas e sem rolagem lateral`, async ({ page }, info) => {
    await page.addInitScript((x) => localStorage.setItem("idioma", x), idioma);
    for (const tela of TELAS) {
      await page.goto(tela);
      await expect(page.locator("html")).toHaveAttribute("lang", idioma === "zh" ? "zh-CN" : idioma);
      await expect(page.locator("main h1")).toBeVisible();
      await page.waitForLoadState("networkidle").catch(() => {});
      if (tela === "/certificados") await expect(page.locator("main h1")).toHaveText(titulo);
      expect((await textos(page)).split("\n").filter((l) => PORTUGUES.test(l)), tela).toEqual([]);
      if (process.env.CAPTURAS) await page.screenshot({ path: `${process.env.CAPTURAS}/${idioma}-${tela.slice(1) || "painel"}-${info.project.name}.png`, fullPage: true });
      await semRolagemLateral(page);
      if (!info.project.name.startsWith("celular")) continue;
      await page.setViewportSize({ width: 320, height: 640 });
      await semRolagemLateral(page);
      await page.setViewportSize({ width: 390, height: 844 });
    }
  });
}

test("o seletor troca na hora e fica guardado", async ({ page }) => {
  await page.goto("/certificados");
  await page.getByRole("combobox", { name: "Idioma" }).selectOption("en");
  await expect(page.locator("main h1")).toHaveText("Certificates");
  await page.reload();
  await expect(page.locator("main h1")).toHaveText("Certificates");
});

test.describe("navegador em alemão", () => {
  test.use({ locale: "de-DE" });
  test("abre em inglês", async ({ page }) => {
    await page.goto("/certificados");
    await expect(page.locator("main h1")).toHaveText("Certificates");
  });
});
