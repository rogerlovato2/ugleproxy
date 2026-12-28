import { type ReactNode, useEffect, useState } from "react";
import { type Andamento, type Causa, type ErroApi, type Etapa, LIMITE_DNS, pedir, type Site, type Sites } from "../api";
import { dataCurta, frase, linkDoSite } from "../formato";
import { useConsulta, useFluxo } from "../ganchos";
import { t } from "../i18n";
import { Aviso, AvisoErro, Copiar, Icone, SemAtualizar, TextoCausa, type TipoIcone } from "./basicos";
import { CertProprio, SemCriptografia } from "./Destino";
import { Fechar, Janela } from "./Janela";
import { TrocarToken } from "./Token";

const icones: Record<Etapa["estado"], TipoIcone> = { espera: "espera", andamento: "andamento", concluida: "ok", aviso: "alerta", erro: "erro" };
const nomes = (): Record<Etapa["nome"], [fazendo: string, feito: string]> => ({
  destino: [t("Testar o destino"), t("Destino respondendo")],
  certificado: [t("Emitir o certificado"), t("Certificado pronto")],
  publicacao: [t("Publicar o site"), t("Site publicado")],
  dns: [t("Conferir o DNS"), t("DNS apontando para o lugar certo")],
  remocao: [t("Remover o site"), t("Site removido")],
});

/** Título e texto de cada momento de uma operação. */
function textos(a: Andamento, nome: string, site: Site | undefined, fora: boolean, faltaDNS: boolean): [titulo: string, texto: string] {
  const naFila = a.situacao === "andamento" && a.etapas.length > 0 && a.etapas.every((e) => e.estado === "espera");
  const espera = t("Outra mudança está terminando. Esta é a próxima da fila.");
  if (a.operacao === "remover") {
    return a.situacao === "falhou" ? [t("%s não foi removido", nome), t("Ele continua como estava.")] : [t("Removendo %s", nome), naFila ? espera : t("Ele sai da lista quando terminar.")];
  }
  if (a.operacao === "pausar") {
    if (a.situacao === "andamento") return [t("Pausando %s", nome), naFila ? espera : t("O site atende até a mudança terminar.")];
    if (a.situacao === "falhou") return [t("%s não foi pausado", nome), t("Ele continua no ar.")];
  } else if (a.operacao === "continuar") {
    if (a.situacao === "andamento") return [t("Tirando %s da pausa", nome), naFila ? espera : t("O aviso de pausa fica até a mudança terminar.")];
    if (a.situacao === "falhou") return [t("%s não saiu da pausa", nome), t("Quem abrir ainda vê o aviso.")];
  } else if (a.operacao === "mudar_destino") {
    if (a.situacao === "andamento") return [t("Mudando o destino de %s", nome), naFila ? espera : site?.pausado ? t("O site segue em pausa.") : t("O destino atual atende até a mudança terminar.")];
    if (a.situacao === "falhou") return [t("O destino de %s não mudou", nome), t("O destino anterior continua valendo.")];
    if (site?.estado === "nao_publicado") return [t("%s mudou de destino", nome), t("O destino novo vale na próxima publicação.")];
    if (site?.pausado) return [t("%s mudou de destino", nome), t("O destino novo vale quando o site sair da pausa.")];
  } else if (a.operacao === "mudar_certificado") {
    if (a.situacao === "andamento") return [t("Mudando o certificado de %s", nome), naFila ? espera : t("O certificado atual atende até a mudança terminar.")];
    if (a.situacao === "falhou") return [t("O certificado de %s não mudou", nome), t("O certificado anterior continua valendo.")];
    if (site?.estado === "nao_publicado") return [t("%s mudou de certificado", nome), t("O certificado novo vale na próxima publicação.")];
    if (site?.pausado) return [t("%s mudou de certificado", nome), t("O certificado novo já vale. O site segue em pausa.")];
  } else if (a.operacao === "mudar_opcoes") {
    if (a.situacao === "andamento") return [t("Mudando as opções de %s", nome), naFila ? espera : t("As opções atuais valem até a mudança terminar.")];
    if (a.situacao === "falhou") return [t("As opções de %s não mudaram", nome), t("As opções anteriores continuam valendo.")];
    if (site?.estado === "nao_publicado") return [t("%s mudou de opções", nome), t("As opções novas valem na próxima publicação.")];
    if (site?.pausado) return [t("%s mudou de opções", nome), t("O site segue em pausa.")];
  } else {
    if (a.situacao === "andamento") return [t("Publicando %s", nome), naFila ? espera : t("O certificado pode levar alguns minutos. Pode fechar esta janela: o trabalho continua no servidor.")];
    if (a.situacao === "falhou") return [t("%s não foi publicado", nome), t("Nada mudou nos outros sites deste servidor.")];
  }
  if (site?.pausado) return [t("%s está em pausa", nome), t("Quem abrir vê um aviso. As configurações ficam guardadas.")];
  if (fora) return [t("Publicado, destino fora do ar"), faltaDNS ? t("%s só abre quando o destino responder e o DNS estiver criado.", nome) : t("%s só abre quando o destino responder.", nome)];
  if (a.operacao === "mudar_destino") return [t("%s mudou de destino", nome), site?.destino.url ? t("Os hits agora vão para %s.", site.destino.url) : ""];
  if (a.operacao === "mudar_opcoes") return [t("%s mudou de opções", nome), t("As opções novas já valem.")];
  return [t("%s está no ar", nome), faltaDNS ? t("Falta só o DNS, para as pessoas chegarem até ele.") : t("O certificado será renovado automaticamente.")];
}

type Props = { id: number; /** O que o painel avisou ao aceitar o site. */ aviso?: Causa | null; fechar: () => void };

/** O andamento da última operação de um site, o registro de DNS a criar e o que fazer se falhar. */
export function Acompanhar(props: Props) {
  const [vez, setVez] = useState(0);
  return <Acompanhamento key={vez} {...props} recomecar={() => setVez(vez + 1)} />;
}

function Acompanhamento({ id, aviso, fechar, recomecar }: Props & { recomecar: () => void }) {
  const consulta = useConsulta<Sites>("/api/sites", 10_000);
  const [andamento, setAndamento] = useState<Andamento | null>(null);
  const [fimEm, setFimEm] = useState<Date | null>(null);
  const [dns, setDNS] = useState<Etapa | null>(null);
  const [ocupado, setOcupado] = useState<"" | "publicar" | "dns">("");
  const [erro, setErro] = useState<ErroApi | null>(null);
  const [trocando, setTrocando] = useState(false);
  const { recarregar } = consulta;
  const site = consulta.dados?.sites.find((s) => s.id === id);
  const sumiu = !!consulta.dados && !site;
  // Depois do fim o fluxo fecha: aberto, ele mostraria a próxima operação do site.
  const { estado: fluxo } = useFluxo(fimEm || sumiu ? null : `/api/sites/${id}/etapas`, ["etapas"], (_, dados) => {
    const novo = dados as Andamento;
    // Um evento que já vinha a caminho não troca o resultado: a tela diria "no ar" no meio do trabalho.
    setAndamento((atual) => (atual && atual.situacao !== "andamento" ? atual : novo));
    if (novo.situacao !== "andamento") setFimEm((em) => em ?? new Date());
  });
  useEffect(() => {
    if (fimEm) recarregar();
  }, [fimEm, recarregar]);

  const pedirUmaVez = async (qual: "publicar" | "dns", fazer: () => Promise<void>) => {
    if (ocupado) return;
    setOcupado(qual);
    setErro(null);
    try {
      await fazer();
    } catch (e) {
      setErro(e as ErroApi);
    }
    setOcupado("");
  };
  const tentar = () => pedirUmaVez("publicar", async () => {
    await pedir("POST", `/api/sites/${id}/publicar`);
    recomecar();
  });
  const conferirDNS = () => pedirUmaVez("dns", async () => {
    setDNS(await pedir<Etapa>("POST", `/api/sites/${id}/dns`, undefined, LIMITE_DNS));
  });

  if (trocando && site) return <TrocarToken token_id={site.token_id} endereco={site.endereco} fechar={() => setTrocando(false)} aoSair={fechar} publicar={() => { setTrocando(false); void tentar(); }} />;
  if (sumiu || (andamento?.operacao === "remover" && andamento.situacao === "concluida")) {
    return (
      <Janela key="sumiu" titulo={t("Este site não está mais aqui")} fechar={fechar}>
        <p className="abertura">{t("Ele foi removido deste servidor.")}</p>
        <div className="rodape"><Fechar>{t("Fechar")}</Fechar></div>
      </Janela>
    );
  }
  if (!site && consulta.erro) {
    return (
      <Janela key="erro" titulo={t("Não deu para abrir o andamento")} fechar={fechar}>
        <AvisoErro erro={consulta.erro} />
        <div className="rodape"><Fechar>{t("Fechar")}</Fechar><button type="button" className="botao forte" onClick={recomecar}>{t("Tentar de novo")}</button></div>
      </Janela>
    );
  }

  // O destino é testado a cada 30 segundos: a medida feita depois do fim vale mais que a etapa.
  const medida = fimEm && consulta.em && consulta.em >= fimEm && site && !["testando", "nenhum", "pausado"].includes(site.destino.situacao) ? site.destino : null;
  // Se a mudança falhou, a medida é do destino antigo e a etapa é do novo. Com mais de um destino,
  // a etapa fala de todos.
  const falhou = andamento?.situacao === "falhou";
  const medidaDaEtapa = site?.outros_destinos.length || (falhou && ["mudar_destino", "mudar_opcoes"].includes(andamento.operacao)) ? null : medida;
  const etapas = (andamento?.etapas ?? []).map((e): Etapa =>
    e.nome === "dns" && dns ? dns
      : e.nome === "destino" && medidaDaEtapa ? { ...e, estado: medidaDaEtapa.situacao === "fora_do_ar" ? "aviso" : "concluida", ms: medidaDaEtapa.ms, causa: medidaDaEtapa.causa }
      : e);
  const fora = medida ? medida.situacao === "fora_do_ar" : etapas.some((e) => e.nome === "destino" && e.estado === "aviso");
  const etapaDNS = etapas.find((e) => e.nome === "dns") ?? dns;
  const registro = etapaDNS?.registro;
  const noAr = !!fimEm && site?.estado === "no_ar";
  const [titulo, texto] = andamento ? textos(andamento, site?.endereco ?? t("o site"), site, fora, !!registro) : [site?.endereco ?? t("Abrindo o site"), t("Buscando o andamento.")];
  const link = site && linkDoSite(site.url, site.endereco);

  return (
    <Janela key="andamento" titulo={titulo} fechar={fechar}>
      <p className="abertura">{texto}</p>
      {aviso && <Aviso tipo="alerta"><TextoCausa causa={aviso} /></Aviso>}
      {/* Único anúncio do resultado para o leitor de tela. Espera a lista, que decide o título. */}
      <p className="so-leitor" role="status">{fimEm && consulta.em && consulta.em >= fimEm && andamento && `${titulo}. ${andamento.causa ? frase(andamento.causa.erro) : texto}`}</p>
      <SemAtualizar erro={consulta.erro} em={consulta.em} />
      {fluxo === "caido" && !fimEm && !consulta.erro && (
        <Aviso tipo="alerta">
          <strong>{t("O acompanhamento não respondeu.")}</strong> {t("O que foi pedido continua no servidor. A tela tenta de novo sozinha.")}{" "}
          <button type="button" className="link" onClick={recomecar}>{t("Tentar de novo")}</button>
        </Aviso>
      )}
      {!andamento && fluxo !== "caido" && <div className="painel ossos" aria-hidden="true">{[1, 2, 3, 4].map((i) => <div key={i} className="osso" />)}</div>}
      {etapas.length > 0 && <ul className="painel etapas">{etapas.map((e) => <LinhaEtapa key={e.nome} etapa={e} site={site} pausando={andamento?.operacao === "pausar"} />)}</ul>}

      {falhou && andamento.causa && <Aviso tipo="erro"><TextoCausa causa={andamento.causa} /></Aviso>}
      {/* Uma seção só, com ou sem registro: o botão é sempre o mesmo e não perde o foco. */}
      {noAr && (
        <section className={`painel ${registro ? "registro" : "linha-dns"}`} aria-label={t("DNS do domínio")}>
          {registro ? (
            <>
              <h2>{t("Crie este registro no DNS do domínio")}</h2>
              <p className="fraco">{t("Na Cloudflare, abra o domínio, entre em DNS e adicione um registro com estes valores. A mudança pode levar alguns minutos para valer.")}</p>
              <dl>
                <Copiar nome={t("Tipo")} valor={registro.tipo} />
                <Copiar nome={t("Nome")} valor={registro.nome} />
                <Copiar nome={t("Valor")} valor={registro.valor} />
              </dl>
            </>
          ) : <div className="fraco">{resultadoDNS(etapaDNS)}</div>}
          <button type="button" className={`botao ${registro ? "forte" : ""}`} aria-disabled={!!ocupado} onClick={conferirDNS}>{ocupado === "dns" ? t("Conferindo") : t("Conferir de novo")}</button>
        </section>
      )}
      {/* Vazio durante a espera, para um resultado igual ao anterior também ser anunciado. */}
      <p className="so-leitor" role="status">{dns && !ocupado && !erro && resultadoDNS(dns)}</p>
      {site?.destino.sem_criptografia && fimEm && <SemCriptografia />}
      {site?.destino.cert_proprio && fimEm && <CertProprio />}
      <AvisoErro erro={erro} />
      <div className="rodape">
        <Fechar>{t("Fechar")}</Fechar>
        {noAr && link && <a className={`botao ${fora || registro ? "" : "forte"}`} href={link} target="_blank" rel="noreferrer">{t("Abrir site")}<span className="so-leitor"> {t("(abre em outra aba)")}</span></a>}
        {falhou && site?.estado === "nao_publicado" && (
          <>
            {site.trocar_token && <button type="button" className="botao" onClick={() => setTrocando(true)}>{site.token_id ? t("Trocar token") : t("Conectar conta")}</button>}
            <button type="button" className="botao forte" aria-disabled={!!ocupado} onClick={tentar}>{ocupado === "publicar" ? t("Pedindo") : t("Tentar de novo")}</button>
          </>
        )}
      </div>
    </Janela>
  );
}

function resultadoDNS(etapa: Etapa | null): string {
  if (etapa?.estado === "concluida") return t("O DNS aponta para o lugar certo.");
  return etapa?.causa ? `${frase(etapa.causa.erro)} ${frase(etapa.causa.acao)}` : t("Confira se o DNS do domínio aponta para este servidor.");
}

function LinhaEtapa({ etapa, site, pausando }: { etapa: Etapa; site?: Site; pausando: boolean }) {
  const { nome, estado, causa } = etapa;
  const aoLado: Record<Etapa["estado"], ReactNode> = {
    espera: t("Na espera"),
    andamento: t("Em andamento"),
    aviso: t("Atenção"),
    erro: t("Falhou"),
    concluida: nome === "destino" ? `${etapa.ms} ms`
      : nome === "certificado" && site?.certificado ? t("válido até %s", dataCurta(site.certificado.fim))
      : nome === "publicacao" && site && !pausando ? t("porta %s", URL.parse(site.url)?.port || 443) : "",
  };
  return (
    <li className={estado === "espera" ? "na-espera" : ""}>
      <Icone tipo={icones[estado]} />
      <span>
        {(pausando ? [t("Pausar o site"), t("Site em pausa")] : nomes()[nome])[estado === "concluida" ? 1 : 0]}
        {/* A causa do erro aparece embaixo, com o que fazer. */}
        {causa && estado === "aviso" && <small><TextoCausa causa={causa} /></small>}
      </span>
      <span>{aoLado[estado]}</span>
    </li>
  );
}
