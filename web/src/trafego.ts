import type { Visita } from "./api";
import { situacaoVisita } from "./formato";

export type Filtro = { erro: boolean; fora: boolean; semRobos: boolean; site: string };
export const SEM_FILTRO: Filtro = { erro: false, fora: false, semRobos: false, site: "" };

/** O mesmo filtro de GET /api/trafego, para as visitas que chegam ao vivo. */
export function passa(v: Visita, f: Filtro, paisDoServidor: string | undefined): boolean {
  if (f.erro && !situacaoVisita(v).ruim) return false;
  if (f.semRobos && v.robo) return false;
  if (f.site && v.site !== f.site) return false;
  return !f.fora || (!!paisDoServidor && !!v.pais && v.pais !== "local" && v.pais !== paisDoServidor);
}

export function rotaTrafego(f: Filtro, antes = ""): string {
  const q = new URLSearchParams();
  if (f.erro) q.set("erro", "1");
  if (f.fora) q.set("fora", "1");
  if (f.semRobos) q.set("sem_robos", "1");
  if (f.site) q.set("site", f.site);
  if (antes) q.set("antes", antes);
  return "/api/trafego" + (q.size ? `?${q}` : "");
}

export const maisNova = (a: Visita, b: Visita | undefined) => !b || (Date.parse(a.hora) - Date.parse(b.hora) || a.id - b.id) > 0;

/** Os dados foram zerados e a numeração recomeçou: a primeira da lista não existe mais. */
export const recomecou = (primeira: Visita | undefined, recentes: Visita[]) => !!primeira &&
  (Math.max(0, ...recentes.map((v) => v.id)) < primeira.id || recentes.some((v) => v.id === primeira.id && v.hora !== primeira.hora));

/** Põe antes da página o que chegou ao vivo depois dela. As duas listas vêm da mais nova para a mais velha. */
export const juntar = (vivas: Visita[], pagina: Visita[]) => [...vivas.filter((v) => maisNova(v, pagina[0])), ...pagina];
