import { useSyncExternalStore } from "react";
import type { Papel } from "./api";

const TELAS = ["painel", "sites", "trafego", "usuarios", "certificados", "configuracoes"] as const;
export type Tela = (typeof TELAS)[number];

/** /ajustes é o endereço antigo de Configurações, que alguém pode ter guardado. */
export const telaDe = (caminho: string): Tela => caminho === "/ajustes" ? "configuracoes" : TELAS.find((t) => caminho === `/${t}`) ?? "painel";

/** Só esconde: quem protege é o painel, em cada rota. */
export const podeAbrir = (papel: Papel, tela: Tela) =>
  papel === "administrador" || ["painel", "trafego", "configuracoes"].includes(tela) || (papel === "gestor" && tela === "sites");

export function navegar(caminho: string, trocar = false) {
  history[trocar ? "replaceState" : "pushState"](null, "", caminho);
  dispatchEvent(new PopStateEvent("popstate"));
  scrollTo(0, 0);
}

// Não lê location a cada desenho: enquanto a Janela desfaz um Voltar, o endereço é por um instante o de outra tela.
let caminho = "";
let janela: (() => boolean) | null = null;

/** A janela aberta decide antes de a tela trocar: segurar devolve true para o Voltar do navegador não valer. */
export function aoVoltar(segurar: () => boolean) {
  janela = segurar;
  return () => {
    if (janela === segurar) janela = null;
  };
}

function ouvir(mudou: () => void) {
  const aoMudar = (e: PopStateEvent) => {
    // navegar() avisa com um evento próprio, que não passa pela janela.
    if (e.isTrusted && janela?.()) return;
    caminho = location.pathname;
    mudou();
  };
  addEventListener("popstate", aoMudar);
  return () => removeEventListener("popstate", aoMudar);
}

export const useCaminho = () => useSyncExternalStore(ouvir, () => (caminho ||= location.pathname));
