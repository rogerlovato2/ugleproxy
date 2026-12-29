import { useEffect, useState } from "react";
import { type Causa, type ErroApi, pedir, type Resumo, type Site, type Sites as Dados } from "../api";
import { Acompanhar } from "../componentes/Acompanhar";
import { Acao, Aviso, AvisoErro, FalhaDeCarga, Icone, SemAtualizar, TextoCausa, Titulo } from "../componentes/basicos";
import { EditarSite } from "../componentes/EditarSite";
import { Confirmar } from "../componentes/Janela";
import { OpcoesAvancadas } from "../componentes/OpcoesAvancadas";
import { TrocarToken } from "../componentes/Token";
import { contar, diasAte } from "../formato";
import { useConsulta, useNaTela } from "../ganchos";
import { t } from "../i18n";
import { NOMES } from "../opcoes";

type Aberta = "editar" | "token" | "etapas" | "cloudflare" | "pausar";

/** vez muda quando a janela de adicionar publica um site. */
export function Sites({ admin, adicionar, vez }: { admin: boolean; adicionar: () => void; vez: number }) {
  const [rapido, setRapido] = useState(false);
  const { dados, erro, em, recarregar } = useConsulta<Dados>("/api/sites", rapido ? 2000 : 10_000);
  const { dados: resumo } = useConsulta<Resumo>("/api/resumo", 60_000);
  const [aberto, setAberto] = useState<{ id: number; janela: Aberta } | null>(null);
  const [falha, setFalha] = useState<{ id: number; erro: ErroApi } | null>(null);
  const [pedindo, setPedindo] = useState(0);
  const naTela = useNaTela();
  useEffect(() => { if (vez) recarregar(); }, [vez, recarregar]);

  const mudando = !!dados?.sites.some((s) => s.operacao);
  if (dados && mudando !== rapido) setRapido(mudando);

  const pedirPara = async (id: number, oque: "publicar" | "continuar") => {
    if (pedindo) return;
    setAberto(null);
    setFalha(null);
    setPedindo(id);
    try {
      await pedir("POST", `/api/sites/${id}/${oque}`);
      if (oque === "publicar" && naTela.current) setAberto({ id, janela: "etapas" });
      recarregar();
    } catch (e) {
      setFalha({ id, erro: e as ErroApi });
    }
    setPedindo(0);
  };
  const fechar = () => setAberto(null);
  const mudou = () => {
    fechar();
    recarregar();
  };

  if (!dados && erro) return <FalhaDeCarga erro={erro} tentar={recarregar} />;
  const site = dados?.sites.find((s) => s.id === aberto?.id);
  return (
    <>
      <div className="topo-tela">
        <div>
          <Titulo aba={t("Sites")}>{t("Sites")}</Titulo>
          <p className="fraco">{dados ? t("Os endereços que este servidor publica.") : t("Carregando a lista.")}</p>
        </div>
        <button type="button" className="botao forte" onClick={adicionar}>{t("Adicionar site")}</button>
      </div>
      <SemAtualizar erro={erro} em={em} />
      {!dados && <div className="painel ossos altos" aria-hidden="true">{[1, 2, 3].map((i) => <div key={i} className="osso" />)}</div>}
      {dados?.sites.length === 0 && (
        <div className="painel vazio">
          <h2>{t("Nenhum site ainda")}</h2>
          <p className="fraco">{t("Use o botão Adicionar site quando quiser publicar o primeiro.")}</p>
        </div>
      )}
      {!!dados?.sites.length && (
        <ul className="painel linhas">
          {dados.sites.map((s) => (
            <LinhaSite key={s.id} site={s} visitas={resumo && (resumo.sites.find((r) => r.site === s.endereco)?.total ?? 0)} falha={falha?.id === s.id ? falha.erro : null} pedindo={pedindo === s.id}
              abrir={(janela) => setAberto({ id: s.id, janela })} pedirPara={(oque) => pedirPara(s.id, oque)} />
          ))}
        </ul>
      )}
      {aberto?.janela === "etapas" && <Acompanhar id={aberto.id} fechar={mudou} />}
      {site && aberto?.janela === "editar" && <EditarSite site={site} admin={admin} fechar={fechar} mudou={mudou} verEtapas={() => setAberto({ id: site.id, janela: "etapas" })} />}
      {site && aberto?.janela === "cloudflare" && <OpcoesAvancadas site={site} comeco="cloudflare" fechar={fechar} mudou={mudou} />}
      {site && aberto?.janela === "pausar" && (
        <Confirmar titulo={<Acao verbo={t("Pausar")} pergunta><bdi>{site.endereco}</bdi></Acao>} botao={t("Pausar site")} esperando={t("Pausando")} fechar={fechar} fazer={() => pedir("POST", `/api/sites/${site.id}/pausar`)} depois={mudou}>
          {t("Quem abrir o site vai ver um aviso de que ele está em pausa. As configurações ficam guardadas e o certificado continua sendo renovado. Uma conexão que já está aberta, como a de um chat ao vivo, segue até um dos lados fechar ou ficar 1 hora sem nenhum dado.")}
        </Confirmar>
      )}
      {site && aberto?.janela === "token" && <TrocarToken token_id={site.token_id} endereco={site.endereco} fechar={mudou} publicar={site.estado === "nao_publicado" ? () => pedirPara(site.id, "publicar") : undefined} />}
    </>
  );
}

function situacao(s: Site): { texto: string; sub: string; tom: "" | "ruim" | "andando" } {
  if (s.operacao === "remover") return { texto: t("Removendo"), sub: t("sai da lista quando terminar"), tom: "andando" };
  if (s.operacao === "pausar") return { texto: t("Pausando"), sub: t("o site atende até terminar"), tom: "andando" };
  if (s.operacao === "continuar") return { texto: t("Continuando"), sub: t("o aviso de pausa fica até terminar"), tom: "andando" };
  const atual = (sub: string) => (s.pausado ? t("o site segue em pausa") : sub);
  if (s.operacao === "mudar_destino") return { texto: t("Mudando o destino"), sub: atual(t("o atual atende até terminar")), tom: "andando" };
  if (s.operacao === "mudar_certificado") return { texto: t("Mudando o certificado"), sub: atual(t("o atual atende até terminar")), tom: "andando" };
  if (s.operacao === "mudar_opcoes") return { texto: t("Mudando as opções"), sub: atual(t("as atuais valem até terminar")), tom: "andando" };
  if (s.operacao || s.estado === "publicando") return { texto: t("Publicando"), sub: t("pode levar alguns minutos"), tom: "andando" };
  if (s.estado === "nao_publicado") return { texto: t("Não publicado"), sub: t("veja o motivo abaixo"), tom: "ruim" };
  if (s.pausado) return { texto: t("Em pausa"), sub: t("ninguém consegue abrir"), tom: "" };
  if (s.destino.situacao === "fora_do_ar") return { texto: t("Publicado, destino fora do ar"), sub: t("veja o motivo abaixo"), tom: "ruim" };
  if (s.outros_destinos.some((d) => d.situacao === "fora_do_ar")) return { texto: t("No ar, com um destino parado"), sub: t("veja o motivo abaixo"), tom: "ruim" };
  if (s.destino.situacao === "nenhum") return { texto: t("No ar"), sub: s.opcoes.includes("pagina") ? t("com uma página fixa") : t("só nos caminhos com regra"), tom: "" };
  return { texto: t("No ar"), sub: s.destino.situacao === "testando" ? t("testando o destino") : t("destino respondeu em %s ms", s.destino.ms!), tom: "" };
}

/** O certificado só aparece na lista quando pede atenção. */
function avisoDoCertificado({ certificado: c }: Site): { titulo?: string; causa: Causa } | null {
  if (!c) return null;
  const dias = diasAte(c.fim);
  if (dias < 0) return { causa: c.causa ?? { erro: t("o certificado venceu"), acao: t("Confira a data e a internet do servidor.") } };
  return c.causa && { titulo: dias ? t("O certificado vence em %s.", contar(dias, t("dia"), t("dias"))) : t("O certificado vence hoje."), causa: c.causa };
}

type Linha = { site: Site; visitas?: number; falha: ErroApi | null; pedindo: boolean; abrir: (janela: Aberta) => void; pedirPara: (oque: "publicar" | "continuar") => void };

function LinhaSite({ site, visitas, falha, pedindo, abrir, pedirPara }: Linha) {
  const s = situacao(site);
  const parado = !site.operacao;
  const [rotulo, pausa] = [`${parado ? t("Editar") : t("Acompanhar")} ${site.endereco}`, `${site.pausado ? t("Continuar") : t("Pausar")} ${site.endereco}`];
  const doCertificado = avisoDoCertificado(site);
  const causas = [site.causa, site.estado === "no_ar" && site.destino.situacao === "fora_do_ar" ? site.destino.causa : null, ...(site.estado === "no_ar" ? new Map(site.outros_destinos.filter((d) => d.causa).map((d) => [d.url, d.causa])).values() : [])].filter((x) => x !== null);
  const ligadas = site.opcoes.filter((o) => o !== "pagina"); // a linha de cima já diz
  const destinos = [site.destino, ...site.outros_destinos];
  return (
    <li className="linha site">
      <div className="nome"><b><bdi>{site.endereco}</bdi></b><small>{site.destino.url ? t("envia para %s", site.destino.url) : site.opcoes.includes("pagina") ? t("mostra uma página fixa") : t("abre só os caminhos com regra")}</small>
        {ligadas.length > 0 && <small>{t("Com %s", ligadas.map((o) => t(NOMES[o])).join(", "))}</small>}</div>
      <div className={s.tom}><span>{s.texto}</span><small>{s.sub}</small></div>
      <div>{visitas !== undefined && <>{contar(visitas, t("hit"), t("hits"))}<small>{t("nas últimas 24 horas")}</small></>}</div>
      <div className="acoes">
        <button type="button" className={`botao ${parado ? "so-icone" : ""}`} onClick={() => abrir(parado ? "editar" : "etapas")} aria-label={rotulo} title={rotulo}>{parado ? <Icone tipo="editar" /> : t("Acompanhar")}</button>
        {/* Fica na tela durante a própria operação, para o foco não se perder. */}
        {site.estado === "no_ar" && (parado || site.operacao === "pausar" || site.operacao === "continuar") && (
          <button type="button" className="botao so-icone" aria-disabled={!parado || pedindo} onClick={() => { if (parado) site.pausado ? pedirPara("continuar") : abrir("pausar"); }} aria-label={pausa} title={pausa}><Icone tipo={site.pausado ? "continuar" : "pausar"} /></button>
        )}
      </div>
      {!site.pausado && destinos.some((d) => d.sem_criptografia || d.cert_proprio) && (
        <p className="ressalva">
          {destinos.some((d) => d.sem_criptografia) ? t("Sem criptografia até o destino") : t("O destino usa um certificado próprio")}
        </p>
      )}
      {parado && site.sugere_cloudflare && (
        <p className="sugestao">{t("Os hits deste site estão chegando pela Cloudflare.")} <button type="button" className="link" aria-label={t("Ver a opção Cloudflare na frente de %s", site.endereco)} onClick={() => abrir("cloudflare")}>{t("Ver a opção Cloudflare na frente")}</button></p>
      )}
      <div className="falha"><AvisoErro erro={falha} /></div>
      {parado && (causas.length > 0 || doCertificado) && (
        <div className="causas">
          {causas.map((causa, i) => <Aviso key={i} tipo="erro"><TextoCausa causa={causa} /></Aviso>)}
          {doCertificado && <Aviso tipo="alerta"><TextoCausa {...doCertificado} /></Aviso>}
          {(site.estado === "nao_publicado" || site.trocar_token) && (
            <div className="grupo">
              {site.estado === "nao_publicado" && <button type="button" className="botao" aria-disabled={pedindo} onClick={() => pedirPara("publicar")}>{pedindo ? t("Pedindo") : t("Tentar de novo")}</button>}
              {site.trocar_token && <button type="button" className="botao" onClick={() => abrir("token")}>{site.token_id ? t("Trocar token") : t("Conectar conta")}</button>}
            </div>
          )}
        </div>
      )}
    </li>
  );
}
