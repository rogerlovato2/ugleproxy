import { parseSync } from "vite";
import { expect, test } from "vitest";
import en from "./en";
import es from "./es";
import fr from "./fr";
import zh from "./zh";

const fontes = import.meta.glob<string>(["../**/*.{ts,tsx}", "!../**/*.test.ts"], { query: "?raw", import: "default", eager: true });

/** Os textos fixos de t("..."), também nos dois lados de t(x ? "..." : "..."). */
function chaves(arquivo: string, codigo: string): string[] {
  const achadas: string[] = [];
  const texto = (n: any) => {
    if (n?.type === "Literal") achadas.push(n.value);
    if (n?.type === "ConditionalExpression") [n.consequent, n.alternate].forEach(texto);
  };
  JSON.stringify(parseSync(arquivo, codigo).program, (_, n) => {
    if (n?.type === "CallExpression" && n.callee.name === "t") texto(n.arguments[0]);
    return n;
  });
  return achadas;
}

const usadas = new Set(Object.entries(fontes).flatMap(([arquivo, codigo]) => chaves(arquivo, codigo)));
const lacunas = (s: string) => s.split("%s").length;

test.each(Object.entries({ en, es, fr, zh }))("%s tem todos os textos do painel, com os mesmos %%s", (_, dic) => {
  expect(usadas.size).toBeGreaterThan(1000);
  expect([...usadas].filter((k) => !dic[k])).toEqual([]);
  expect(Object.keys(dic).filter((k) => lacunas(k) !== lacunas(dic[k]!))).toEqual([]);
  expect(Object.keys(dic).sort()).toEqual(Object.keys(en).sort());
});
