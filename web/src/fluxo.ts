// Medidas do caminho das visitas, em pixels.

export type No = { x: number; y: number; w: number; h: number };
export type Faixa = { inicio: number; largura: number; caminho: string; ponto: string };
export type Desenho = { largura: number; altura: number; chegaram: No; proxy: No; destinos: No[]; chegada: number; entrada: string; faixas: Faixa[] };

/** Os cinco com mais visitas. Os outros vêm somados em "Outros". */
export function principais(itens: { nome: string; total: number }[]) {
  const vistos = itens.filter((s) => s.total > 0);
  const resto = vistos.slice(5);
  return resto.length ? [...vistos.slice(0, 5), { nome: "Outros", total: resto.reduce((a, s) => a + s.total, 0) }] : vistos;
}

/** A faixa das visitas de um site, na ordem de principais. Do sexto em diante é a de "Outros". Sem faixa, -1. */
export const faixaDoSite = (itens: { nome: string; total: number }[], site: string) =>
  Math.min(5, itens.filter((s) => s.total > 0).findIndex((s) => s.nome === site));

/** Largura de cada faixa: proporcional ao volume, com no mínimo 2 px quando há visita. */
export function larguras(totais: number[], max: number): number[] {
  const soma = totais.reduce((a, b) => a + b, 0);
  return totais.map((t) => (t > 0 ? Math.max(2, (t / soma) * max) : 0));
}

export function fluxoHorizontal(largura: number, totais: number[], alturas: number[] = []): Desenho {
  const lados = larguras(totais, 52);
  const chegada = lados.reduce((a, b) => a + b, 0);
  const espaco = totais.length > 3 ? 12 : 26;
  const hs = totais.map((_, i) => Math.max(68, alturas[i] ?? 0));
  const pilha = Math.max(0, hs.reduce((a, h) => a + h + espaco, -espaco));
  const altura = Math.max(280, pilha + 24);
  const meio = altura / 2;
  const vao = (largura - 190 - 190 - 254) / 2;
  const proxy = { x: 190 + vao, y: meio - 55, w: 190, h: 110 };
  const x1 = proxy.x + proxy.w;
  const x2 = largura - 254;
  const xm = (x1 + x2) / 2;
  let topo = meio - pilha / 2;
  const destinos = hs.map((h) => {
    const no = { x: x2, y: topo, w: 254, h };
    topo += h + espaco;
    return no;
  });
  let y = meio - chegada / 2;
  const faixas = lados.map((w, i) => {
    const inicio = y + w / 2;
    y += w;
    const cy = destinos[i]!.y + destinos[i]!.h / 2;
    const curva = `C${xm} ${inicio} ${xm} ${cy} ${x2} ${cy}`;
    return { inicio, largura: w, caminho: `M${x1} ${inicio}${curva}`, ponto: `M190 ${inicio}H${x1}${curva}` };
  });
  return {
    largura, altura, proxy, destinos, faixas, chegada,
    chegaram: { x: 0, y: meio - 55, w: 190, h: 110 },
    entrada: `M190 ${meio}H${proxy.x}`,
  };
}

/** No celular: um tronco à esquerda, com uma saída para cada destino. */
export function fluxoVertical(largura: number, totais: number[], alturas: number[] = []): Desenho {
  const lados = larguras(totais, 36);
  const chegada = lados.reduce((a, b) => a + b, 0);
  const proxy = { x: 0, y: 132, w: largura, h: 96 };
  const saida = proxy.y + proxy.h;
  const calha = 76;
  let y = saida + 28;
  const destinos = totais.map((_, i) => {
    const no = { x: calha, y, w: largura - calha, h: Math.max(64, alturas[i] ?? 0) };
    y += no.h + 12;
    return no;
  });
  // O primeiro destino fica com a faixa da direita: assim nenhuma cruza a outra.
  let x = 16 + chegada;
  const faixas = lados.map((w, i) => {
    const inicio = x - w / 2;
    x -= w;
    const cy = destinos[i]!.y + destinos[i]!.h / 2;
    const curva = `V${cy - 24}Q${inicio} ${cy} ${inicio + 24} ${cy}H${calha}`;
    return { inicio, largura: w, caminho: `M${inicio} ${saida}${curva}`, ponto: `M${inicio} 96${curva}` };
  });
  return {
    largura, altura: totais.length ? y - 12 : saida, proxy, destinos, faixas, chegada,
    chegaram: { x: 0, y: 0, w: largura, h: 96 },
    entrada: `M${16 + chegada / 2} 96V${proxy.y}`,
  };
}
