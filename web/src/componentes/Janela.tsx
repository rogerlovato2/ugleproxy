import { createContext, type ReactNode, useContext, useEffectEvent, useId, useLayoutEffect, useRef, useState } from "react";
import type { ErroApi } from "../api";
import { useAvisoAoSair, useEnvio, useNaTela } from "../ganchos";
import { t } from "../i18n";
import { aoVoltar } from "../rota";
import { AvisoErro } from "./basicos";

const TentarFechar = createContext(() => {});

type Props = {
  titulo: ReactNode;
  fechar: () => void;
  /** No lugar de fechar, quando o Voltar do navegador troca de tela: fecha também o que abriu esta. */
  aoSair?: () => void;
  /** Não fecha: esconderia o fim de algo já pedido. */
  presa?: boolean;
  /** O que foi digitado continua guardado depois de fechar. */
  guarda?: boolean;
  /** Pergunta sempre antes de fechar: o que está na tela não aparece de novo. */
  perda?: string;
  /** Fechar volta à janela anterior, que guarda o que mudou: o Voltar do navegador faz o mesmo. */
  passo?: boolean;
  children: ReactNode;
};

/** Janela por cima da tela. Fechar ou usar o Voltar do navegador com algo digitado pergunta antes. */
export function Janela({ titulo, fechar, aoSair = fechar, presa, guarda, perda, passo, children }: Props) {
  const naTela = useNaTela();
  const dialogo = useRef<HTMLDialogElement>(null);
  const id = useId();
  const mexeu = useRef(false);
  const antes = useRef<HTMLElement | null>(null);
  const [perguntando, setPerguntando] = useState(false);
  // Layout: a limpeza roda com a janela ainda na página. close() devolve o foco para quem abriu.
  useLayoutEffect(() => {
    const d = dialogo.current!;
    d.showModal();
    d.querySelector("h2")!.focus();
    return () => {
      d.close();
      // Quem abriu pode ter saído da tela junto.
      setTimeout(() => { if (document.activeElement === document.body) document.querySelector("h1")?.focus({ preventScroll: true }); });
    };
  }, []);
  useLayoutEffect(() => {
    if (perguntando) dialogo.current!.querySelector("h2")!.focus();
    else antes.current?.focus();
  }, [perguntando]);

  const temPerda = () => !!(presa || perda || (!guarda && mexeu.current));
  const tentar = () => {
    if (presa) return;
    if (perguntando) return setPerguntando(false);
    if (!temPerda()) return fechar();
    antes.current = document.activeElement as HTMLElement;
    setPerguntando(true);
  };
  useAvisoAoSair(() => temPerda() || !!passo);
  const segurar = useEffectEvent((entrada: string | undefined, endereco: string) => {
    // É a volta que a própria janela pediu.
    if (entrada && navigation.currentEntry?.key === entrada) return false;
    if (!temPerda() && !passo) {
      aoSair();
      return false;
    }
    if (entrada) {
      const volta = navigation.traverseTo(entrada);
      // Outro Voltar no meio interrompe esta volta e pede a dele.
      volta.committed?.catch(() => {});
      // A janela anterior só abre depois da volta: antes, guardaria a entrada errada.
      volta.finished?.then(() => { if (passo && naTela.current) fechar(); }, () => {});
      if (passo) return true;
    } else history.pushState(null, "", endereco); // navegador sem a Navigation API
    if (!perguntando) tentar();
    return true;
  });
  useLayoutEffect(() => {
    const [entrada, endereco] = [window.navigation?.currentEntry?.key, location.pathname];
    return aoVoltar(() => segurar(entrada, endereco));
  }, []);
  return (
    <dialog ref={dialogo} aria-labelledby={id} onInput={(e) => { if ((e.target as HTMLInputElement).type !== "radio") mexeu.current = true; }} onCancel={(e) => { e.preventDefault(); tentar(); }}
      // O navegador fecha à força no segundo Escape seguido, sem perguntar.
      onClose={() => { if (naTela.current) { dialogo.current!.showModal(); tentar(); } }}>
      <h2 id={id} tabIndex={-1}>{perguntando ? t("Fechar mesmo assim?") : titulo}</h2>
      {perguntando && (
        <>
          <p className="abertura">{perda ?? t("O que você digitou se perde.")}</p>
          <div className="rodape">
            <button type="button" className="botao" onClick={() => setPerguntando(false)}>{t("Voltar")}</button>
            <button type="button" className="botao perigo" onClick={fechar}>{t("Fechar e perder")}</button>
          </div>
        </>
      )}
      <div hidden={perguntando}><TentarFechar value={tentar}>{children}</TentarFechar></div>
    </dialog>
  );
}

/** Fecha como o Esc: com algo digitado, pergunta antes. */
export function Fechar({ children = t("Cancelar"), ocupado }: { children?: ReactNode; ocupado?: boolean }) {
  const tentar = useContext(TentarFechar);
  return <button type="button" className="botao" aria-disabled={ocupado} onClick={tentar}>{children}</button>;
}

type Confirmar<R> = { titulo: ReactNode; children: ReactNode; botao: string; esperando: string; perigo?: boolean; presa?: boolean; fechar: () => void; fazer: () => Promise<R>; depois: (r: R) => void };

/** Pergunta antes de fazer algo que muda ou apaga. */
export function Confirmar<R>({ titulo, children, botao, esperando, perigo, presa, fechar, fazer, depois }: Confirmar<R>) {
  const { ocupado, erro, enviar } = useEnvio();
  return (
    <Janela titulo={titulo} fechar={fechar} presa={presa && ocupado}>
      <div className="abertura">{children}</div>
      <Fim erro={erro}>
        <Fechar ocupado={presa && ocupado} />
        <button type="button" className={`botao ${perigo ? "perigo" : "forte"}`} aria-disabled={ocupado} onClick={() => enviar(fazer, depois)}>{ocupado ? esperando : botao}</button>
      </Fim>
    </Janela>
  );
}

/** Fim de uma janela: o erro e os botões. */
export const Fim = ({ erro, children }: { erro?: ErroApi | null; children: ReactNode }) => <><AvisoErro erro={erro} /><div className="rodape">{children}</div></>;
