// A areia de cima é a parte do prazo que ainda falta. A altura dela sai da área do vidro.

/** Com o vidro inteiro cheio não se vê a areia: mesmo no começo do prazo sobra um espaço. */
export const CHEIA = 0.86;
export const VIDRO = "M16 12C16 36 36 45 37.6 56C36 67 16 76 16 100H64C64 76 44 67 42.4 56C44 45 64 36 64 12Z";

/** Metade da largura do vidro, de 12 (o topo) a 56 (o gargalo), pela curva de VIDRO. */
export const LARGURAS = (() => {
  const curva = (u: number, [a, b, c, d]: readonly [number, number, number, number]) => (1 - u) ** 3 * a + 3 * u * (1 - u) ** 2 * b + 3 * u * u * (1 - u) * c + u ** 3 * d;
  const larguras = Array<number>(45).fill(0);
  for (let i = 0; i <= 500; i++) larguras[Math.round(curva(i / 500, [12, 36, 45, 56])) - 12] = 40 - curva(i / 500, [16, 16, 36, 37.6]);
  return larguras;
})();

function altura(parte: number, larguras: number[]): number {
  const meta = parte * larguras.reduce((a, b) => a + b, 0);
  let soma = 0;
  let h = 0;
  while (h < larguras.length - 1 && soma < meta) soma += larguras[h++]!;
  return h;
}

/** Quanto cada areia desce no desenho. resta vai de 0 a 100. */
export function niveis(resta: number): { cima: number; baixo: number } {
  const parte = (Math.min(100, Math.max(0, resta)) / 100) * CHEIA;
  return { cima: 44 - altura(parte, LARGURAS.toReversed()), baixo: 40 - altura(CHEIA - parte, LARGURAS) };
}
