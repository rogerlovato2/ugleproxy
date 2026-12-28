import { type ReactNode, useEffect, useRef } from "react";
import { type Conta, PAPEIS } from "../api";
import { type Tema, useTelaEstreita, useTema } from "../ganchos";
import { IDIOMAS, type Idioma, definirIdioma, t, useIdioma } from "../i18n";
import { podeAbrir, type Tela } from "../rota";
import { Ir } from "./basicos";

const Desenho = ({ children }: { children: ReactNode }) => (
  <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{children}</svg>
);

export const Logo = () => (
  <div className="logo">
    <svg width="26" height="26" viewBox="0 0 26 26" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" aria-hidden="true"><path d="M4 5v7a9 9 0 0 0 18 0V5" /><path d="M13 4v8" /></svg>
    <span>ugleproxy</span>
  </div>
);

const temas: [Tema, string, ReactNode][] = [
  ["light", "Tema claro", <><circle cx="12" cy="12" r="4" /><path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4" /></>],
  ["dark", "Tema escuro", <path d="M20.5 14.2A8.5 8.5 0 0 1 9.8 3.5a8.5 8.5 0 1 0 10.7 10.7Z" />],
  ["sistema", "Igual ao computador", <><rect x="3" y="4" width="18" height="12" rx="2" /><path d="M8.5 20.5h7M12 16v4.5" /></>],
];

export function Idiomas() {
  const idioma = useIdioma();
  return (
    <label className="idiomas">
      <Desenho><circle cx="12" cy="12" r="9" /><path d="M3 12h18M12 3a15 15 0 0 1 0 18 15 15 0 0 1 0-18" /></Desenho>
      <select aria-label={t("Idioma")} value={idioma} onChange={(e) => definirIdioma(e.target.value as Idioma)}>
        {Object.entries(IDIOMAS).map(([codigo, nome]) => <option key={codigo} value={codigo}>{nome}</option>)}
      </select>
    </label>
  );
}

export function Temas() {
  const { tema, escolher } = useTema();
  return (
    <div className="temas" role="group" aria-label={t("Tema")}>
      {temas.map(([nome, rotulo, desenho]) => (
        <button key={nome} type="button" aria-label={t(rotulo)} title={t(rotulo)} aria-pressed={tema === nome} onClick={() => escolher(nome)}><Desenho>{desenho}</Desenho></button>
      ))}
    </div>
  );
}

const NOMES: [Tela, string][] = [["painel", "Painel"], ["sites", "Sites"], ["trafego", "Tráfego"], ["usuarios", "Usuários"], ["certificados", "Certificados"], ["configuracoes", "Configurações"]];

export function Menu({ conta, tela, sair }: { conta: Conta; tela: Tela; sair: () => void }) {
  // O Tab segue a ordem do HTML: na barra do celular, tema e Sair vêm antes das telas.
  const estreita = useTelaEstreita();
  const nav = useRef<HTMLElement>(null);
  // No celular as telas rolam de lado: a atual nunca fica escondida.
  useEffect(() => {
    const [n, atual] = [nav.current!, nav.current!.querySelector<HTMLElement>("[aria-current]")!];
    n.scrollLeft = atual.offsetLeft - (n.clientWidth - atual.offsetWidth) / 2;
  }, [tela, estreita]);
  const telas = (
    <nav key="telas" ref={nav} aria-label={t("Principal")}>
      {NOMES.filter(([nome]) => podeAbrir(conta.papel, nome)).flatMap(([nome, texto]) => [
        nome === "usuarios" && <span key="grupo">{t("Administração")}</span>,
        <Ir key={nome} para={nome === "painel" ? "/" : `/${nome}`} aria-current={nome === tela ? "page" : undefined}>{t(texto)}</Ir>,
      ])}
    </nav>
  );
  const eu = (
    <div key="eu" className="eu">
      {estreita && <><Idiomas /><Temas /></>}
      <div className="quem"><b>{conta.nome}</b><small>{t(PAPEIS[conta.papel])}</small></div>
      <button type="button" className="sair" aria-label={t("Sair")} title={t("Sair")} onClick={sair}>
        <Desenho><path d="M3 21h18M6 21V4.5A1.5 1.5 0 0 1 7.5 3H11" /><path d="M11 3.2v17.8l7-2.2V5.2Z" /><path d="M14 11.5v1.2" /></Desenho>
      </button>
      {!estreita && <><Idiomas /><Temas /></>}
    </div>
  );
  return <header className="menu"><Logo />{estreita ? [eu, telas] : [telas, eu]}</header>;
}
