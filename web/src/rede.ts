/** A rede como o painel a guarda: 192.168.1.40/24 é 192.168.1.0/24. O que não é um IP nem uma rede volta como veio. */
export function redeNormal(texto: string): string {
  const cru = texto.trim();
  const [ip = "", mascara] = cru.split("/");
  const v4 = !ip.includes(":");
  const total = v4 ? 32 : 128;
  const bits = mascara === undefined ? total : /^\d+$/.test(mascara) ? Number(mascara) : NaN;
  // O navegador lê e escreve IPv6 na forma curta. Um IPv4 cabe nela depois de ::ffff:.
  const curto = (s: string) => new URL(`http://[${s}]`).hostname.slice(1, -1);
  if (!(bits <= total)) return cru;
  try {
    const [antes = "", depois = ""] = curto(v4 ? `::ffff:${ip}` : mascara === undefined ? ip.replace(/%.*/, "") : ip).split("::").map((p) => p && p.split(":")) as string[][];
    const meio = Array<string>(8 - antes.length - depois.length).fill("0");
    const largura = bits + 128 - total;
    const grupos = [...antes, ...meio, ...depois].map((g, i) => parseInt(g, 16) & (0xffff << (16 - Math.max(0, Math.min(16, largura - 16 * i)))));
    const [a, b] = [grupos[6]!, grupos[7]!];
    if (largura >= 96 && grupos[5] === 0xffff && !grupos.slice(0, 5).some(Boolean)) {
      return [a >> 8, a & 255, b >> 8, b & 255].join(".") + (largura === 128 ? "" : `/${largura - 96}`);
    }
    return curto(grupos.map((g) => g.toString(16)).join(":")) + (largura === 128 ? "" : `/${largura}`);
  } catch {
    return cru;
  }
}
