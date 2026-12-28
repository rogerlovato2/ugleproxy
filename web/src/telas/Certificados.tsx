import { useEffect, useRef, useState } from "react";
import { type Certificado, pedir, type Token } from "../api";
import { Ampulheta } from "../componentes/Ampulheta";
import { Aviso, AvisoErro, FalhaDeCarga, SemAtualizar, TextoCausa, Titulo } from "../componentes/basicos";
import { AdicionarCertificado, type Caminho, EnviarCertificado } from "../componentes/Certificado";
import { Confirmar, Fechar, Fim, Janela } from "../componentes/Janela";
import { ApagarConta, ConectarConta, Dominios, nomeDaConta, RenomearConta, TrocarToken } from "../componentes/Token";
import { contar, dataLonga, quando, renovaEm } from "../formato";
import { type Consulta, useConsulta, useEnvio } from "../ganchos";

type Dados = { certificados: Certificado[] };
/** Um pouco mais que o giro no CSS. */
const GIRO = 1250;

/** Mostra a lista antiga enquanto a ampulheta de quem renovou gira: a troca do número e da ordem vem depois. */
function useGiro(dados: Dados | undefined) {
  const [vista, setVista] = useState(dados);
  const novos = dados?.certificados.filter((c) => c.inicio && vista?.certificados.some((v) => v.id === c.id && v.inicio && v.inicio !== c.inicio)).map((c) => c.id) ?? [];
  const calmo = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const girando = novos.length > 0 && !calmo;
  if (dados !== vista && !girando) setVista(dados);
  useEffect(() => {
    if (!girando) return;
    const relogio = setTimeout(() => setVista(dados), GIRO);
    return () => clearTimeout(relogio);
  }, [girando, dados]);
  return { certificados: vista?.certificados, virando: girando ? novos : [] };
}

const venceu = (c: Certificado) => !!c.fim && Date.parse(c.fim) < Date.now();
const prazo = (c: Certificado) => (!c.fim ? "Esperando" : venceu(c) ? "Venceu" : c.dias ? contar(c.dias, "dia", "dias") : "Vence hoje");
const semSucesso = (c: Certificado) => (!c.fim ? "Não foi emitido" : c.estado === "sem_conta" ? "Não renova sem uma conta" : "Não renovou");
const proprio = (c: Certificado) => c.origem === "enviado";
const pedeAtencao = (c: Certificado) => ["falhou", "vencendo", "sem_conta"].includes(c.estado);

/** Uma linha só, para os cartões ficarem do mesmo tamanho. */
function resumo(c: Certificado): string {
  if (pedeAtencao(c)) return proprio(c) ? "Envie um novo" : semSucesso(c);
  if (c.estado === "renovando") return c.fim ? "Renovando" : "Emitindo";
  if (c.estado === "esperando") return c.origem === "pedido" ? "Ainda não foi emitido" : "Ainda não foi ao ar";
  return (c.sites.length ? contar(c.sites.length, "site", "sites") : "Nenhum site") + (proprio(c) ? ", não renova" : "");
}

function situacao(c: Certificado): string {
  if (c.estado === "renovando") return `${c.fim ? "Renovando" : "Emitindo"}. Pode levar alguns minutos.`;
  if (c.estado === "esperando") return c.origem === "pedido" ? "Ainda não foi emitido. O painel pede em alguns minutos." : "Ainda não foi ao ar. Ele vale quando o site for publicado.";
  if (c.estado !== "em_dia") return "";
  if (proprio(c)) return `Não renova sozinho. Envie um novo até ${dataLonga(c.fim!)}.`;
  const renova = renovaEm(c.inicio!, c.fim!);
  return renova > Date.now() ? `Renova sozinho em ${dataLonga(renova)}.` : "Renova sozinho nas próximas horas.";
}

export function Certificados() {
  const [rapido, setRapido] = useState(false);
  const { dados, erro, em, recarregar } = useConsulta<Dados>("/api/certificados", rapido ? 2000 : 15_000);
  const { certificados, virando } = useGiro(dados);
  const [aberto, setAberto] = useState(0);
  const [adicionando, setAdicionando] = useState<Caminho | null>(null);
  const contas = useConsulta<{ tokens: Token[] }>("/api/tokens", 60_000);
  const renovando = !!dados?.certificados.some((c) => c.estado === "renovando");
  if (dados && renovando !== rapido) setRapido(renovando);

  if (!certificados && erro) return <FalhaDeCarga erro={erro} tentar={recarregar} />;
  const certificado = certificados?.find((c) => c.id === aberto);
  return (
    <>
      <div className="topo-tela">
        <div><Titulo aba="Certificados">Certificados</Titulo><p className="fraco">Os que o painel emite renovam sozinhos. Um só pode atender vários sites.</p></div>
        <button type="button" className="botao forte" onClick={() => setAdicionando("")}>Adicionar certificado</button>
      </div>
      <SemAtualizar erro={erro} em={em} />
      {!certificados && <><p className="so-leitor" role="status">Carregando os certificados.</p><div className="certificados" aria-hidden="true">{[1, 2, 3, 4].map((i) => <div key={i} className="osso cartao" />)}</div></>}
      {certificados?.length === 0 && (
        <div className="painel vazio">
          <h2>Nenhum certificado ainda</h2>
          <p className="fraco">Cada site ganha um certificado quando é publicado. Se quiser um antes disso, há dois caminhos.</p>
          <div className="grupo">
            <button type="button" className="botao" onClick={() => setAdicionando("pedir")}>Pedir um novo</button>
            <button type="button" className="botao" onClick={() => setAdicionando("enviar")}>Enviar o meu</button>
          </div>
        </div>
      )}
      {!!certificados?.length && (
        <ul className="certificados">
          {certificados.map((c) => (
            <li key={c.id}>
              <button type="button" className={`painel certificado ${pedeAtencao(c) ? "falhou" : ""}`} onClick={() => setAberto(c.id)}>
                <Ampulheta resta={c.resta} vira={virando.includes(c.id)} />
                <span>
                  <b title={c.nomes[0]}>{c.nomes[0]}</b>
                  <strong>{prazo(c)}</strong>
                  <small>{resumo(c)}</small>
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
      <Contas {...contas} recarregar={() => { contas.recarregar(); recarregar(); }} />
      {adicionando !== null && <AdicionarCertificado comeco={adicionando} fechar={() => setAdicionando(null)} conectou={contas.recarregar} feito={(id) => {
        setAdicionando(null);
        setAberto(id);
        recarregar();
      }} />}
      {certificado && <Detalhes key={certificado.id} c={certificado} vira={virando.includes(certificado.id)} fechar={() => setAberto(0)} mudou={recarregar} conectou={contas.recarregar} />}
    </>
  );
}

function Detalhes({ c, vira, fechar, mudou, conectou }: { c: Certificado; vira: boolean; fechar: () => void; mudou: () => void; conectou: () => void }) {
  const [modo, setModo] = useState<"" | "confirmar" | "token" | "enviar" | "remover">("");
  const { ocupado, erro, enviar } = useEnvio();
  const pedirRenovacao = () => pedir("POST", `/api/certificados/${c.id}/renovar`);
  const falhou = c.estado === "falhou";
  const pediu = () => {
    setModo("");
    mudou();
  };
  if (modo === "token") return <TrocarToken token_id={c.token_id} endereco={c.nomes.at(-1)!} fechar={() => { pediu(); conectou(); }} />;
  if (modo === "enviar") return <EnviarCertificado trocar={c} fechar={() => setModo("")} feito={pediu} />;
  if (modo === "remover") {
    return (
      <Confirmar titulo={<>Remover <bdi>{c.nomes[0]}</bdi>?</>} botao="Remover" esperando="Removendo" perigo fechar={() => setModo("")} fazer={() => pedir("DELETE", `/api/certificados/${c.id}`)} depois={() => { fechar(); mudou(); }}>
        Nenhum site usa este certificado. {proprio(c) ? "O painel apaga também a chave dele. Para ter de volta, você envia os arquivos de novo." : "O painel para de renovar e apaga os arquivos dele. Para ter de volta, você pede outro."}
      </Confirmar>
    );
  }
  if (modo === "confirmar") {
    return (
      <Confirmar titulo={falhou ? "Tentar renovar agora?" : "Renovar antes da hora?"} botao="Renovar agora" esperando="Pedindo" fechar={() => setModo("")} fazer={pedirRenovacao} depois={pediu}>
        <b><bdi>{c.nomes[0]}</bdi></b> ainda vale até {dataLonga(c.fim!)} e {falhou ? "o painel tenta de novo sozinho em até um dia" : "renova sozinho"}. Renovar agora gasta uma das tentativas que a Let's Encrypt permite por semana.
      </Confirmar>
    );
  }
  return (
    <Janela titulo={<bdi>{c.nomes[0]}</bdi>} fechar={fechar}>
      <div className={`prazo ${pedeAtencao(c) ? "falhou" : ""}`}>
        <Ampulheta resta={c.resta} vira={vira} />
        <div>
          <strong>{prazo(c)}</strong>
          {c.fim && <p className="fraco">{venceu(c) ? "em" : c.dias ? "para vencer, em" : "em"} {dataLonga(c.fim)}</p>}
          <p role="status">{situacao(c)}</p>
        </div>
      </div>
      {c.causa && (
        <Aviso tipo="alerta">
          <TextoCausa causa={c.causa} titulo={proprio(c) ? undefined : `${semSucesso(c)}.`} />
          {c.fim && !venceu(c) && c.sites.length > 0 && <p>Os sites continuam no ar até o prazo acabar.</p>}
        </Aviso>
      )}
      {c.nomes.length > 1 && <p className="dica">Atende também {c.nomes.slice(1).join(", ")}.</p>}
      <h3>{c.sites.length ? `Usado por ${contar(c.sites.length, "site", "sites")}` : "Nenhum site usa este certificado"}</h3>
      {c.sites.length > 0 && <ul className="lista-curta" tabIndex={c.sites.length > 4 ? 0 : undefined} aria-label="Sites">{c.sites.map((s) => <li key={s.id}><bdi>{s.endereco}</bdi></li>)}</ul>}
      <Fim erro={erro}>
        <Fechar>Fechar</Fechar>
        {c.origem !== "site" && c.sites.length === 0 && c.estado !== "renovando" && <button type="button" className="botao" onClick={() => setModo("remover")}>Remover</button>}
        {proprio(c) && <button type="button" className={`botao ${pedeAtencao(c) ? "forte" : ""}`} onClick={() => setModo("enviar")}>Enviar um novo</button>}
        {!proprio(c) && ["em_dia", "falhou"].includes(c.estado) && (c.sites.length > 0 || c.origem === "pedido") && (
          <button type="button" className={`botao ${falhou && !c.trocar_token ? "forte" : ""}`} aria-disabled={ocupado} onClick={() => (!c.fim || venceu(c) ? enviar(pedirRenovacao, pediu) : setModo("confirmar"))}>{ocupado ? "Pedindo" : "Renovar agora"}</button>
        )}
        {c.trocar_token && <button type="button" className="botao forte" onClick={() => setModo("token")}>{c.token_id ? "Trocar token" : "Conectar conta"}</button>}
      </Fim>
    </Janela>
  );
}

function Contas({ dados, erro, recarregar }: Consulta<{ tokens: Token[] }>) {
  const [conectando, setConectando] = useState(false);
  const [aberto, setAberto] = useState<Token | null>(null);
  const [renomeando, setRenomeando] = useState<Token | null>(null);
  const topo = useRef<HTMLHeadingElement>(null);
  const [apagadas, setApagadas] = useState(0);
  // A janela devolve o foco ao botão que a abriu e ele sai com a linha.
  useEffect(() => { if (apagadas) topo.current!.focus(); }, [apagadas]);
  const [apagando, setApagando] = useState<Token | null>(null);
  return (
    <section className="painel bloco" aria-labelledby="titulo-contas">
      <div className="topo-painel"><div><h2 id="titulo-contas" tabIndex={-1} ref={topo}>Contas da Cloudflare</h2><small className="fraco">O token fica criptografado e nunca aparece na tela.</small></div>
        <button type="button" className="botao" onClick={() => setConectando(true)}>Conectar conta</button>
      </div>
      {!dados && <div className="dentro"><AvisoErro erro={erro} /></div>}
      {dados?.tokens.length === 0 && <p className="sem-visitas">Nenhuma conta ainda. Conecte a sua para o painel emitir e renovar os certificados.</p>}
      {!!dados?.tokens.length && (
        <ul className="linhas">
          {dados.tokens.map((t) => (
            <li key={t.id} className="linha curta">
              <div>
                <b><bdi>{nomeDaConta(t)}</bdi></b>
                {(t.nome || t.zonas.length > 3) && <Dominios zonas={t.zonas} />}
                <small>guardado {quando(t.criado)}</small>
              </div>
              <div className="grupo">
                <button type="button" className="botao" aria-label={`Renomear conta ${nomeDaConta(t)}`} onClick={() => setRenomeando(t)}>Renomear</button>
                <button type="button" className="botao" aria-label={`Trocar token de ${nomeDaConta(t)}`} onClick={() => setAberto(t)}>Trocar token</button>
                <button type="button" className="botao" aria-label={`Apagar conta ${nomeDaConta(t)}`} onClick={() => setApagando(t)}>Apagar</button>
              </div>
            </li>
          ))}
        </ul>
      )}
      {conectando && <ConectarConta fechar={() => { setConectando(false); recarregar(); }} />}
      {aberto && <TrocarToken token_id={aberto.id} endereco={nomeDaConta(aberto)} conta={aberto} fechar={() => { setAberto(null); recarregar(); }} />}
      {renomeando && <RenomearConta conta={renomeando} fechar={() => { setRenomeando(null); recarregar(); }} />}
      {apagando && <ApagarConta conta={apagando} fechar={() => setApagando(null)} feito={() => {
        setApagando(null);
        recarregar();
        setApagadas((n) => n + 1);
      }} />}
    </section>
  );
}
