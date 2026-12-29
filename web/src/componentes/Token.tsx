import { type FormEvent, type ReactNode, useEffect, useRef, useState } from "react";
import { ErroApi, LIMITE_TOKEN, pedir, type SemRenovar, type Token } from "../api";
import { contar, dataLonga, frase } from "../formato";
import { useEnvio } from "../ganchos";
import { idiomaAtual, t } from "../i18n";
import { Acao, Aviso, AvisoErro, Campo, campoDe } from "./basicos";
import { Fechar, Fim, Janela } from "./Janela";

const CABEM = 3;
/** Os primeiros domínios, em uma linha. */
export const resumir = (zonas: string[]) => zonas.slice(0, CABEM).join(", ") + (zonas.length > CABEM ? " " + t("e mais %s", zonas.length - CABEM) : "");
export const nomeDaConta = (c: Token) => c.nome || resumir(c.zonas) || t("Sem domínio");

/** Quantos domínios a conta atende, com a lista inteira a um toque. */
export function Dominios({ zonas }: { zonas: string[] }) {
  const texto = `${contar(zonas.length, t("domínio"), t("domínios"))}: ${zonas.slice(0, CABEM).join(", ")}`;
  if (zonas.length <= CABEM) return zonas.length > 0 && <small><bdi>{texto}</bdi></small>;
  return (
    <details className="dominios">
      <summary><bdi>{texto}</bdi> <b>{t("e mais %s", zonas.length - CABEM)}</b></summary>
      <ul className="lista-curta" tabIndex={0} aria-label={t("Domínios")}>{zonas.map((z) => <li key={z}><bdi>{z}</bdi></li>)}</ul>
    </details>
  );
}

/** O token e a chave privada não são a senha de ninguém: pede ao navegador e aos cofres de senhas para não guardar nem preencher. */
export const SEM_COFRE = { "data-1p-ignore": "true", "data-lpignore": "true", "data-bwignore": "true", "data-form-type": "other" };

const CampoNome = (resto: { defaultValue: string; erro: string; readOnly: boolean; onChange: () => void }) => (
  <Campo rotulo={t("Nome")} name="nome" maxLength={60} autoComplete="off" autoCapitalize="sentences" placeholder={t("Todos os domínios")} {...SEM_COFRE}
    dica={t("Opcional, só para você reconhecer a conta. Sem nome, aparecem os domínios.")} {...resto} />
);

/** Campo do token da Cloudflare. O token sai do campo assim que é enviado e nunca entra no estado do React. */
export function FormToken({ enviar, botao, esperando, voltar, nome, children }: {
  /** nome só vem preenchido quando o campo existe. */
  enviar: (token: string, nome: string) => Promise<void>;
  botao: string;
  esperando: string;
  voltar?: ReactNode;
  /** Pergunta também o nome da conta, a partir deste. */
  nome?: string;
  children?: ReactNode;
}) {
  const campo = useRef<HTMLFormElement>(null);
  const [ocupado, setOcupado] = useState(false);
  const [falta, setFalta] = useState("");
  const [nomeRuim, setNomeRuim] = useState("");
  const [erro, setErro] = useState<ErroApi | null>(null);
  // O guia aberto empurra o erro para fora da tela.
  const recusa = useRef<HTMLDivElement>(null);
  useEffect(() => { if (erro) recusa.current!.scrollIntoView({ block: "nearest" }); }, [erro]);

  const mandar = async (e: FormEvent) => {
    e.preventDefault();
    if (ocupado) return;
    const input = campo.current!.elements.namedItem("token") as HTMLInputElement;
    const campoNome = nome === undefined ? null : campoDe(campo.current!, "nome");
    const token = input.value.trim();
    setErro(null);
    setFalta(token ? "" : t("Cole o token para continuar."));
    setNomeRuim("");
    if (!token) return input.focus();
    input.value = "";
    setOcupado(true);
    try {
      await enviar(token, campoNome?.value.trim() ?? "");
    } catch (e) {
      const { causa, mais } = e as ErroApi;
      const doNome = campoNome && mais.campo === "nome";
      if (doNome) setNomeRuim(`${frase(causa.erro)} ${frase(causa.acao)}`);
      else setErro(e as ErroApi);
      (doNome ? campoNome : input).focus();
    } finally {
      setOcupado(false);
    }
  };

  return (
    <form ref={campo} onSubmit={mandar} noValidate>
      {nome !== undefined && <CampoNome defaultValue={nome} erro={nomeRuim} readOnly={ocupado} onChange={() => setNomeRuim("")} />}
      <Campo rotulo={t("Token da Cloudflare")} name="token" type="password" autoComplete="one-time-code" placeholder={t("Cole o token aqui")} erro={falta} {...SEM_COFRE}
        dica={t("Fica criptografado neste servidor e nunca mais aparece na tela.")} readOnly={ocupado} />
      <ComoCriar />
      <div ref={recusa}><AvisoErro erro={erro} /></div>
      {children}
      <div className="rodape">
        {voltar}
        <button className="botao forte" aria-disabled={ocupado}>{ocupado ? esperando : botao}</button>
      </div>
    </form>
  );
}

const PaginaDeTokens = () => <a href="https://dash.cloudflare.com/profile/api-tokens" target="_blank" rel="noreferrer">{t("página de tokens da Cloudflare")}<span className="so-leitor"> {t("(abre em outra aba)")}</span></a>;

/** O nome na tela da Cloudflare em inglês. Com o painel em inglês ele já é o próprio texto. */
const Original = ({ children }: { children: string }) => idiomaAtual() === "en" ? null : <> ({children})</>;

const ComoCriar = () => (
  <details className="guia" open>
    <summary>{t("Como criar o token")}</summary>
    <ol>
      <li>{t("Abra a")} <PaginaDeTokens /> {t("e clique em")} <b>{t("Criar token")}</b><Original>Create Token</Original>.</li>
      <li>{t("Use o modelo que edita o DNS de uma zona (Edit zone DNS).")}</li>
      <li>{t("Em Permissões, deixe só estas duas linhas:")} <b>{t("Zona > DNS > Editar")}</b><Original>DNS &gt; Edit</Original> {t("e")} <b>{t("Zona > Zona > Ler")}</b><Original>Zone &gt; Read</Original>. {t("A segunda você adiciona.")}</li>
      <li>{t("Em Recursos da zona, escolha")} <b>{t("Todas as zonas")}</b><Original>All zones</Original> {t("para um token só atender todos os seus domínios ou")} <b>{t("Zona específica")}</b><Original>Specific zone</Original> {t("para limitar o token aos que você indicar.")}</li>
      <li>{t("Conclua e copie o token. A Cloudflare mostra o token uma vez só.")}</li>
    </ol>
  </details>
);

/** Guarda um token antes de precisar dele. Os domínios quem diz é a Cloudflare. */
export function ConectarConta({ fechar }: { fechar: () => void }) {
  const [conta, setConta] = useState<Token | null>(null);
  if (conta) {
    return (
      <Janela key="conectada" titulo={t("Conta conectada")} fechar={fechar}>
        <Aviso tipo="ok"><b><bdi>{nomeDaConta(conta)}</bdi></b> {t("atende %s.", contar(conta.zonas.length, t("domínio"), t("domínios")))}</Aviso>
        <Dominios zonas={conta.zonas} />
        <p className="dica">{conta.zonas.length > 1
          ? <>{t("O painel testou a edição do DNS só em")} <bdi>{conta.zonas[0]}</bdi>{t(". Nos outros, ela é testada quando um certificado for pedido.")}</>
          : t("O painel testou a leitura do domínio e a edição do DNS.")}</p>
        <div className="rodape"><Fechar>{t("Fechar")}</Fechar></div>
      </Janela>
    );
  }
  return (
    <Janela key="conectar" titulo={t("Conectar conta da Cloudflare")} fechar={fechar}>
      <p className="abertura">{t("Com o token, o painel acha os seus domínios e emite e renova os certificados deles.")}</p>
      <FormToken nome="" botao={t("Conectar")} esperando={t("Conferindo o token")} voltar={<Fechar />}
        enviar={async (token, nome) => setConta(await pedir<Token>("POST", "/api/tokens", { token, nome }, LIMITE_TOKEN))} />
    </Janela>
  );
}

/** Muda só o nome, sem pedir o token. */
export function RenomearConta({ conta, fechar }: { conta: Token; fechar: () => void }) {
  const form = useRef<HTMLFormElement>(null);
  const { ocupado, erro, enviar } = useEnvio();
  const [ruim, setRuim] = useState("");
  const salvar = (e: FormEvent) => {
    e.preventDefault();
    const campo = campoDe(form.current!, "nome");
    setRuim("");
    void enviar(async () => {
      try {
        await pedir("PUT", `/api/tokens/${conta.id}`, { nome: campo.value.trim() });
        return true;
      } catch (e) {
        const { causa, mais } = e as ErroApi;
        if (mais.campo !== "nome") throw e;
        setRuim(`${frase(causa.erro)} ${frase(causa.acao)}`);
        campo.focus();
        return false;
      }
    }, (salvou) => salvou && fechar());
  };
  return (
    <Janela titulo={<Acao verbo={t("Renomear")}><bdi>{nomeDaConta(conta)}</bdi></Acao>} fechar={fechar}>
      <form ref={form} onSubmit={salvar} noValidate>
        <CampoNome defaultValue={conta.nome} erro={ruim} readOnly={ocupado} onChange={() => setRuim("")} />
        <Fim erro={erro}><Fechar /><button className="botao forte" aria-disabled={ocupado}>{ocupado ? t("Salvando") : t("Salvar")}</button></Fim>
      </form>
    </Janela>
  );
}

/** Apaga o token do painel. Se algum certificado depende só dele, mostra quais e pergunta de novo. */
export function ApagarConta({ conta, fechar, feito }: { conta: Token; fechar: () => void; feito: () => void }) {
  const [aviso, setAviso] = useState<SemRenovar | null>(null);
  const { ocupado, erro, enviar } = useEnvio();
  const apagar = () => enviar(async () => {
    try {
      await pedir("DELETE", `/api/tokens/${conta.id}${aviso ? `?confirmar=${aviso.confirmar}` : ""}`, undefined, LIMITE_TOKEN);
    } catch (e) {
      const { status, mais } = e as ErroApi;
      if (status === 428) return mais as SemRenovar;
      if (status !== 404) throw e; // 404: outra pessoa já apagou
    }
    return null;
  }, (falta) => (falta ? setAviso(falta) : feito()));
  const nome = <bdi>{nomeDaConta(conta)}</bdi>;
  return (
    // A chave leva o foco para o título quando a pergunta muda.
    <Janela key={aviso?.confirmar ?? ""} titulo={aviso ? <><Acao verbo={t("Apagar")}>{nome}</Acao> {t("mesmo assim?")}</> : <Acao verbo={t("Apagar")} pergunta>{nome}</Acao>} fechar={fechar} presa={ocupado}>
      {aviso ? (
        <>
          <Aviso tipo="alerta">
            <p><b>{aviso.certificados.length === 1 ? t("Este certificado pode") : t("Estes %s certificados podem", aviso.certificados.length)} {t("parar de renovar.")}</b></p>
            <p>{t("Nenhuma outra conta salva provou que edita o DNS desses domínios. Os sites continuam no ar até o certificado de cada um vencer. Para voltar a renovar, conecte outro token do mesmo domínio.")}</p>
          </Aviso>
          <ul className="lista-curta" tabIndex={0} aria-label={t("Certificados que podem parar de renovar")}>
            {aviso.certificados.map((c) => (
              <li key={c.nomes.join()}>
                <b><bdi>{c.nomes[0]}</bdi></b> {c.fim ? t("vale até %s", dataLonga(c.fim)) : t("ainda não foi emitido")}
                <small>{c.sites.length ? <>{t("Usado por")} <bdi>{c.sites.map((s) => s.endereco).join(", ")}</bdi></> : t("Nenhum site usa")}</small>
              </li>
            ))}
          </ul>
        </>
      ) : (
        <div className="abertura">
          <p>{t("O painel apaga o token guardado. Para usar esta conta de novo, você cola um token.")}</p>
          {(conta.nome || conta.zonas.length > CABEM) && <Dominios zonas={conta.zonas} />}
        </div>
      )}
      <p className="dica">{t("Isso não apaga o token na Cloudflare: o Caddy e outros programas que usam o mesmo token continuam funcionando.")} {t("Para ele deixar de valer em todo lugar, apague-o também na")} <PaginaDeTokens />.</p>
      <p className="dica" role="status">{ocupado && !aviso && t("Conferindo se outra conta salva pode renovar os certificados desta. Pode levar 1 minuto.")}</p>
      <Fim erro={erro}>
        <Fechar ocupado={ocupado} />
        <button type="button" className="botao perigo" aria-disabled={ocupado} onClick={apagar}>{ocupado ? t("Apagando") : aviso ? t("Apagar mesmo assim") : t("Apagar")}</button>
      </Fim>
    </Janela>
  );
}

type Trocar = { token_id: number; endereco: string; /** Com ela, dá para mudar também o nome. */ conta?: Token; fechar: () => void; /** Ver Janela. */ aoSair?: () => void; /** O site espera o token para ir ao ar. */ publicar?: () => void };

/** Troca o token guardado que atende endereco. Sem um para trocar, guarda o novo. */
export function TrocarToken({ token_id, endereco, conta, fechar, aoSair, publicar }: Trocar) {
  const [trocado, setTrocado] = useState<Token | null>(null);
  const [esperando, setEsperando] = useState(false);
  const enviar = async (token: string, nome: string) => {
    setEsperando(true);
    try {
      // Sem uma conta que atenda o domínio, não há token para trocar.
      setTrocado(token_id
        ? await pedir<Token>("PUT", `/api/tokens/${token_id}`, { token, ...(conta && { nome }) }, LIMITE_TOKEN)
        : await pedir<Token>("POST", "/api/tokens", { token, endereco }, LIMITE_TOKEN));
    } finally {
      setEsperando(false);
    }
  };
  if (trocado) {
    return (
      <Janela key="trocado" titulo={token_id ? t("Token trocado") : t("Conta conectada")} fechar={fechar} aoSair={aoSair}>
        <Aviso tipo="ok">{t("O token novo atende")} <b><bdi>{resumir(trocado.zonas)}</bdi></b>.{!publicar && " " + t("As renovações que falharam são tentadas de novo agora.")}</Aviso>
        <div className="rodape">
          <Fechar>{t("Fechar")}</Fechar>
          {publicar && <button type="button" className="botao forte" onClick={publicar}>{t("Publicar agora")}</button>}
        </div>
      </Janela>
    );
  }
  return (
    <Janela key="token" titulo={token_id ? <>{t("Trocar o token de")} <bdi>{endereco}</bdi></> : t("Conectar conta da Cloudflare")} fechar={fechar} aoSair={aoSair} presa={esperando}>
      <p className="abertura">{token_id ? t("O token novo precisa atender todos os sites que usam o antigo. Se não atender, nada muda.") : <>{t("Nenhuma conta guardada atende")} <b><bdi>{endereco}</bdi></b>{t(". Cole um token que inclua esse domínio.")}</>}</p>
      <FormToken nome={conta?.nome} enviar={enviar} botao={token_id ? t("Trocar token") : t("Conectar")} esperando={t("Conferindo o token")} voltar={<Fechar ocupado={esperando} />}>
        {/* Fechar agora esconderia se o token foi trocado ou não. */}
        <div role="status">{esperando && <p className="dica">{t("O pedido já foi feito e não dá para cancelar. O resultado aparece aqui, em geral em menos de um minuto.")}</p>}</div>
      </FormToken>
    </Janela>
  );
}
