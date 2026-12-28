import { useRef, useState } from "react";
import type { Conta, Papel, Problema, Resumo, Sites, Visita } from "../api";
import { Aviso, Bandeira, FalhaDeCarga, Ir, SemAtualizar, TextoCausa, Titulo } from "../componentes/basicos";
import { Fluxo } from "../componentes/Fluxo";
import { Globo } from "../componentes/Globo";
import { Horas } from "../componentes/Horas";
import { Mapa } from "../componentes/Mapa";
import { OssosDeVisitas, Visitas } from "../componentes/Visitas";
import { contar, horasDoResumo, linkDoSite, nomePais, numero, porcento } from "../formato";
import { useConsulta, useFluxo, useLembrado, useRola } from "../ganchos";
import { t } from "../i18n";
import { recomecou } from "../trafego";

const NA_LISTA = 5;

function cabeca({ estado, problemas, em_pausa }: Resumo["geral"], papel: Papel): [titulo: string, texto: string] {
  switch (estado) {
    case "ok":
      if (em_pausa) return [contar(em_pausa, t("site em pausa"), t("sites em pausa")), t("Fora isso, tudo funcionando.")];
      return [t("Tudo funcionando"), t("Os sites respondem e os certificados estão em dia.")];
    case "verificando": return [t("Conferindo os sites"), t("O resultado aparece aqui em instantes.")];
    case "vazio": return [t("Pronto para começar"), papel === "administrador" ? t("O servidor está no ar e ainda não publica nenhum site.") : t("O servidor está no ar e você ainda não tem nenhum site.")];
    case "atencao": {
      const sites = new Set(problemas.filter((p) => p.site_id).map((p) => p.endereco));
      if (problemas.some((p) => p.tipo === "proxy")) return [t("O proxy precisa de atenção"), t("Os sites podem estar fora do ar.")];
      const soltos = problemas.filter((p) => p.tipo === "certificado" && !p.site_id).length;
      if (sites.size === 0 && soltos) return [soltos === 1 ? t("Um certificado precisa de atenção") : t("%s certificados precisam de atenção", soltos), t("Nenhum site no ar usa. Veja abaixo o que fazer.")];
      if (sites.size === 0) return [t("A cópia de segurança diária falhou"), t("Os sites não são afetados. Veja abaixo o que fazer.")];
      return sites.size === 1 ? [t("%s precisa de atenção", [...sites][0]!), t("Veja abaixo o que fazer.")] : [t("%s sites precisam de atenção", sites.size), t("Veja abaixo o que fazer em cada um.")];
    }
  }
}

export function Painel({ conta, adicionar }: { conta: Conta; adicionar: () => void }) {
  const { papel } = conta;
  const { dados, erro, em, recarregar } = useConsulta<Resumo>("/api/resumo", 15_000);
  const [girando, setGirando] = useLembrado("globo-girando", true, (v) => typeof v === "boolean");
  const [parado, setParado] = useState(false);
  const [visitas, setVisitas] = useState<Visita[] | null>(null);
  const [congeladas, setCongeladas] = useState<Visita[] | null>(null);
  const [desde, setDesde] = useState(0);
  const noGlobo = useRef<(v: Visita) => void>(() => {});
  const noCaminho = useRef<(v: Visita) => void>(() => {});
  const semSites = dados?.geral.estado === "vazio" || dados?.sites.length === 0;
  const { queda } = useFluxo(dados && !semSites ? "/api/visitas" : null, ["recentes", "visita"], (evento, corpo) => {
    if (evento === "recentes") {
      const recentes = (corpo as Visita[]).slice(0, NA_LISTA);
      setVisitas(recentes);
      setDesde(recentes[0]?.id ?? 0);
      // Pausado antes da primeira carga: a lista para nela.
      setCongeladas((antes) => (antes && !recomecou(antes[0], corpo as Visita[]) ? antes : recentes));
      return;
    }
    noGlobo.current(corpo as Visita);
    noCaminho.current(corpo as Visita);
    setVisitas((antes) => [corpo as Visita, ...(antes ?? [])].slice(0, NA_LISTA));
  });

  if (!dados && erro) return <FalhaDeCarga erro={erro} tentar={recarregar} />;
  if (!dados) return <Carregando />;
  const leitura = papel === "leitura";
  // Sem notícia nova, a tela não pode continuar dizendo que está tudo bem.
  const [titulo, texto] = erro ? [t("Sem notícias do painel"), t("Isso não quer dizer que os sites pararam.")] : cabeca(dados.geral, papel);
  const lista = parado ? congeladas : visitas;
  const temOQuePausar = parado || dados.total > 0 || !!visitas?.length;
  const pausar = () => {
    setCongeladas(visitas);
    setParado(!parado);
  };
  return (
    <>
      <div className="topo-tela">
        <div><Titulo aba={t("Painel")}>{titulo}</Titulo><p className="fraco">{texto}</p></div>
        {!leitura && <button type="button" className="botao forte" onClick={adicionar}>{t("Adicionar site")}</button>}
      </div>
      <SemAtualizar erro={erro} em={em} />
      {papel === "administrador" && !conta.celular && <Lembrete />}
      {dados.geral.problemas.map((p) => <LinhaProblema key={`${p.tipo}-${p.site_id}-${p.endereco}`} problema={p} leitura={leitura} />)}
      <section className="painel mundo" aria-label={t("Hits em 24 horas")}>
        <div className="numeros"><dl>
          <div><dt>{t("Hits em 24 horas")}</dt><dd className="grande">{numero(dados.total)}</dd></div>
          <div><dt>{t("Atendidos sem erro")}</dt><dd>{dados.total ? porcento(dados.sem_erro, dados.total) : "0"}</dd></div>
          <div><dt>{t("Países")}</dt><dd>{numero(dados.paises.filter((p) => p.pais && p.pais !== "local").length)}</dd></div>
        </dl><p className="dica">{t("Cada pedido conta: páginas, imagens e chamadas de sistemas.")}</p></div>
        <div className="globo">
          <Globo servidor={dados.servidor?.posicao ?? null} girando={girando} receber={noGlobo} />
          <SemPosicao resumo={dados} />
          <button type="button" className="botao pequeno" onClick={() => setGirando(!girando)}>{girando ? t("Parar giro") : t("Girar")}</button>
        </div>
        <Paises paises={dados.paises} />
      </section>
      {semSites ? <SemSites leitura={leitura} adicionar={adicionar} /> : (
        <>
          <section className="painel" aria-labelledby="titulo-fluxo">
            <div className="topo-painel"><h2 id="titulo-fluxo">{t("Caminho dos hits")}</h2>
              <div className="grupo">
                <span className="fraco">{t("Últimas 24 horas")}</span>
                {temOQuePausar && <button type="button" className="botao pequeno" onClick={pausar}>{parado ? t("Continuar") : t("Pausar")}<span className="so-leitor">{t(" o caminho e a lista ao vivo")}</span></button>}
              </div>
            </div>
            {dados.total ? <Fluxo resumo={dados} parado={parado} receber={noCaminho} /> : leitura ? <SemVisitas links={[]} /> : <SemVisitasComLinks />}
          </section>
          <div className="dupla">
            <Horas horas={horasDoResumo(dados.ultima_hora, dados.horas)} />
            <section className="painel" aria-labelledby="titulo-vivo">
              <div className="topo-painel"><h2 id="titulo-vivo">{t("Hits ao vivo")}</h2><Ir para="/trafego" className="link">{t("Ver todos")}</Ir></div>
              <p className="estado-vivo" role="status">{queda || (parado ? t("Lista pausada.") : "")}</p>
              {!lista && <OssosDeVisitas quantos={NA_LISTA} />}
              {lista?.length === 0 && <p className="sem-visitas">{t("Nenhum hit ainda. Abra um dos seus sites e ele aparece aqui.")}</p>}
              {!!lista?.length && <Visitas visitas={lista} desde={desde} />}
            </section>
          </div>
          <Mapa />
        </>
      )}
    </>
  );
}

function Paises({ paises }: { paises: Resumo["paises"] }) {
  const lista = useRef<HTMLUListElement>(null);
  const rola = useRola(lista, paises);
  // Mais de um código pode virar "Desconhecido".
  const totais = new Map<string, number>();
  for (const p of paises) totais.set(nomePais(p.pais), (totais.get(nomePais(p.pais)) ?? 0) + p.total);
  const linhas = [...totais].map(([nome, total]) => ({ nome, total })).filter((l) => l.total > 0).sort((a, b) => b.total - a.total);
  const codigos = new Map(paises.map((p) => [nomePais(p.pais), p.pais]));
  const maior = Math.max(...linhas.map((l) => l.total));
  return (
    <div className="paises">
      <h2>{t("De onde vêm")}</h2>
      <p className="fraco">{t("Hits nas últimas 24 horas. Cada visitante faz vários.")}</p>
      {linhas.length === 0 && <p className="fraco">{t("Os países aparecem com o primeiro hit.")}</p>}
      <ul ref={lista} tabIndex={rola ? 0 : undefined} aria-label={rola ? t("Hits por país") : undefined}>
        {linhas.map((l) => (
          <li key={l.nome}>
            <div><span><span className="bandeira" aria-hidden="true"><Bandeira pais={codigos.get(l.nome)!} /></span>{l.nome}</span><b>{numero(l.total)}</b></div>
            <i style={{ width: `${Math.max(2, (l.total / maior) * 100)}%` }} />
          </li>
        ))}
      </ul>
    </div>
  );
}

/** Sem a posição do servidor não há para onde levar os arcos. Sem a base, nem de onde. */
function SemPosicao({ resumo: { servidor, paises } }: { resumo: Resumo }) {
  if (servidor?.posicao) return null;
  const semBase = !servidor && paises.length > 0 && paises.every((p) => !p.pais || p.pais === "local");
  return <p className="sem-posicao">{semBase ? t("Sem a base de localização, o globo não mostra os hits.") : t("Sem a posição do servidor, o globo não mostra os arcos.")}</p>;
}

const SemSites = ({ leitura, adicionar }: { leitura: boolean; adicionar: () => void }) => (
  <div className="painel vazio">
    <h2>{t("Nenhum site por aqui ainda")}</h2>
    <p className="fraco">{leitura
      ? t("Quando um administrador liberar um site para você, os hits aparecem no globo e no caminho aqui embaixo.")
      : t("Conheça o painel com calma. Quando adicionar um site, os hits aparecem no globo e no caminho aqui embaixo.")}</p>
    {!leitura && <button type="button" className="botao" onClick={adicionar}>{t("Adicionar site")}</button>}
  </div>
);

function SemVisitasComLinks() {
  const { dados } = useConsulta<Sites>("/api/sites", 15_000);
  const links = (dados?.sites ?? []).flatMap((s) => {
    const href = s.estado === "no_ar" && linkDoSite(s.url, s.endereco);
    return href ? [{ nome: s.endereco, href }] : [];
  });
  return <SemVisitas links={links} />;
}

function SemVisitas({ links }: { links: { nome: string; href: string }[] }) {
  return (
    <div className="convite">
      <p><strong>{t("Nenhum hit nas últimas 24 horas.")}</strong></p>
      <p className="fraco">{t("Quando alguém abrir um site, o caminho do hit aparece aqui, do visitante até o destino.")}{links.length > 0 && t(" Abra um site para ver o primeiro.")}</p>
      <div className="grupo">
        {links.slice(0, 3).map((l) => <a key={l.nome} className="botao" href={l.href} target="_blank" rel="noreferrer">{t("Abrir %s", l.nome)}<span className="so-leitor">{t(" (abre em outra aba)")}</span></a>)}
      </div>
    </div>
  );
}

const DISPENSADO = "lembrete-celular";
const TRINTA_DIAS = 30 * 86_400_000;

/** Dispensado, volta depois de 30 dias neste navegador. Em Configurações o código continua como desligado. */
function Lembrete() {
  const [visivel, setVisivel] = useState(() => {
    try {
      return Date.now() - Number(localStorage.getItem(DISPENSADO)) > TRINTA_DIAS;
    } catch {
      return true;
    }
  });
  if (!visivel) return null;
  const dispensar = () => {
    setVisivel(false);
    document.querySelector("h1")?.focus({ preventScroll: true });
    try {
      localStorage.setItem(DISPENSADO, String(Date.now()));
    } catch {
      // Sem localStorage, a escolha vale até fechar a página.
    }
  };
  return (
    <section className="painel lembrete" aria-label={t("Lembrete")}>
      <p><strong>{t("Proteja sua entrada com um código no celular.")}</strong> <span className="fraco">{t("Assim, quem descobrir sua senha não entra.")}</span></p>
      <div className="grupo"><button type="button" className="botao quieto" onClick={dispensar}>{t("Agora não")}</button><Ir para="/configuracoes" className="botao">{t("Ligar em Configurações")}</Ir></div>
    </section>
  );
}

const LinhaProblema = ({ problema: { tipo, site_id, endereco, causa, enviar_novo }, leitura }: { problema: Problema; leitura: boolean }) => (
  <Aviso tipo="erro">
    {endereco && <><b><bdi>{endereco}</bdi></b><br /></>}
    {causa ? <TextoCausa causa={causa} /> : t("Algo não terminou como esperado.")}{" "}
    {site_id > 0 && !leitura && <Ir para="/sites" className="link">{t("Ver em Sites")}</Ir>}
    {tipo === "certificado" && (enviar_novo > 0 || !site_id) && <> <Ir para="/certificados" className="link">{enviar_novo ? t("Enviar um novo") : t("Ver em Certificados")}</Ir></>}
    {tipo === "copia" && <Ir para="/configuracoes" className="link">{t("Ver em Configurações")}</Ir>}
  </Aviso>
);

const Carregando = () => (
  <>
    <div className="topo-tela"><div><Titulo aba={t("Painel")}>{t("Conferindo os sites")}</Titulo><p className="fraco">{t("Carregando os números.")}</p></div></div>
    <div aria-hidden="true">
      <div className="painel espaco-mundo"><div className="osso" /></div>
      <div className="painel espaco"><div className="osso" /></div>
    </div>
  </>
);
