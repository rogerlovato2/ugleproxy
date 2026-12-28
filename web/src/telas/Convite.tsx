import { type ReactNode, useEffect, useRef, useState } from "react";
import { type Celular, type Convidado, type ErroApi, PAPEIS, pedir } from "../api";
import { FormAcesso } from "../componentes/Acesso";
import { FalhaDeCarga, Titulo } from "../componentes/basicos";
import { CodigosDeRecuperacao, LerQr } from "../componentes/Celular";
import { frase } from "../formato";
import { useAvisoAoSair, useNaTela } from "../ganchos";
import { t } from "../i18n";

const PODE = {
  administrador: () => t("cuida de tudo: sites, pessoas e certificados"),
  gestor: () => t("adiciona e muda os sites liberados para você"),
  leitura: () => t("acompanha os hits, sem mudar nada"),
};

/** Do link de convite até a conta pronta. O código do convite e os segredos só vivem nesta tela. */
export function Convite({ convite, desistir, pronto }: { convite: string; desistir: () => void; pronto: () => void }) {
  const [convidado, setConvidado] = useState<Convidado | null>(null);
  const [celular, setCelular] = useState<Celular | null>(null);
  const [codigos, setCodigos] = useState<string[] | null>(null);
  const [erro, setErro] = useState<ErroApi | null>(null);
  const [vez, setVez] = useState(0);
  const naTela = useNaTela();
  useAvisoAoSair(() => !!codigos);
  useEffect(() => {
    pedir<Convidado>("POST", "/api/convite", { convite }).then(
      (c) => { if (naTela.current) setConvidado(c); },
      (e) => { if (naTela.current) setErro(e); },
    );
  }, [convite, vez, naTela]);

  if (codigos) {
    return (
      <div className="assistente">
        <Titulo aba={t("Convite")}>{t("Guarde estes códigos")}</Titulo>
        <p className="abertura">{t("Se ficar sem o celular, use um deles para entrar. Cada um vale uma vez e eles só aparecem agora.")}</p>
        <CodigosDeRecuperacao codigos={codigos} />
        <div className="rodape"><button type="button" className="botao forte" onClick={pronto}>{t("Guardei")}</button></div>
      </div>
    );
  }
  if (erro?.status === 404) {
    return <SemConvite titulo={t("Este convite não vale mais")} desistir={desistir}>{frase(erro.causa.acao)}</SemConvite>;
  }
  if (!convidado) {
    if (erro) return <FalhaDeCarga erro={erro} tentar={() => { setErro(null); setVez(vez + 1); }} />;
    return <div className="abrindo" role="status"><span className="so-leitor">{t("Conferindo o convite")}</span></div>;
  }
  if (celular) {
    return (
      <Confirmar convite={convite} celular={celular} pronto={setCodigos} recusado={(e) => {
        // 404: o convite venceu no meio. 409: o usuário escolhido foi ocupado e é preciso escolher outro.
        setErro(e);
        setCelular(null);
      }} voltar={() => { setErro(null); setCelular(null); }} />
    );
  }
  return (
    <div className="assistente">
      <Titulo aba={t("Convite")}>{t("Olá, %s", convidado.nome)}</Titulo>
      <p className="abertura">{t("Escolha como você vai entrar no ugleproxy. Seu papel é %s: %s.", t(PAPEIS[convidado.papel]), PODE[convidado.papel]())}</p>
      <FormAcesso usuario={convidado.usuario} botao={t("Continuar")} esperando={t("Salvando")} inicial={erro} enviar={async ({ usuario, senha }) => {
        try {
          const c = await pedir<Celular>("POST", "/api/convite/aceitar", { convite, usuario, senha });
          setConvidado({ ...convidado, usuario });
          setCelular(c);
        } catch (e) {
          if ((e as ErroApi).status !== 404) throw e;
          setErro(e as ErroApi);
        }
      }} />
    </div>
  );
}

const SemConvite = ({ titulo, children, desistir }: { titulo: string; children: ReactNode; desistir: () => void }) => (
  <div className="assistente">
    <Titulo aba={t("Convite")}>{titulo}</Titulo>
    <p className="abertura">{children}</p>
    <div className="rodape"><button type="button" className="botao" onClick={desistir}>{t("Ir para a entrada")}</button></div>
  </div>
);

export const ConviteCortado = ({ desistir }: { desistir: () => void }) => (
  <SemConvite titulo={t("O link do convite está incompleto")} desistir={desistir}>{t("Copie o link inteiro da mensagem e abra de novo. Se continuar assim, peça outro a um administrador do painel.")}</SemConvite>
);

type Confirmacao = { convite: string; celular: Celular; pronto: (codigos: string[]) => void; recusado: (e: ErroApi) => void; voltar: () => void };

function Confirmar({ convite, celular, pronto, recusado, voltar }: Confirmacao) {
  // A resposta traz os códigos: recarregar com o pedido a caminho perderia todos.
  const pedindo = useRef(false);
  useAvisoAoSair(() => pedindo.current);
  return (
    <div className="assistente">
      <Titulo aba={t("Convite")}>{t("Ligue o código no celular")}</Titulo>
      <LerQr celular={celular} voltar={(ocupado) => <button type="button" className="botao" aria-disabled={ocupado} onClick={() => !ocupado && voltar()}>{t("Voltar")}</button>} depois={pronto} confirmar={async (codigo) => {
        pedindo.current = true;
        try {
          return (await pedir<{ recuperacao: string[] }>("POST", "/api/convite/confirmar", { convite, codigo })).recuperacao;
        } catch (e) {
          const falha = e as ErroApi;
          if (falha.status === 404 || falha.status === 409) recusado(falha);
          throw e;
        } finally {
          pedindo.current = false;
        }
      }} />
    </div>
  );
}
