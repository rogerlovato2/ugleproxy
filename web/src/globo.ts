import { TERRA } from "./terra";

// Contas do globo, sem desenho. Um vetor é um ponto na superfície de uma esfera de raio 1.

export type Vetor = [x: number, y: number, z: number];
export type Camera = { lat: number; lon: number; x: number; y: number; raio: number };
export type Arco = { de: Vetor; ruim: boolean; em: number };
/** De onde uma visita veio, já na tela. */
export type Origem = { nome: string; em: Vetor; forca: number; apontado?: boolean };
export type Nome = { texto: string; x: number; y: number; forca: number };

/** Quanto dura um arco, em milissegundos. */
export const DURACAO = 3600;
/** Quanto o nome do lugar fica, em milissegundos. O último segundo é para se apagar. */
export const DURACAO_NOME = 8000;
export const APAGAR_NOME = 1000;
export const MAX_ARCOS = 20;

const GRAU = Math.PI / 180;

export const vetor = (lat: number, lon: number): Vetor => [
  Math.cos(lat * GRAU) * Math.cos(lon * GRAU),
  Math.cos(lat * GRAU) * Math.sin(lon * GRAU),
  Math.sin(lat * GRAU),
];

export const PONTOS = TERRA.flatMap((linha, i) =>
  [...linha].flatMap((c, j) => (c === "#" ? [vetor(-82 + 2.1 * i, -180 + (360 * (j + 0.5)) / linha.length)] : [])));

/** Leva um ponto para a tela. O terceiro número é a profundidade: positiva no lado que se vê. */
export function projetor({ lat, lon, x, y, raio }: Camera) {
  const [cosLon, senLon, cosLat, senLat] = [Math.cos(lon * GRAU), Math.sin(lon * GRAU), Math.cos(lat * GRAU), Math.sin(lat * GRAU)];
  return ([a, b, c]: Vetor): Vetor => {
    const frente = a * cosLon + b * senLon;
    return [x + (b * cosLon - a * senLon) * raio, y - (c * cosLat - frente * senLat) * raio, frente * cosLat + c * senLat];
  };
}

/** O caminho mais curto de um ponto a outro, erguido no meio. Recebe de 0 a 1. */
export function caminhoDoArco(de: Vetor, ate: Vetor): (u: number) => Vetor {
  const produto = (v: Vetor) => v[0] * ate[0] + v[1] * ate[1] + v[2] * ate[2];
  let inicio = de;
  if (produto(de) < -0.9999) {
    // Do outro lado do mundo todo caminho tem o mesmo tamanho: um empurrão pequeno escolhe um.
    const menor = de.reduce((m, n, i) => (Math.abs(n) < Math.abs(de[m]!) ? i : m), 0);
    inicio = de.map((n, i) => (i === menor ? n + 0.03 : n)) as Vetor;
    const tamanho = Math.hypot(...inicio);
    inicio = inicio.map((n) => n / tamanho) as Vetor;
  }
  const angulo = Math.acos(Math.min(1, produto(inicio))) || 0.01;
  const altura = 0.32 * Math.min(1, angulo);
  return (u) => {
    const a = Math.sin((1 - u) * angulo) / Math.sin(angulo);
    const b = Math.sin(u * angulo) / Math.sin(angulo);
    const alto = 1 + altura * Math.sin(Math.PI * u);
    return inicio.map((n, i) => (n * a + ate[i]! * b) * alto) as Vetor;
  };
}

/** Que parte do arco aparece em cada idade: ele cresce até o servidor, encolhe atrás e some. */
export function trecho(idade: number) {
  const k = idade / DURACAO;
  return { inicio: Math.max(0, k * 2 - 1), fim: Math.min(1, k * 2), forca: k < 0.7 ? 1 : Math.max(0, (1 - k) / 0.3) };
}

/** Tira os arcos terminados e soma o novo, se ainda couber. */
export function lancar(arcos: Arco[], novo: Arco, agora: number): Arco[] {
  const vivos = arcos.filter((a) => agora - a.em < DURACAO);
  return vivos.length < MAX_ARCOS ? [...vivos, novo] : vivos;
}

export const forcaDoNome = (idade: number) => Math.max(0, Math.min(1, (DURACAO_NOME - idade) / APAGAR_NOME));

/** O índice do lugar visível mais perto de um ponto da tela, ou -1. No empate, o mais novo. */
export function maisProximo(lugares: Vetor[], x: number, y: number, raio: number): number {
  let achado = -1;
  let menor = raio;
  lugares.forEach(([a, b, z], i) => {
    const distancia = Math.hypot(a - x, b - y);
    if (z <= 0 || distancia > menor) return;
    menor = distancia;
    achado = i;
  });
  return achado;
}

/** Letras como se veem: uma bandeira são dois caracteres e não pode ser cortada ao meio. */
const LETRAS = new Intl.Segmenter("pt-BR");

/** O nome inteiro, ou o começo dele com reticências. Vazio quando não cabe nem uma letra. */
function encurtar(nome: string, espaco: number, medir: (s: string) => number): string {
  if (medir(nome) <= espaco) return nome;
  let curto = "";
  let comeco = "";
  for (const { segment } of LETRAS.segment(nome)) {
    comeco += segment;
    if (medir(comeco + "…") > espaco) break;
    curto = comeco;
  }
  return curto && curto.trimEnd() + "…";
}

/**
 * Onde escrever o nome de cada origem, da mais antiga para a mais nova. x é o começo do texto e y,
 * o meio dele. O mais novo escolhe primeiro: quem encostaria nele ou no servidor
 * fica sem nome, assim como outra visita do mesmo ponto. O apontado vem antes de todos e, quando
 * inteiro só cabe sobre o servidor, fica ali.
 */
export function porNomes(origens: Origem[], servidor: Vetor | null, largura: number, medir: (s: string) => number): Nome[] {
  const [borda, afastado, linha] = [4, 12, 18];
  const nomes: (Nome & { fim: number; ponto: number })[] = [];
  const cobreServidor = (x: number, fim: number, y: number) =>
    !!servidor && servidor[2] > 0 && x - 2 < servidor[0] + 6 && fim + 2 > servidor[0] - 6 && Math.abs(y - servidor[1]) < linha / 2 + 6;
  const ordem = origens.toReversed().sort((o, p) => Number(!!p.apontado) - Number(!!o.apontado));
  for (const { nome, em: [a, y, z], forca, apontado } of ordem) {
    if (z <= 0 || nomes.some((n) => Math.hypot(a - n.ponto, y - n.y) < 1)) continue;
    const todos = [largura - borda - a - afastado, a - afastado - borda].map((espaco, i) => {
      const texto = encurtar(nome, espaco, medir);
      const tamanho = medir(texto);
      const x = i ? a - afastado - tamanho : a + afastado;
      return { texto, x, fim: x + tamanho, espaco };
    }).filter((l) => l.texto);
    const livres = todos.filter((l) => !cobreServidor(l.x, l.fim, y));
    const inteiro = (l: { texto: string }) => l.texto === nome;
    const lados = apontado && !livres.some(inteiro) && (!livres.length || todos.some(inteiro)) ? todos : livres;
    const lado = lados.find(inteiro) ?? lados.sort((l, m) => m.espaco - l.espaco)[0];
    if (!lado || nomes.some((n) => lado.x < n.fim + 4 && lado.fim + 4 > n.x && Math.abs(y - n.y) < linha)) continue;
    nomes.push({ texto: lado.texto, x: lado.x, fim: lado.fim, ponto: a, y, forca });
  }
  return nomes.map(({ texto, x, y, forca }) => ({ texto, x, y, forca }));
}
