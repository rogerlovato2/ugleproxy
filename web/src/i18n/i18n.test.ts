import { parseSync } from "vite";
import { expect, test } from "vitest";
import de from "./de";
import el from "./el";
import en from "./en";
import es from "./es";
import fr from "./fr";
import nl from "./nl";
import pl from "./pl";
import ru from "./ru";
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
const contadas = new Set(Object.values(fontes).flatMap((codigo) =>
  [...codigo.matchAll(/\b(?:contar|plural)\([^"]*"[^"]*"\), t\("([^"]*)"\)/g)].map((m) => m[1]!)));
const lacunas = (s: string) => s.split("%s").length;

test.each(Object.entries({ en, es, fr, de, nl, pl, el, ru, zh }))("%s tem todos os textos do painel, com os mesmos %%s", (_, dic) => {
  expect(usadas.size).toBeGreaterThan(1000);
  expect([...usadas].filter((k) => !dic[k])).toEqual([]);
  expect(Object.keys(dic).filter((k) => lacunas(k) !== lacunas(dic[k]!))).toEqual([]);
  expect(Object.keys(dic).sort()).toEqual(Object.keys(en).sort());
});

test("as duas formas do plural do russo e do polonês só onde contar escolhe uma", () => {
  const comBarra = (dic: Record<string, string>) => Object.keys(dic).filter((k) => dic[k]!.includes("|")).sort();
  for (const dic of [ru, pl]) expect(comBarra(dic)).toEqual([...contadas].sort());
  for (const dic of [en, es, fr, de, nl, el, zh]) expect(comBarra(dic)).toEqual([]);
  // As mesmas chaves não aparecem soltas, onde a barra iria para a tela.
  const soltas = Object.values(fontes).flatMap((codigo) => [...codigo.matchAll(/t\("([^"]*)"\)/g)].map((m) => m[1]!));
  const noContador = Object.values(fontes).flatMap((codigo) => [...codigo.matchAll(/\b(?:contar|plural)\([^"]*"[^"]*"\), t\("([^"]*)"\)/g)].map((m) => m[1]!));
  for (const k of contadas) expect(soltas.filter((x) => x === k).length, k).toBe(noContador.filter((x) => x === k).length);
});
