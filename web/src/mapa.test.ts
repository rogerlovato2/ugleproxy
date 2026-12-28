import { readdirSync, readFileSync, statSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { casador, chave, corDe, CORES, type Desenho, faixas, linhas } from "./mapa";

const pasta = new URL("../public/mapa/", import.meta.url);
const desenho = (nome: string): Desenho => JSON.parse(readFileSync(new URL(`${nome}.json`, pasta), "utf8"));
const forma = (n: string, ...a: string[]) => ({ n, a, d: "" });

/** Como a base DB-IP City Lite 2026-12 escreve, sem o Federal District, que o painel já troca. */
const BRASIL = "Acre,Alagoas,Amapá,Amazonas,Bahia,Ceará,Distrito Federal,Espírito Santo,Goiás,Maranhão,Mato Grosso,Mato Grosso do Sul,Minas Gerais,Paraná,Paraíba,Pará,Pernambuco,Piauí,Rio Grande do Norte,Rio Grande do Sul,Rio de Janeiro,Rondônia,Roraima,Santa Catarina,Sergipe,São Paulo,Tocantins".split(",");
const EUA = "Alabama,Alaska,Arizona,Arkansas,California,Colorado,Connecticut,Delaware,District of Columbia,Florida,Georgia,Hawaii,Idaho,Illinois,Indiana,Iowa,Kansas,Kentucky,Louisiana,Maine,Maryland,Massachusetts,Michigan,Minnesota,Mississippi,Missouri,Montana,Nebraska,Nevada,New Hampshire,New Jersey,New Mexico,New York,North Carolina,North Dakota,Ohio,Oklahoma,Oregon,Pennsylvania,Rhode Island,South Carolina,South Dakota,Tennessee,Texas,Utah,Vermont,Virginia,Washington,West Virginia,Wisconsin,Wyoming".split(",");

describe("faixas de cor", () => {
  it("vão do mais claro ao mais escuro", () => {
    expect(faixas([1, 10, 100, 1000, 10_000])).toEqual([1, 10, 100, 1000, 10_000].map((de, cor) => ({ de, cor })));
  });
  it("um país muito acima não deixa o resto na mesma cor", () => {
    const totais = [1_000_000, 90, 70, 40, 22, 9, 5, 2, 1];
    const f = faixas(totais);
    expect(corDe(1_000_000, f)).toBe(CORES - 1);
    expect(new Set(totais.slice(1).map((t) => corDe(t, f))).size).toBe(CORES - 1);
    // Sem o logaritmo, os grandes gastam as faixas e do 201 para baixo fica tudo igual.
    const comuns = faixas([18_420, 2310, 940, 512, 388, 201, 120, 96, 41, 21, 9, 3, 1]);
    expect(corDe(201, comuns)).toBeGreaterThan(corDe(3, comuns)!);
  });
  it("com poucos totais, usam as pontas, e um só fica com a mais escura", () => {
    expect(faixas([7])).toEqual([{ de: 7, cor: CORES - 1 }]);
    expect(faixas([7, 7, 90]).map((f) => f.cor)).toEqual([0, CORES - 1]);
    expect(faixas([])).toEqual([]);
    expect(faixas([0])).toEqual([]);
  });
  it("cada total cai na faixa que a legenda diz, também com uma lista cheia", () => {
    const totais = Array.from({ length: 300 }, (_, i) => Math.round(1.04 ** i));
    const f = faixas(totais);
    expect(f.map((x) => x.cor)).toEqual([0, 1, 2, 3, 4]);
    expect(f[0]!.de).toBe(1);
    expect(f.every((x, i) => !i || x.de > f[i - 1]!.de)).toBe(true);
    for (const t of totais) expect(corDe(t, f)).toBeDefined();
  });
});

describe("nomes dos estados", () => {
  it.each([["BR", BRASIL, 27], ["US", EUA, 51]] as const)("todos os de %s casam, cada um com a sua forma", (pais, nomes, quantos) => {
    const { formas } = desenho(pais);
    const casar = casador(formas);
    expect(nomes.filter((n) => casar(n)?.n !== n)).toEqual([]);
    expect(new Set(nomes.map(casar)).size).toBe(quantos);
    expect(formas).toHaveLength(quantos);
  });
  it("casam por outro nome, sem acento e sem a palavra que diz o tipo", () => {
    const casar = (pais: string, nome: string) => casador(desenho(pais).formas)(nome)?.n;
    expect(casar("DE", "State of Berlin")).toBe("Berlin");
    expect(casar("PT", "District of Setúbal")).toBe("Setúbal");
    expect(casar("AE", "Raʼs al Khaymah")).toBe(casar("AE", "Ras Al Khaimah"));
    expect(casar("FR", "New Aquitaine")).toBe("Nouvelle-Aquitaine");
    expect(casar("AR", "Buenos Aires F.D.")).toBe("Ciudad de Buenos Aires");
    expect(casar("AR", "Buenos Aires")).toBe("Buenos Aires");
    expect(casar("RU", "Moscow")).toBe("Moscow");
    expect(casar("RU", "Moscow Oblast")).toBe("Moscow Oblast");
    expect(casar("UA", "Crimea")).toBeTruthy();
  });
  it("o nome que serve a duas formas não casa com nenhuma", () => {
    expect(casador([forma("Norte", "Centro"), forma("Sul", "Centro")])("Centro")).toBeUndefined();
    expect(casador([forma("Lagos State"), forma("Lagos City")])("Lagos")).toBeUndefined();
  });
  it("sem letra nenhuma, ou só com o tipo, não casa", () => {
    const casar = casador([forma("City"), forma("Bled")]);
    expect(casar("")).toBeUndefined();
    expect(casar("...")).toBeUndefined();
    expect(casar("State")).toBeUndefined();
  });
  it("a chave tira acento, apóstrofo e pontuação", () => {
    expect(chave("  St. Paul’s-Bay ")).toBe("saint pauls bay");
    expect(chave("Łódź")).toBe("lodz");
  });
});

describe("linhas", () => {
  it("juntam os nomes da mesma forma e não perdem o que não casa", () => {
    const a = forma("Nouvelle-Aquitaine", "New Aquitaine");
    expect(linhas([{ nome: "New Aquitaine", total: 5 }, { nome: "Lugar Novo", total: 8 }, { nome: "Nouvelle-Aquitaine", total: 4 }], [a])).toEqual([
      { nome: "New Aquitaine", nomes: ["New Aquitaine", "Nouvelle-Aquitaine"], total: 9, forma: a },
      { nome: "Lugar Novo", nomes: ["Lugar Novo"], total: 8, forma: undefined },
    ]);
  });
});

describe("arquivos do mapa", () => {
  const arquivos = readdirSync(pasta);
  it("respeitam o teto e cada país do mundo tem o seu", () => {
    const bytes = arquivos.map((a) => statSync(new URL(a, pasta)).size);
    expect(Math.max(...bytes)).toBeLessThanOrEqual(200_000);
    expect(bytes.reduce((a, b) => a + b, 0)).toBeLessThanOrEqual(4_000_000);
    expect(desenho("mundo").paises!.map((p) => `${p}.json`).concat("mundo.json").sort()).toEqual(arquivos.sort());
  });
  it("só têm caminhos simples, dentro do quadro", () => {
    for (const a of arquivos) {
      const { formas, largura, altura } = desenho(a.slice(0, -5));
      for (const { n, d } of formas) {
        expect(d, `${a} ${n}`).toMatch(/^(M-?\d+ -?\d+l[-\d ]+z)+$/);
        for (const [, x, y] of d.matchAll(/M(-?\d+) (-?\d+)/g)) expect(Number(x) >= -8 && Number(x) <= largura + 8 && Number(y) >= -8 && Number(y) <= altura + 8, `${a} ${n}`).toBe(true);
      }
    }
  });
  it("o Brasil e os Estados Unidos ocupam o quadro", () => {
    const larguraDe = (pais: string, estado: string) => {
      const { d } = desenho(pais).formas.find((f) => f.n === estado)!;
      const todos = [...d.matchAll(/M(-?\d+) -?\d+l([^z]+)z/g)].flatMap(([, inicio, passos]) => {
        let x = Number(inicio);
        return [x, ...passos!.match(/-?\d+/g)!.filter((_, i) => i % 2 === 0).map((dx) => (x += Number(dx)))];
      });
      return (Math.max(...todos) - Math.min(...todos)) / desenho(pais).largura;
    };
    expect(larguraDe("US", "Texas")).toBeGreaterThan(0.2);
    expect(larguraDe("BR", "Minas Gerais")).toBeGreaterThan(0.2);
  });
});
