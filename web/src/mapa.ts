/** Um mapa de public/mapa, feito por ferramentas/gerar-mapa.mjs. */
export type Forma = {
  /** O código do país no mundo e o nome do estado em um país. */
  n: string;
  /** Outros nomes do estado. */
  a?: string[];
  /** O caminho SVG. */
  d: string;
};
export type Desenho = {
  largura: number;
  altura: number;
  formas: Forma[];
  /** x, y, largura e altura dos quadros com as partes distantes, como o Alasca. */
  quadros?: number[][];
  /** Só no mundo: os países que têm um mapa por estado. */
  paises?: string[];
};
export type Lugar = { nome: string; total: number };
/** Um lugar nas barras. nomes: todos os que a base usa para a mesma forma. */
export type Linha = { nome: string; nomes: string[]; total: number; forma?: Forma };

const LETRAS: Record<string, string> = { ø: "o", œ: "oe", æ: "ae", ß: "ss", ł: "l", đ: "d", ð: "d", þ: "th", ı: "i", ə: "a", ǝ: "a", ħ: "h" };

/** Sem acento, apóstrofo, pontuação nem maiúscula. */
export const chave = (nome: string) =>
  nome.normalize("NFD").toLowerCase().replace(/[\p{M}\p{Lm}'‘’`´]/gu, "").replace(/[øœæßłđðþıəǝħ]/g, (c) => LETRAS[c]!).replace(/[^\p{L}\p{N}]+/gu, " ").trim().replace(/\bst\b/g, "saint");

const DIVISAO = /\b(al|autonomous|borough|canton|city|county|department|district|division|emirate|governorate|krai|kraj|kray|municipality|oblast|of|okrug|parish|prefecture|province|region|republic|state|territory|the|urban|voivodeship)\b/g;
/** Sem a palavra que diz o tipo do lugar: "Municipality of Bled" e "Bled" são o mesmo. */
const curta = (nome: string) => chave(nome).replace(DIVISAO, " ").replace(/ +/g, " ").trim();

/** Diz de que forma é um nome da base. O nome inteiro vale mais que os outros e o que serve a duas formas não conta. */
export function casador(formas: Forma[]): (nome: string) => Forma | undefined {
  const passos = ([[chave, (f) => [f.n]], [chave, (f) => f.a ?? []], [curta, (f) => [f.n]], [curta, (f) => f.a ?? []]] satisfies [(n: string) => string, (f: Forma) => string[]][]).map(([de, nomes]) => {
    const achados = new Map<string, Forma | undefined>();
    for (const f of formas) for (const c of new Set(nomes(f).map(de))) achados.set(c, achados.has(c) ? undefined : f);
    return { de, achados };
  });
  return (nome) => {
    for (const { de, achados } of passos) {
      const c = de(nome);
      const forma = c && achados.get(c);
      if (forma) return forma;
    }
  };
}

/** Uma linha por lugar, da maior para a menor. A base às vezes escreve o mesmo estado de dois jeitos: vale o mais usado. */
export function linhas(lugares: Lugar[], formas: Forma[]): Linha[] {
  const casar = casador(formas);
  const juntas = new Map<Forma | string, Linha>();
  for (const { nome, total } of lugares.toSorted((a, b) => b.total - a.total)) {
    const forma = casar(nome);
    const linha = juntas.get(forma ?? nome);
    if (linha) {
      linha.nomes.push(nome);
      linha.total += total;
    } else juntas.set(forma ?? nome, { nome, nomes: [nome], total, forma });
  }
  return [...juntas.values()].sort((a, b) => b.total - a.total);
}

export const CORES = 5;
/** O menor total de cada faixa. cor vai de 0, o verde mais claro, a CORES - 1. */
export type Faixa = { de: number; cor: number };

/**
 * Até 5 faixas, cortadas onde a distância entre os totais é maior (quebras naturais de Jenks).
 * Conta com o logaritmo: um país com mil vezes mais que os outros gasta uma faixa e o resto divide as demais.
 */
export function faixas(totais: number[]): Faixa[] {
  const v = [...new Set(totais.filter((t) => t > 0))].sort((a, b) => a - b);
  const k = Math.min(CORES, v.length);
  const soma = [0], quadrado = [0];
  v.forEach((t, i) => {
    soma.push(soma[i]! + Math.log(t));
    quadrado.push(quadrado[i]! + Math.log(t) ** 2);
  });
  const desvio = (i: number, j: number) => quadrado[j]! - quadrado[i]! - (soma[j]! - soma[i]!) ** 2 / (j - i);
  // custo[j]: o menor desvio dos j primeiros totais com as faixas usadas até aqui.
  let custo = v.map((_, i) => desvio(0, i + 1));
  let cortes = v.map(() => [0]);
  for (let usadas = 2; usadas <= k; usadas++) {
    const novoCusto: number[] = [], novosCortes: number[][] = [];
    for (let j = 0; j < v.length; j++) {
      let melhor = Infinity, corte = 0;
      for (let i = usadas - 1; i <= j; i++) {
        const c = custo[i - 1]! + desvio(i, j + 1);
        if (c < melhor) [melhor, corte] = [c, i];
      }
      novoCusto[j] = melhor;
      novosCortes[j] = melhor < Infinity ? [...cortes[corte - 1]!, corte] : [];
    }
    [custo, cortes] = [novoCusto, novosCortes];
  }
  return (cortes.at(-1) ?? []).map((i, n) => ({ de: v[i]!, cor: k === 1 ? CORES - 1 : Math.round((n * (CORES - 1)) / (k - 1)) }));
}

export const corDe = (total: number, faixas: Faixa[]) => faixas.findLast((f) => total >= f.de)?.cor;
