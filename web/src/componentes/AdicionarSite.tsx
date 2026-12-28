import { type FormEvent, useRef, useState } from "react";
import { type Avancadas, type Causa, type ErroApi, LIMITE_TOKEN, pedir, type TesteDestino, type Token, type Zona } from "../api";
import { frase } from "../formato";
import { useConferencia, useEnvio, useNaTela } from "../ganchos";
import { t } from "../i18n";
import { Aviso, AvisoErro, Campo, campoDe, Rodape } from "./basicos";
import { Acompanhar } from "./Acompanhar";
import { ResultadoDestino } from "./Destino";
import { Fechar, Janela } from "./Janela";
import { mudancas, SECOES, secaoDoCampo, SEM_OPCOES } from "../opcoes";
import { JanelaOpcoes } from "./OpcoesAvancadas";
import { FormToken, resumir } from "./Token";

/** opcoes: com o que o site já nasce. */
export type Rascunho = { endereco: string; destino: string; opcoes?: Avancadas["opcoes"] };
type Aceito = { id: number; aviso: Causa | null };
type Props = { admin: boolean; rascunho: Rascunho; mudar: (r: Rascunho) => void; /** naTela: a janela ainda estava aberta quando o painel aceitou. */ publicado: (naTela: boolean) => void; fechar: () => void };

export function AdicionarSite(props: Props) {
  const [aceito, setAceito] = useState<Aceito | null>(null);
  if (aceito) return <Acompanhar id={aceito.id} aviso={aceito.aviso} fechar={props.fechar} />;
  return <Formulario {...props} aceito={setAceito} />;
}

function Formulario({ admin, rascunho, mudar, publicado, fechar, aceito }: Props & { aceito: (a: Aceito) => void }) {
  const { endereco, destino, opcoes } = rascunho;
  const semDestino = !!(opcoes?.pagina || opcoes?.sem_regra);
  const base: Avancadas = { versao: "", destino, opcoes: SEM_OPCOES };
  const escolhida: Avancadas = { ...base, destino: semDestino ? "" : destino, opcoes: opcoes ?? SEM_OPCOES };
  const ligadas = mudancas(base, escolhida).map((m) => t(SECOES[m.secao]));
  const [protegendo, setProtegendo] = useState<{ recusada?: ErroApi } | null>(null);
  const [enviado, setEnviado] = useState<Rascunho>();
  const zona = useConferencia((e) => pedir<Zona>("GET", `/api/zona?endereco=${encodeURIComponent(e!)}`));
  const teste = useConferencia((e, d) => pedir<TesteDestino>("POST", "/api/destino/testar", { endereco: e, destino: d }));
  const [falta, setFalta] = useState<{ endereco?: string; destino?: string }>({});
  const [conferindo, setConferindo] = useState(false);
  const [erroZona, setErroZona] = useState<ErroApi | null>(null);
  const [alcance, setAlcance] = useState<"so_este" | "todos">("so_este");
  const [conectando, setConectando] = useState(false);
  const [conectado, setConectado] = useState("");
  const envio = useEnvio();
  const naTela = useNaTela();
  const form = useRef<HTMLFormElement>(null);
  const digitado = useRef(endereco);
  const ocupado = conferindo || envio.ocupado;
  const z = zona.r;

  const mudarCampo = (nome: "endereco" | "destino", valor: string) => {
    mudar({ ...rascunho, [nome]: valor });
    setFalta({ ...falta, [nome]: undefined });
    setErroZona(null);
    // O teste leva o endereço junto: o destino pode responder diferente para cada nome.
    teste.limpar();
    if (nome !== "endereco") return;
    digitado.current = valor;
    zona.limpar();
    setAlcance("so_este");
    setConectado("");
  };

  // O painel confere o endereço antes do destino. Um 422 do teste só é do destino quando
  // a consulta da zona, que só recebe o endereço, não reclamou.
  const enderecoRuim = zona.erro?.status === 422 ? frase(zona.erro.causa.erro) + " " + frase(zona.erro.causa.acao) : undefined;
  const destinoRuim = teste.erro?.status === 422 && !enderecoRuim && !zona.correndo
    ? frase(teste.erro.causa.erro) + " " + frase(teste.erro.causa.acao) : undefined;

  const continuar = async (e: FormEvent) => {
    e.preventDefault();
    if (ocupado) return;
    const focar = (nome: "endereco" | "destino") => campoDe(form.current!, nome).focus();
    const novos = { endereco: endereco.trim() ? undefined : t("Digite o endereço do site."), destino: semDestino || destino.trim() ? undefined : t("Digite onde o site está rodando.") };
    setFalta(novos);
    setErroZona(null);
    if (novos.endereco) return focar("endereco");
    if (novos.destino) return focar("destino");

    // Quem clica sem ter visto o aviso ou o certificado vê primeiro e clica de novo.
    const viuTeste = semDestino || !!teste.r;
    const viuZona = !!z;
    setConferindo(true);
    const [daZona, doTeste] = await Promise.all([zona.conferir(endereco), semDestino ? null : teste.conferir(endereco, destino)]);
    if (!naTela.current) return;
    setConferindo(false);
    if (daZona.erro?.status === 422) return focar("endereco");
    if (doTeste?.erro) return doTeste.erro.status === 422 ? focar("destino") : undefined;
    if (daZona.erro) return setErroZona(daZona.erro);
    const [res, r] = [doTeste?.r, daZona.r];
    if (!r || (!semDestino && !res) || (res && !res.ok && !viuTeste)) return;
    if (!r.atendida) return admin ? setConectando(true) : undefined;
    if (!viuZona) return;
    setEnviado(rascunho);
    await envio.enviar(async () => {
      const feito = await pedir<Aceito>("POST", "/api/sites", { endereco: r.endereco, destino: res?.destino ?? "", certificado: r.coberto ? "so_este" : alcance, opcoes }).catch((e: ErroApi) => {
        if (opcoes && secaoDoCampo(e.mais.campo)) setProtegendo({ recusada: e });
        throw e;
      });
      publicado(naTela.current);
      return feito;
    }, aceito);
  };

  if (protegendo) {
    return (
      <JanelaOpcoes titulo={t("Proteger antes de publicar")} abertura={t("O que você ligar aqui já vale quando o site entrar no ar. Dá para mudar depois, em Opções avançadas.")} resumo={t("O site já nasce com isto")} botao={t("Usar no site")} passo
        guardada={base} escolhida={escolhida} recusada={protegendo.recusada} fechar={() => setProtegendo(null)} depois={() => setProtegendo(null)}
        enviar={async (p) => {
          teste.limpar();
          setFalta({});
          // Uma página fixa não apaga o destino já digitado: a pessoa pode voltar atrás.
          mudar({ endereco, destino: p.destino || destino, opcoes: JSON.stringify(p.opcoes) === JSON.stringify(SEM_OPCOES) ? undefined : p.opcoes });
        }} />
    );
  }
  if (conectando) {
    return (
      <Janela key="token" titulo={t("Conecte a conta da Cloudflare")} fechar={fechar}>
        <p className="abertura">{t("O ugleproxy usa esse acesso para emitir e renovar o certificado de")} <b><bdi>{z?.endereco ?? endereco}</bdi></b>. {t("Você só faz isso uma vez por domínio.")}</p>
        <FormToken botao={t("Conectar")} esperando={t("Conferindo o token")} voltar={<button type="button" className="botao" onClick={() => setConectando(false)}>{t("Voltar")}</button>}
          enviar={async (token) => {
            const { zonas } = await pedir<Token>("POST", "/api/tokens", { token, endereco }, LIMITE_TOKEN);
            if (!naTela.current) return;
            // Com o token salvo já dá para escolher o certificado.
            zona.limpar();
            // Voltou e trocou o endereço durante a espera: a resposta deste não vale para o novo.
            if (digitado.current !== endereco) return;
            await zona.conferir(endereco);
            if (digitado.current !== endereco) return;
            setConectado(resumir(zonas));
            setConectando(false);
          }} />
      </Janela>
    );
  }
  const pedirAoAdmin = z && !z.atendida && !admin;
  const botao = teste.r && !teste.r.ok
    ? (z?.atendida ? t("Publicar mesmo assim") : t("Continuar mesmo assim"))
    : (z?.atendida ? t("Publicar site") : t("Continuar"));
  return (
    <Janela key="site" titulo={t("Adicionar site")} fechar={fechar} guarda>
      <p className="abertura">{t("O endereço público e onde ele roda na sua rede.")}</p>
      <form ref={form} onSubmit={continuar} noValidate>
        <Campo rotulo={t("Endereço do site")} name="endereco" inputMode="url" autoComplete="off" placeholder="app.exemplo.com.br" readOnly={ocupado} value={endereco} erro={falta.endereco ?? enderecoRuim}
          dica={z && z.endereco !== endereco.trim() ? <>{t("Vai ser publicado como")} <b><bdi>{z.endereco}</bdi></b>.</> : t("O nome que as pessoas digitam no navegador.")}
          onChange={(e) => mudarCampo("endereco", e.target.value)}
          onBlur={() => { if (endereco.trim()) { void zona.conferir(endereco); if (!semDestino && destino.trim()) void teste.conferir(endereco, destino); } }} />
        {!semDestino && <><Campo rotulo={t("Onde ele está rodando")} name="destino" inputMode="url" autoComplete="off" placeholder="192.168.0.10:3000" readOnly={ocupado} value={destino} erro={falta.destino ?? destinoRuim}
          dica={teste.r && teste.r.destino !== destino.trim() ? <>{t("Vamos usar")} <b>{teste.r.destino}</b>.</> : t("IP e porta do servidor na sua rede.")}
          onChange={(e) => mudarCampo("destino", e.target.value)}
          onBlur={() => { if (endereco.trim() && destino.trim()) void teste.conferir(endereco, destino); }} />
        <ResultadoDestino teste={teste} repetir={() => { teste.limpar(); void teste.conferir(endereco, destino); }} /></>}
        <div role="status">
          {conectado && <Aviso tipo="ok">{t("Conta da Cloudflare conectada para")} <b><bdi>{conectado}</bdi></b>.</Aviso>}
          {z?.coberto && <Aviso tipo="ok">{t("Um certificado que já existe atende este endereço. O site vai usar ele.")}</Aviso>}
          {z?.nao_renova && <Aviso tipo="alerta"><strong>{t("Ele foi enviado à mão e não renova sozinho.")}</strong> {t("Alguém precisa enviar o próximo antes do fim.")}{z.navegador_avisa && t(" Além disso, o navegador vai mostrar um aviso de segurança, menos nos aparelhos que já confiam em quem emitiu.")}</Aviso>}
          {pedirAoAdmin && <Aviso tipo="alerta"><strong>{t("Peça a um administrador.")}</strong> {t("O domínio de %s ainda não está conectado à Cloudflare e só um administrador do painel pode conectar. Depois disso, continue daqui.", z.endereco)}</Aviso>}
          {z && !z.atendida && admin && <Aviso tipo="alerta">{t("O domínio ainda não está conectado à Cloudflare. O próximo passo é colar um token dela.")}</Aviso>}
        </div>
        {z?.atendida && !z.coberto && <Alcance escolhas={z.escolhas} alcance={alcance} mudar={setAlcance} />}
        <AvisoErro erro={erroZona ?? (enviado === rascunho ? envio.erro : null)} />
        <Rodape>
          <Fechar />
          {!pedirAoAdmin && <button className="botao forte" aria-disabled={ocupado}>{envio.ocupado ? t("Publicando") : conferindo ? t("Conferindo") : botao}</button>}
        </Rodape>
      </form>
      {admin && (
        // Sem tirar o foco do campo: o resultado do teste empurraria o botão no meio do clique.
        <div className="outras" onMouseDown={(e) => e.preventDefault()}>
          {ligadas.length > 0 && <p>{t("O site já nasce com: %s.", ligadas.join(", "))}</p>}
          <button type="button" className="link" onClick={() => { if (!ocupado) setProtegendo({}); }}>{ligadas.length ? t("Mudar a proteção") : t("Proteger antes de publicar")}</button>
        </div>
      )}
    </Janela>
  );
}

function Alcance({ escolhas, alcance, mudar }: { escolhas: Zona["escolhas"]; alcance: "so_este" | "todos"; mudar: (a: "so_este" | "todos") => void }) {
  const todos = escolhas.find((e) => e.certificado === "todos");
  return (
    <>
      {todos ? (
        <fieldset>
          <legend>{t("Certificado")}</legend>
          <Opcao nome="alcance" marcada={alcance === "so_este"} escolher={() => mudar("so_este")} titulo={t("Só este site")} texto={escolhas.find((e) => e.certificado === "so_este")?.nomes[0]} />
          <Opcao nome="alcance" marcada={alcance === "todos"} escolher={() => mudar("todos")} titulo={t("Todos os subdomínios")} texto={cobertura(todos.nomes)} />
        </fieldset>
      ) : <p className="dica">{t("O certificado sai sozinho, só para este site.")}</p>}
      <Termos ao={t("Ao publicar")} />
    </>
  );
}

export const Termos = ({ ao }: { ao: string }) => (
  <p className="dica termos">{ao}, {t("você aceita os")} <a href="https://letsencrypt.org/repository/" target="_blank" rel="noreferrer">{t("termos da Let's Encrypt")}<span className="so-leitor">{t(" (abre em outra aba)")}</span></a>, {t("que emite o certificado de graça.")}</p>
);

/** nomes: "*.dominio" e "dominio". */
export const cobertura = (nomes: string[]) => t("Atende %s e os nomes com uma parte a mais, como loja.%s.", nomes[1]!, nomes[1]!);

export const Opcao = ({ nome, marcada, escolher, titulo, texto }: { nome: string; marcada: boolean; escolher: () => void; titulo: string; texto?: string }) => (
  <label className="opcao">
    <input type="radio" name={nome} checked={marcada} onChange={escolher} />
    <span>{titulo}{texto && <small>{texto}</small>}</span>
  </label>
);
