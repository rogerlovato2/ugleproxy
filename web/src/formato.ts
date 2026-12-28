import type { Visita } from "./api";

export const numero = (n: number) => n.toLocaleString("pt-BR");

export const contar = (n: number, um: string, varios: string) => `${numero(n)} ${n === 1 ? um : varios}`;

export function frase(s: string): string {
  if (!s) return "";
  const inicio = s.charAt(0).toUpperCase() + s.slice(1);
  return /[.!?]$/.test(inicio) ? inicio : inicio + ".";
}

/** Caractere de controle ou que muda a ordem do texto aparece como código: quem visita escolhe o caminho. */
export const visivel = (s: string) =>
  s.replace(/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/gu, (c) => `[U+${c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, "0")}]`);

const PAISES = new Intl.DisplayNames("pt-BR", { type: "region" });
export const nomePais = (codigo: string) => (codigo === "local" ? "Rede local" : (/^[A-Z]{2}$/.test(codigo) && PAISES.of(codigo)) || "Desconhecido");

/**
 * A bandeira de um país que nomePais conhece, ou vazio.
 * shortcut: o Windows mostra as duas letras no lugar do desenho, trocar por imagens se isso incomodar.
 */
export const bandeira = (codigo: string) =>
  /^[A-Z]{2}$/.test(codigo) && codigo !== "ZZ" && PAISES.of(codigo) !== codigo
    ? String.fromCodePoint(...[...codigo].map((c) => 0x1f1e6 + c.charCodeAt(0) - 65)) : "";

/** Os nomes como o painel manda. A base não traz as siglas. */
const SIGLAS = new Map(Object.entries({
  Acre: "AC", Alagoas: "AL", Amapá: "AP", Amazonas: "AM", Bahia: "BA", Ceará: "CE", "Distrito Federal": "DF", "Espírito Santo": "ES", Goiás: "GO",
  Maranhão: "MA", "Mato Grosso": "MT", "Mato Grosso do Sul": "MS", "Minas Gerais": "MG", Pará: "PA", Paraíba: "PB", Paraná: "PR", Pernambuco: "PE", Piauí: "PI",
  "Rio de Janeiro": "RJ", "Rio Grande do Norte": "RN", "Rio Grande do Sul": "RS", Rondônia: "RO", Roraima: "RR", "Santa Catarina": "SC", "São Paulo": "SP", Sergipe: "SE", Tocantins: "TO",
}));

/** O que se sabe do lugar, sem o país: a sigla no Brasil, o nome por extenso fora. Fora, um nome igual ao da cidade não se repete. */
export const cidadeEEstado = ({ pais, cidade, estado }: Pick<Visita, "pais" | "cidade" | "estado">) =>
  [cidade, (pais === "BR" && SIGLAS.get(estado)) || (estado === cidade ? "" : estado)].filter(Boolean);

/** Arredonda para baixo: com uma falha sequer, não diz 100%. */
export const porcento = (parte: number, total: number) =>
  (Math.floor((parte * 1000) / total) / 10).toLocaleString("pt-BR") + "%";

export const diasAte = (data: string, agora = new Date()) => Math.floor((Date.parse(data) - agora.getTime()) / 86_400_000);

export const horario = (data: string | Date) => new Date(data).toLocaleTimeString("pt-BR");
export const horaMinuto = (data: Date) => data.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
export const dataCurta = (data: string) => new Date(data).toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit", year: "numeric" });


/** "hoje às 14:03", "ontem às 18:22", "25 de dezembro às 10:41". agora e fuso só mudam nos testes. */
export function quando(data: string, agora = new Date(), fuso?: string): string {
  const d = new Date(data);
  const dia = (x: Date) => x.toLocaleDateString("pt-BR", { timeZone: fuso });
  const hora = d.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit", timeZone: fuso });
  if (dia(d) === dia(agora)) return `hoje às ${hora}`;
  if (dia(d) === dia(new Date(agora.getTime() - 86_400_000))) return `ontem às ${hora}`;
  return `${dataLonga(data, agora, fuso)} às ${hora}`;
}
export function dataLonga(data: string | number, agora = new Date(), fuso?: string): string {
  const ano = (x: Date) => x.toLocaleDateString("pt-BR", { year: "numeric", timeZone: fuso });
  const d = new Date(data);
  return d.toLocaleDateString("pt-BR", { day: "numeric", month: "long", year: ano(d) === ano(agora) ? undefined : "numeric", timeZone: fuso });
}

export function tamanho(bytes: number): string {
  const mega = bytes >= 1_000_000;
  return `${(bytes / (mega ? 1_000_000 : 1000)).toLocaleString("pt-BR", { maximumFractionDigits: 1 })} ${mega ? "MB" : "kB"}`;
}

/** O painel renova sozinho quando falta um terço da validade. */
export const renovaEm = (inicio: string, fim: string) => Date.parse(fim) - (Date.parse(fim) - Date.parse(inicio)) / 3;

/** O asterisco vale por um nível só, como nos navegadores e no painel. */
export const atende = (nomes: string[], endereco: string) => nomes.includes(endereco) || nomes.includes(`*.${endereco.split(".").slice(1).join(".")}`);

/** O que falta para a senha servir. Vazio quando já serve. */
export function faltaNaSenha(senha: string): string | undefined {
  const falta = 12 - [...senha].length;
  if (falta === 12) return "Escolha uma senha.";
  return falta > 0 ? `Faltam ${falta} para chegar a 12 caracteres.` : undefined;
}

export type Hora = { rotulo: string; dia: string; total: number };

/** O último total é o da hora que começa em ultima. fuso só muda nos testes. */
export function horasDoResumo(ultima: string, totais: number[], fuso?: string): Hora[] {
  const fim = Date.parse(ultima);
  return totais.map((total, i) => {
    const inicio = new Date(fim - (totais.length - 1 - i) * 3_600_000);
    const [h, m] = inicio.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit", timeZone: fuso }).split(":");
    const dia = inicio.toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit", timeZone: fuso });
    return { rotulo: m === "00" ? `${Number(h)}h` : `${h}:${m}`, dia, total };
  });
}

/** ruim é só a falha que o Painel conta e o filtro Com erro mostra: de 500 para cima, sem a pausa. */
export function situacaoVisita({ status, pausa }: Pick<Visita, "status" | "pausa">): { texto: string; ruim: boolean } {
  if (pausa) return { texto: "Em pausa", ruim: false };
  if (status >= 500) return { texto: "Com erro", ruim: true };
  if (status === 499) return { texto: "Interrompido", ruim: false }; // o nginx usa 499 quando o visitante desiste
  if (status === 404 || status === 410) return { texto: "Não encontrado", ruim: false };
  if (status >= 400) return { texto: "Recusado", ruim: false };
  if (status >= 300 && status !== 304) return { texto: "Redirecionado", ruim: false };
  return { texto: "Atendido", ruim: false };
}

/** Só devolve um link https que aponta para o próprio endereço do site. */
export function linkDoSite(url: string, endereco: string): string | null {
  const u = URL.parse(url);
  return u && u.protocol === "https:" && u.hostname === endereco && !u.username && !u.password ? u.href : null;
}

/** Interpreta um valor guardado no navegador: devolve o inicial quando falta, não é JSON válido
 * ou `valido` o rejeita (período que saiu da lista, tipo trocado). */
export function interpretarLembrado<T>(guardado: string | null, inicial: T, valido?: (v: T) => boolean): T {
  if (guardado === null) return inicial;
  try {
    const v = JSON.parse(guardado) as T;
    return !valido || valido(v) ? v : inicial;
  } catch {
    return inicial;
  }
}
