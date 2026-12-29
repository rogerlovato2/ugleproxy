import { Fragment, type InputHTMLAttributes, type MouseEvent, type ReactNode, type RefObject, type SelectHTMLAttributes, useEffect, useId, useRef, useState } from "react";
import type { Causa, ErroApi } from "../api";
import { bandeira, frase, horaMinuto } from "../formato";
import { doServidor, idiomaAtual, t } from "../i18n";
import { navegar } from "../rota";

/** Título da tela. Recebe o foco quando a tela muda, para o leitor de tela anunciar. */
export function Titulo({ children, aba }: { children: ReactNode; aba: string }) {
  const h1 = useRef<HTMLHeadingElement>(null);
  useEffect(() => h1.current?.focus({ preventScroll: true }), []);
  useEffect(() => {
    document.title = `${aba} | ugleproxy`;
  }, [aba]);
  return <h1 ref={h1} tabIndex={-1}>{children}</h1>;
}

/** Link interno: abre sem recarregar e ainda aceita abrir em outra aba. */
export function Ir({ para, ...resto }: { para: string; className?: string; children: ReactNode; "aria-current"?: "page" }) {
  const clicar = (e: MouseEvent) => {
    if (e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    navegar(para);
  };
  return <a href={para} onClick={clicar} {...resto} />;
}

const desenhos = {
  ok: "m4 10.5 4 4 8-9",
  alerta: "M10 4.5v7M10 15.4v.1",
  erro: "m5.5 5.5 9 9M14.5 5.5l-9 9",
  espera: "M6 10h8",
  editar: "m4 16 .9-3.7 8.5-8.5a1.6 1.6 0 0 1 2.3 0l.5.5a1.6 1.6 0 0 1 0 2.3l-8.5 8.5zM11.6 5.6l2.8 2.8",
  pausar: "M7 4.5v11M13 4.5v11",
  continuar: "M6.5 4.5v11l9-5.5z",
};
export type TipoIcone = keyof typeof desenhos | "andamento";

export function Icone({ tipo }: { tipo: TipoIcone }) {
  if (tipo === "andamento") return <span className="giro" aria-hidden="true" />;
  return (
    <svg className={`icone ${tipo}`} width="20" height="20" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={desenhos[tipo]} />
    </svg>
  );
}

/** O que vem antes do nome do país: a bandeira ou, na rede local, um switch de rede. Desconhecido não tem nada. */
export const Bandeira = ({ pais }: { pais: string }) => pais !== "local" ? bandeira(pais) : (
  <svg width="19" height="12" viewBox="0 0 19 12" fill="none" stroke="currentColor"><rect x=".5" y="1.5" width="18" height="9" rx="1.5" /><path d="M3.5 8.5v-3h2v3zM8.5 8.5v-3h2v3zM13.5 8.5v-3h2v3z" /></svg>
);

export function Aviso({ tipo, children }: { tipo: "ok" | "alerta" | "erro" | "andamento"; children: ReactNode }) {
  return (
    <div className={`aviso ${tipo}`}>
      <Icone tipo={tipo} />
      <div>{children}</div>
    </div>
  );
}

/** O que aconteceu, o que fazer e, em segundo plano, o detalhe técnico. titulo resume o caso antes da causa. */
export function TextoCausa({ causa, titulo }: { causa: Causa; titulo?: string }) {
  return (
    <>
      <strong>{titulo ?? frase(causa.erro)}</strong> {titulo && frase(causa.erro)} {frase(causa.acao)}
      {causa.detalhe && (
        <details className="detalhe">
          <summary>{t("Detalhe técnico")}</summary>
          <p>{doServidor(causa.detalhe)}</p>
        </details>
      )}
    </>
  );
}

export function AvisoErro({ erro }: { erro?: ErroApi | null }) {
  return <div role="alert">{erro && <Aviso tipo="erro"><TextoCausa causa={erro.causa} /></Aviso>}</div>;
}

/** Aparece quando a atualização falhou e a tela mostra dados antigos. */
export function SemAtualizar({ erro, em }: { erro?: ErroApi; em?: Date }) {
  return (
    <div role="status">
      {erro && em && (
        <Aviso tipo="alerta">
          <strong>{frase(erro.causa.erro)}</strong> {t("Os dados abaixo são das %s. Esta tela tenta de novo sozinha.", horaMinuto(em))}
        </Aviso>
      )}
    </div>
  );
}

/** Primeira carga que falhou: nada para mostrar além da causa. */
export function FalhaDeCarga({ erro, tentar }: { erro: ErroApi; tentar: () => void }) {
  return (
    <div className="painel vazio" role="alert">
      <Titulo aba={t("Erro")}>{frase(erro.causa.erro)}</Titulo>
      <p className="fraco">{frase(erro.causa.acao)}</p>
      <button type="button" className="botao" onClick={tentar}>{t("Tentar de novo")}</button>
    </div>
  );
}

type CampoProps = InputHTMLAttributes<HTMLInputElement> & { rotulo: string; dica?: ReactNode; erro?: string };

export function Campo({ rotulo, dica, erro, ...input }: CampoProps) {
  const id = useId();
  return (
    <div className="campo">
      <label htmlFor={id}>{rotulo}</label>
      <input id={id} aria-invalid={erro ? true : undefined} aria-describedby={`${id}-dica ${id}-erro`} spellCheck={false} autoCapitalize="none" autoCorrect="off" {...input} />
      <div className="erro-campo" id={`${id}-erro`} role="alert">{erro}</div>
      <div className="dica" id={`${id}-dica`}>{dica}</div>
    </div>
  );
}

/** O campo de um formulário pelo nome. */
export const campoDe = (form: HTMLFormElement, nome: string) => form.elements.namedItem(nome) as HTMLInputElement;

type SelecaoProps = SelectHTMLAttributes<HTMLSelectElement> & { rotulo: string; dica?: ReactNode };
export function Selecao({ rotulo, dica, ...select }: SelecaoProps) {
  const id = useId();
  return (
    <div className="campo">
      <label htmlFor={id}>{rotulo}</label>
      <select id={id} aria-describedby={`${id}-dica`} {...select} />
      <div className="dica" id={`${id}-dica`}>{dica}</div>
    </div>
  );
}

/** Endereço comprido quebra a linha depois de um ponto ou de uma barra, não no meio da palavra. */
export const Quebravel = ({ texto }: { texto: string }) => texto.split(/(?<=[./])/).map((parte, i) => <Fragment key={i}>{parte}<wbr /></Fragment>);

/** Copia o valor. Sem acesso à área de transferência, seleciona o texto que está em alvo. */
export function BotaoCopiar({ nome, valor, alvo }: { nome: string; valor: string; alvo: RefObject<HTMLElement | null> }) {
  const [aviso, setAviso] = useState("");
  useEffect(() => {
    if (!aviso) return;
    const relogio = setTimeout(() => setAviso(""), 3000);
    return () => clearTimeout(relogio);
  }, [aviso]);
  const copiar = async () => {
    try {
      await navigator.clipboard.writeText(valor);
      setAviso(t("Copiado"));
    } catch {
      getSelection()?.selectAllChildren(alvo.current!);
      setAviso(t("Selecionado"));
    }
  };
  return (
    <>
      <button type="button" className="botao pequeno" onClick={copiar} aria-label={t("Copiar %s", nome.toLowerCase())}>{aviso || t("Copiar")}</button>
      <span className="so-leitor" role="status">{aviso && `${nome}: ${aviso.toLowerCase()}`}</span>
    </>
  );
}

export function Copiar({ nome, valor }: { nome: string; valor: string }) {
  const texto = useRef<HTMLElement>(null);
  return (
    <div className="copiar">
      <dt>{nome}</dt>
      <dd>
        <code ref={texto}><Quebravel texto={valor} /></code>
        <BotaoCopiar nome={nome} valor={valor} alvo={texto} />
      </dd>
    </div>
  );
}

/**
 * Botões no fim de um formulário. Apertar o mouse aqui não tira o foco do campo: o teste que
 * roda ao sair dele mudaria a altura da tela, o botão fugiria do cursor e o clique se perderia.
 */
export const Rodape = ({ children }: { children: ReactNode }) => <div className="rodape" onMouseDown={(e) => e.preventDefault()}>{children}</div>;

/** Em grego a pergunta termina em ponto e vírgula. */
export const interrogacao = () => (idiomaAtual() === "el" ? ";" : "?");

/** O título de uma janela, como "Remover fulano?". Em alemão e holandês o verbo vai depois do nome. */
export function Acao({ verbo, pergunta, children }: { verbo: string; pergunta?: boolean; children: ReactNode }) {
  const fim = pergunta ? interrogacao() : "";
  return ["de", "nl"].includes(idiomaAtual()) ? <>{children} {verbo.toLowerCase()}{fim}</> : <>{verbo} {children}{fim}</>;
}
