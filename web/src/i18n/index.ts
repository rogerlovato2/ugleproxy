import { useSyncExternalStore } from "react";
import servidorDe from "../../idiomas/de.json";
import servidorEl from "../../idiomas/el.json";
import servidorEn from "../../idiomas/en.json";
import servidorEs from "../../idiomas/es.json";
import servidorFr from "../../idiomas/fr.json";
import servidorNl from "../../idiomas/nl.json";
import servidorPl from "../../idiomas/pl.json";
import servidorRu from "../../idiomas/ru.json";
import servidorZh from "../../idiomas/zh.json";
import de from "./de";
import el from "./el";
import en from "./en";
import es from "./es";
import fr from "./fr";
import nl from "./nl";
import pl from "./pl";
import ru from "./ru";
import zh from "./zh";

/** Idiomas do painel. O nome de cada um aparece no próprio idioma no seletor. */
export const IDIOMAS = { pt: "Português", en: "English", es: "Español", fr: "Français", de: "Deutsch", nl: "Nederlands", pl: "Polski", el: "Ελληνικά", ru: "Русский", zh: "简体中文" } as const;
export type Idioma = keyof typeof IDIOMAS;

/** Locale BCP-47 para números e datas (Intl). Sem o h23, a hora em grego viria com "μ.μ.". */
export const LOCALE: Record<Idioma, string> = { pt: "pt-BR", en: "en", es: "es", fr: "fr", de: "de", nl: "nl", pl: "pl", el: "el-u-hc-h23", ru: "ru", zh: "zh-CN" };

// Chave natural: a frase em pt-BR é a chave. pt não precisa de mapa; o que faltar cai no pt.
const DIC: Record<Idioma, Record<string, string>> = { pt: {}, en, es, fr, de, nl, pl, el, ru, zh };

const ehIdioma = (x: unknown): x is Idioma => typeof x === "string" && x in IDIOMAS;

function inicial(): Idioma {
  try {
    const guardado = localStorage.getItem("idioma");
    if (ehIdioma(guardado)) return guardado;
  } catch {
    // Sem localStorage: segue o navegador.
  }
  // Fora do navegador (testes, SSR): a fonte é pt, sem detectar nada.
  if (typeof document === "undefined") return "pt";
  const navegador = navigator.languages ?? [navigator.language];
  for (const l of navegador) {
    const dois = l.slice(0, 2).toLowerCase();
    if (ehIdioma(dois)) return dois;
  }
  // Navegador em um idioma que o painel não tem: inglês.
  return "en";
}

const marcarHtml = () => {
  if (typeof document !== "undefined") document.documentElement.lang = LOCALE[atual].replace(/-u-.*/, "");
};

let atual: Idioma = inicial();
marcarHtml();

const ouvintes = new Set<() => void>();

export const idiomaAtual = (): Idioma => atual;

export function definirIdioma(x: Idioma) {
  if (x === atual) return;
  atual = x;
  try {
    localStorage.setItem("idioma", x);
  } catch {
    // Sem localStorage: vale até fechar a página.
  }
  marcarHtml();
  for (const f of ouvintes) f();
}

/** Assina a troca de idioma. Chamado uma vez no topo da árvore, re-renderiza o painel inteiro. */
export function useIdioma(): Idioma {
  return useSyncExternalStore(
    (f) => {
      ouvintes.add(f);
      return () => ouvintes.delete(f);
    },
    () => atual,
  );
}

/** Traduz a frase em pt-BR para o idioma atual, ou devolve a própria frase. `%s` recebe os argumentos na ordem. */
export function t(pt: string, ...args: (string | number)[]): string {
  const base = atual === "pt" ? pt : (DIC[atual][pt] ?? pt);
  if (args.length === 0) return base;
  let i = 0;
  return base.replace(/%s/g, () => String(args[i++] ?? ""));
}

const SERVIDOR: Record<Idioma, Record<string, string>> = { pt: {}, en: servidorEn, es: servidorEs, fr: servidorFr, de: servidorDe, nl: servidorNl, pl: servidorPl, el: servidorEl, ru: servidorRu, zh: servidorZh };

type Padrao = { exp: RegExp; pt: string; traducao: string; peso: number; soJunta: boolean };
type DoServidor = { frases: Map<string, [pt: string, traducao: string]>; padroes: Padrao[] };
const abertos = new Map<Idioma, DoServidor>();

const minuscula = (s: string) => s.charAt(0).toLowerCase() + s.slice(1);
const maiuscula = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
/** Tira o que o servidor muda na frase: a primeira letra maiúscula e o ponto no fim. */
const normal = (s: string) => minuscula(s.replace(/\.$/, ""));

function expressao(pt: string): RegExp {
  const texto = pt.replace(/\.$/, "").replace(/[\\^$.*+?()[\]{}|]/g, "\\$&").replaceAll("%s", "(.+?)");
  return new RegExp(`^${/^\p{L}/u.test(pt) ? `[${minuscula(pt).charAt(0)}${maiuscula(pt).charAt(0)}]${texto.slice(1)}` : texto}\\.?$`, "s");
}

function abrir(idioma: Idioma): DoServidor {
  let d = abertos.get(idioma);
  if (d) return d;
  const pares = Object.entries(SERVIDOR[idioma]);
  d = {
    frases: new Map(pares.map(([pt, traducao]) => [normal(pt), [pt, traducao]])),
    padroes: pares.filter(([pt]) => pt.includes("%s")).map(([pt, traducao]) => {
      const fixo = pt.replaceAll("%s", "");
      return { exp: expressao(pt), pt, traducao, peso: fixo.length, soJunta: !/\p{L}/u.test(fixo) };
    // Os que só juntam vêm antes: "o certificado de %s" pegaria também o que vem depois dos dois pontos.
    }).sort((a, b) => Number(b.soJunta) - Number(a.soJunta) || b.peso - a.peso || (a.pt < b.pt ? -1 : 1)),
  };
  abertos.set(idioma, d);
  return d;
}

/** O chinês tem o próprio ponto final. */
export const comPonto = (s: string) => (/[.!?。！？]$/.test(s) ? s : s + (atual === "zh" ? "。" : "."));

/** Devolve a maiúscula e o ponto que o texto tinha e a chave não. */
function comoVeio(texto: string, pt: string, traducao: string): string {
  const s = maiuscula(texto) === texto && maiuscula(pt) !== pt ? maiuscula(traducao) : traducao;
  return texto.endsWith(".") ? comPonto(s) : s;
}

/**
 * Traduz um texto que veio do servidor, já montado em pt: acha a frase e traduz também as partes dela.
 * O que não conhece volta igual. internal/idioma faz o mesmo no terminal: mude os dois juntos.
 */
export function doServidor(texto: string): string {
  return atual === "pt" || !texto ? texto : traduzir(texto, new Map());
}

/** prontas: sem ela, um texto de fora com colchetes aninhados levaria tempo exponencial. */
function traduzir(texto: string, prontas: Map<string, string>): string {
  const pronta = prontas.get(texto) ?? achar(texto, prontas);
  prontas.set(texto, pronta);
  return pronta;
}

function achar(texto: string, prontas: Map<string, string>): string {
  const { frases, padroes } = abrir(atual);
  const exata = frases.get(normal(texto));
  if (exata) return comoVeio(texto, ...exata);
  for (const { exp, pt, traducao, soJunta } of padroes) {
    const partes = exp.exec(texto)?.slice(1);
    if (!partes) continue;
    const novas = partes.map((p) => traduzir(p, prontas));
    if (soJunta && novas.every((n, i) => n === partes[i])) continue; // é de fora: nem a pontuação muda
    let i = 0;
    return comoVeio(texto, pt, traducao.replace(/%s/g, () => novas[i++] ?? ""));
  }
  return texto;
}
