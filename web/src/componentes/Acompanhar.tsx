import { type ReactNode, useEffect, useState } from "react";
import { type Andamento, type Causa, type ErroApi, type Etapa, LIMITE_DNS, pedir, type Site, type Sites } from "../api";
import { dataCurta, frase, linkDoSite } from "../formato";
import { useConsulta, useFluxo } from "../ganchos";
import { Aviso, AvisoErro, Copiar, Icone, SemAtualizar, TextoCausa, type TipoIcone } from "./basicos";
import { CertProprio, SemCriptografia } from "./Destino";
import { Fechar, Janela } from "./Janela";
import { TrocarToken } from "./Token";

const icones: Record<Etapa["estado"], TipoIcone> = { espera: "espera", andamento: "andamento", concluida: "ok", aviso: "alerta", erro: "erro" };
const nomes: Record<Etapa["nome"], [fazendo: string, feito: string]> = {
  destino: ["Testar o destino", "Destino respondendo"],
  certificado: ["Emitir o certificado", "Certificado pronto"],
  publicacao: ["Publicar o site", "Site publicado"],
  dns: ["Conferir o DNS", "DNS apontando para o lugar certo"],
  remocao: ["Remover o site", "Site removido"],
};

/** Título e texto de cada momento de uma operação. */
function textos(a: Andamento, nome: string, site: Site | undefined, fora: boolean, faltaDNS: boolean): [titulo: string, texto: string] {
  const naFila = a.situacao === "andamento" && a.etapas.length > 0 && a.etapas.every((e) => e.estado === "espera");
  const espera = "Outra mudança está terminando. Esta é a próxima da fila.";
  if (a.operacao === "remover") {
    return a.situacao === "falhou" ? [`${nome} não foi removido`, "Ele continua como estava."] : [`Removendo ${nome}`, naFila ? espera : "Ele sai da lista quando terminar."];
  }
  if (a.operacao === "pausar") {
    if (a.situacao === "andamento") return [`Pausando ${nome}`, naFila ? espera : "O site atende até a mudança terminar."];
    if (a.situacao === "falhou") return [`${nome} não foi pausado`, "Ele continua no ar."];
  } else if (a.operacao === "continuar") {
    if (a.situacao === "andamento") return [`Tirando ${nome} da pausa`, naFila ? espera : "O aviso de pausa fica até a mudança terminar."];
    if (a.situacao === "falhou") return [`${nome} não saiu da pausa`, "Quem abrir ainda vê o aviso."];
  } else if (a.operacao === "mudar_destino") {
    if (a.situacao === "andamento") return [`Mudando o destino de ${nome}`, naFila ? espera : site?.pausado ? "O site segue em pausa." : "O destino atual atende até a mudança terminar."];
    if (a.situacao === "falhou") return [`O destino de ${nome} não mudou`, "O destino anterior continua valendo."];
    if (site?.estado === "nao_publicado") return [`${nome} mudou de destino`, "O destino novo vale na próxima publicação."];
    if (site?.pausado) return [`${nome} mudou de destino`, "O destino novo vale quando o site sair da pausa."];
  } else if (a.operacao === "mudar_certificado") {
    if (a.situacao === "andamento") return [`Mudando o certificado de ${nome}`, naFila ? espera : "O certificado atual atende até a mudança terminar."];
    if (a.situacao === "falhou") return [`O certificado de ${nome} não mudou`, "O certificado anterior continua valendo."];
    if (site?.estado === "nao_publicado") return [`${nome} mudou de certificado`, "O certificado novo vale na próxima publicação."];
    if (site?.pausado) return [`${nome} mudou de certificado`, "O certificado novo já vale. O site segue em pausa."];
  } else if (a.operacao === "mudar_opcoes") {
    if (a.situacao === "andamento") return [`Mudando as opções de ${nome}`, naFila ? espera : "As opções atuais valem até a mudança terminar."];
    if (a.situacao === "falhou") return [`As opções de ${nome} não mudaram`, "As opções anteriores continuam valendo."];
    if (site?.estado === "nao_publicado") return [`${nome} mudou de opções`, "As opções novas valem na próxima publicação."];
    if (site?.pausado) return [`${nome} mudou de opções`, "O site segue em pausa."];
  } else {
    if (a.situacao === "andamento") return [`Publicando ${nome}`, naFila ? espera : "O certificado pode levar alguns minutos. Pode fechar esta janela: o trabalho continua no servidor."];
    if (a.situacao === "falhou") return [`${nome} não foi publicado`, "Nada mudou nos outros sites deste servidor."];
  }
  if (site?.pausado) return [`${nome} está em pausa`, "Quem abrir vê um aviso. As configurações ficam guardadas."];
  if (fora) return ["Publicado, destino fora do ar", `${nome} só abre quando o destino responder${faltaDNS ? " e o DNS estiver criado" : ""}.`];
  if (a.operacao === "mudar_destino") return [`${nome} mudou de destino`, site?.destino.url ? `Os hits agora vão para ${site.destino.url}.` : ""];
  if (a.operacao === "mudar_opcoes") return [`${nome} mudou de opções`, "As opções novas já valem."];
  return [`${nome} está no ar`, faltaDNS ? "Falta só o DNS, para as pessoas chegarem até ele." : "O certificado será renovado automaticamente."];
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
      <Janela key="sumiu" titulo="Este site não está mais aqui" fechar={fechar}>
        <p className="abertura">Ele foi removido deste servidor.</p>
        <div className="rodape"><Fechar>Fechar</Fechar></div>
      </Janela>
    );
  }
  if (!site && consulta.erro) {
    return (
      <Janela key="erro" titulo="Não deu para abrir o andamento" fechar={fechar}>
        <AvisoErro erro={consulta.erro} />
        <div className="rodape"><Fechar>Fechar</Fechar><button type="button" className="botao forte" onClick={recomecar}>Tentar de novo</button></div>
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
  const [titulo, texto] = andamento ? textos(andamento, site?.endereco ?? "o site", site, fora, !!registro) : [site?.endereco ?? "Abrindo o site", "Buscando o andamento."];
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
          <strong>O acompanhamento não respondeu.</strong> O que foi pedido continua no servidor. A tela tenta de novo sozinha.{" "}
          <button type="button" className="link" onClick={recomecar}>Tentar de novo</button>
        </Aviso>
      )}
      {!andamento && fluxo !== "caido" && <div className="painel ossos" aria-hidden="true">{[1, 2, 3, 4].map((i) => <div key={i} className="osso" />)}</div>}
      {etapas.length > 0 && <ul className="painel etapas">{etapas.map((e) => <LinhaEtapa key={e.nome} etapa={e} site={site} pausando={andamento?.operacao === "pausar"} />)}</ul>}

      {falhou && andamento.causa && <Aviso tipo="erro"><TextoCausa causa={andamento.causa} /></Aviso>}
      {/* Uma seção só, com ou sem registro: o botão é sempre o mesmo e não perde o foco. */}
      {noAr && (
        <section className={`painel ${registro ? "registro" : "linha-dns"}`} aria-label="DNS do domínio">
          {registro ? (
            <>
              <h2>Crie este registro no DNS do domínio</h2>
              <p className="fraco">Na Cloudflare, abra o domínio, entre em DNS e adicione um registro com estes valores. A mudança pode levar alguns minutos para valer.</p>
              <dl>
                <Copiar nome="Tipo" valor={registro.tipo} />
                <Copiar nome="Nome" valor={registro.nome} />
                <Copiar nome="Valor" valor={registro.valor} />
              </dl>
            </>
          ) : <div className="fraco">{resultadoDNS(etapaDNS)}</div>}
          <button type="button" className={`botao ${registro ? "forte" : ""}`} aria-disabled={!!ocupado} onClick={conferirDNS}>{ocupado === "dns" ? "Conferindo" : "Conferir de novo"}</button>
        </section>
      )}
      {/* Vazio durante a espera, para um resultado igual ao anterior também ser anunciado. */}
      <p className="so-leitor" role="status">{dns && !ocupado && !erro && resultadoDNS(dns)}</p>
      {site?.destino.sem_criptografia && fimEm && <SemCriptografia />}
      {site?.destino.cert_proprio && fimEm && <CertProprio />}
      <AvisoErro erro={erro} />
      <div className="rodape">
        <Fechar>Fechar</Fechar>
        {noAr && link && <a className={`botao ${fora || registro ? "" : "forte"}`} href={link} target="_blank" rel="noreferrer">Abrir site<span className="so-leitor"> (abre em outra aba)</span></a>}
        {falhou && site?.estado === "nao_publicado" && (
          <>
            {site.trocar_token && <button type="button" className="botao" onClick={() => setTrocando(true)}>{site.token_id ? "Trocar token" : "Conectar conta"}</button>}
            <button type="button" className="botao forte" aria-disabled={!!ocupado} onClick={tentar}>{ocupado === "publicar" ? "Pedindo" : "Tentar de novo"}</button>
          </>
        )}
      </div>
    </Janela>
  );
}

function resultadoDNS(etapa: Etapa | null): string {
  if (etapa?.estado === "concluida") return "O DNS aponta para o lugar certo.";
  return etapa?.causa ? `${frase(etapa.causa.erro)} ${frase(etapa.causa.acao)}` : "Confira se o DNS do domínio aponta para este servidor.";
}

function LinhaEtapa({ etapa, site, pausando }: { etapa: Etapa; site?: Site; pausando: boolean }) {
  const { nome, estado, causa } = etapa;
  const aoLado: Record<Etapa["estado"], ReactNode> = {
    espera: "Na espera",
    andamento: "Em andamento",
    aviso: "Atenção",
    erro: "Falhou",
    concluida: nome === "destino" ? `${etapa.ms} ms`
      : nome === "certificado" && site?.certificado ? `válido até ${dataCurta(site.certificado.fim)}`
      : nome === "publicacao" && site && !pausando ? `porta ${URL.parse(site.url)?.port || 443}` : "",
  };
  return (
    <li className={estado === "espera" ? "na-espera" : ""}>
      <Icone tipo={icones[estado]} />
      <span>
        {(pausando ? ["Pausar o site", "Site em pausa"] : nomes[nome])[estado === "concluida" ? 1 : 0]}
        {/* A causa do erro aparece embaixo, com o que fazer. */}
        {causa && estado === "aviso" && <small><TextoCausa causa={causa} /></small>}
      </span>
      <span>{aoLado[estado]}</span>
    </li>
  );
}
