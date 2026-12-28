import { type MouseEvent, type RefObject, useEffect, useRef, useState } from "react";
import { type ErroApi, type Lugares, pedir } from "../api";
import { contar, frase, horaMinuto, nomePais, numero, visivel } from "../formato";
import { useConsulta, useLembrado, useRola } from "../ganchos";
import { casador, corDe, type Desenho, type Faixa, faixas, type Forma, type Linha, linhas } from "../mapa";
import { Bandeira } from "./basicos";

const PERIODOS = [
  { dias: 30, nome: "30 dias", quando: "nos últimos 30 dias" }, { dias: 60, nome: "60 dias", quando: "nos últimos 60 dias" }, { dias: 90, nome: "90 dias", quando: "nos últimos 90 dias" },
  { dias: 120, nome: "120 dias", quando: "nos últimos 120 dias" }, { dias: 180, nome: "6 meses", quando: "nos últimos 6 meses" }, { dias: 365, nome: "1 ano", quando: "no último ano" },
];
/** O mesmo do Painel. */
const INTERVALO = 15_000;
const NENHUMA: Forma[] = [];

const visitantes = (n: number) => contar(n, "visitante", "visitantes");
const rota = (dias: number, pais: string) => `/api/mapa?${new URLSearchParams({ dias: String(dias), ...(pais && { pais }) })}`;

/** Uma rota por linha: o estado que a base escreve de dois jeitos soma as cidades dos dois. */
async function buscarLugares(rotas: string): Promise<Lugares> {
  const partes = await Promise.all(rotas.split("\n").map((r) => pedir<Lugares>("GET", r)));
  const totais = new Map<string, number>();
  for (const { nome, total } of partes.flatMap((p) => p.lugares)) totais.set(nome, (totais.get(nome) ?? 0) + total);
  const soma = (campo: "fora" | "local" | "desconhecido") => partes.reduce((s, p) => s + p[campo], 0);
  return { lugares: [...totais].map(([nome, total]) => ({ nome, total })), fora: soma("fora"), local: soma("local"), desconhecido: soma("desconhecido") };
}

/** Os mapas não mudam: cada um é baixado uma vez. */
const guardados = new Map<string, Desenho>();
async function buscarDesenho(caminho: string) {
  const desenho = guardados.get(caminho) ?? await pedir<Desenho>("GET", caminho);
  guardados.set(caminho, desenho);
  return desenho;
}

type Lugar = { pais: string; estado: string };
type Ir = (para: Lugar) => void;

export function Mapa() {
  const [dias, setDias] = useLembrado("mapa-periodo", 30, (d) => PERIODOS.some((p) => p.dias === d));
  const [{ pais, estado }, setLugar] = useState<Lugar>({ pais: "", estado: "" });
  const atual = useRef<HTMLElement>(null);
  const andou = useRef(false);
  const mundo = useConsulta<Desenho>("/mapa/mundo.json", INTERVALO, buscarDesenho);
  const ir: Ir = (para) => {
    andou.current = true;
    setLugar(para);
  };
  // O que foi clicado saiu da tela: o foco vai para o nome do lugar aberto.
  useEffect(() => {
    if (!andou.current) return;
    andou.current = false;
    atual.current!.focus({ preventScroll: true });
    atual.current!.closest("ol")!.scrollIntoView({ block: "nearest" });
  }, [pais, estado]);
  const trilha = [{ nome: "Mundo", para: { pais: "", estado: "" } }, ...(pais ? [{ nome: nomePais(pais), para: { pais, estado: "" } }] : []), ...(estado ? [{ nome: visivel(estado), para: { pais, estado } }] : [])];
  return (
    <section className="painel mapa" aria-labelledby="titulo-mapa">
      <div className="topo-painel">
        <div>
          <h2 id="titulo-mapa">De onde acessam</h2>
          <p className="fraco">Visitantes únicos por dia {PERIODOS.find((p) => p.dias === dias)!.quando}. Cada endereço conta uma vez por dia em cada site.</p>
        </div>
        <select className="botao" aria-label="Período do mapa" value={dias} onChange={(e) => setDias(Number(e.target.value))}>
          {PERIODOS.map((p) => <option key={p.dias} value={p.dias}>{p.nome}</option>)}
        </select>
      </div>
      <ol className="trilha" aria-label="Lugar aberto no mapa">
        {trilha.map(({ nome, para }, i) => (
          <li key={i}>{i === trilha.length - 1
            ? <b ref={atual} tabIndex={-1} aria-current="location"><bdi>{nome}</bdi></b>
            : <button type="button" className="link" onClick={() => ir(para)}>{nome}</button>}</li>
        ))}
      </ol>
      <Nivel key={pais} dias={dias} pais={pais} estado={estado} mundo={mundo} ir={ir} />
    </section>
  );
}

type NivelProps = { dias: number; pais: string; estado: string; mundo: ReturnType<typeof useConsulta<Desenho>>; ir: Ir };

/** O mundo ou um país. Com um estado aberto, o mapa continua o do país. */
function Nivel({ dias, pais, estado, mundo, ir }: NivelProps) {
  const caminho = rota(dias, pais);
  const consulta = useConsulta<Lugares>(caminho, INTERVALO, buscarLugares);
  const doPais = useConsulta<Desenho>(pais && mundo.dados?.paises!.includes(pais) ? `/mapa/${pais}.json` : null, INTERVALO, buscarDesenho);
  const desenho = pais ? doPais : mundo;
  const semMapa = !!pais && !!mundo.dados && !mundo.dados.paises!.includes(pais);
  const [vista, setVista] = useState<Vista | null>(null);
  const formas = desenho.dados?.formas ?? NENHUMA;
  const { dados, de, erro } = consulta;
  const lista = dados ? linhas(dados.lugares, formas) : [];
  // Em outro período a base pode usar outro nome para o mesmo estado: a forma é que não muda.
  const aberta = estado ? casador(formas)(estado) : undefined;
  const nomes = lista.find((l) => (aberta ? l.forma === aberta : l.nome === estado))?.nomes.toSorted() ?? [estado];
  if (!dados || (erro && de !== caminho)) return erro ? <Falha erro={erro} tentar={consulta.recarregar} /> : <Carregando />;
  const abrir = (l: Linha) => {
    setVista(null);
    ir(pais ? { pais, estado: l.nome } : { pais: l.nome, estado: "" });
  };
  return (
    <div className="nivel" aria-busy={de !== caminho}>
      {desenho.dados && <Formas desenho={desenho.dados} pais={pais} lista={lista} estado={estado} aberta={aberta} vista={vista} ver={setVista} abrir={abrir} />}
      {!desenho.dados && !semMapa && (desenho.erro || mundo.erro ? <Falha erro={(desenho.erro ?? mundo.erro)!} oQue="O mapa não carregou." tentar={desenho.erro ? desenho.recarregar : mundo.recarregar} /> : <Carregando />)}
      {semMapa && <p className="dica fora-do-mapa">Este país não tem mapa por estado.</p>}
      {estado
        ? <Cidades key={estado} rotas={nomes.map((n) => `${de}&${new URLSearchParams({ estado: n })}`).join("\n")} />
        : <>
          <ForaDoMapa dados={dados} pais={pais} lista={desenho.dados ? lista : []} />
          <Barras titulo={!pais ? "Países" : pais === "BR" ? "Estados" : "Estados e províncias"} lista={lista} pais={!pais} vista={vista?.forma} ver={(l) => setVista(l && l.forma ? { forma: l.forma } : null)} abrir={abrir} vazia={dados} />
          <Velhos consulta={consulta} />
        </>}
    </div>
  );
}

function Cidades({ rotas }: { rotas: string }) {
  const consulta = useConsulta<Lugares>(rotas, INTERVALO, buscarLugares);
  const { dados, de, erro } = consulta;
  if (!dados || (erro && de !== rotas)) return erro ? <Falha erro={erro} tentar={consulta.recarregar} /> : <p className="fraco fora-do-mapa" role="status">Carregando as cidades.</p>;
  const { fora, desconhecido } = dados;
  return (
    <div className="nivel" aria-busy={de !== rotas}>
      <Barras titulo="Cidades" lista={linhas(dados.lugares, NENHUMA)} vazia={dados} />
      {fora > 0 && <p className="dica fora-do-mapa">E mais {visitantes(fora)} em cidades menores.</p>}
      {desconhecido > 0 && <p className="dica fora-do-mapa">{visitantes(desconhecido)} sem cidade conhecida.</p>}
      <Velhos consulta={consulta} />
    </div>
  );
}

const Velhos = ({ consulta: { erro, em } }: { consulta: { erro?: ErroApi; em?: Date } }) => (
  <div role="status">{erro && em && <p className="dica fora-do-mapa">Sem notícias novas: estes números são das {horaMinuto(em)}. Esta tela tenta de novo sozinha.</p>}</div>
);

const Falha = ({ erro, oQue, tentar }: { erro: ErroApi; oQue?: string; tentar: () => void }) => (
  <div className="falha-mapa" role="alert">
    <p><strong>{oQue ?? frase(erro.causa.erro)}</strong> <span className="fraco">{oQue && frase(erro.causa.erro)} {frase(erro.causa.acao)}</span></p>
    <button type="button" className="botao" onClick={tentar}>Tentar de novo</button>
  </div>
);

const Carregando = () => <><div className="osso osso-mapa" aria-hidden="true" /><p className="so-leitor" role="status">Carregando o mapa.</p></>;

/** x e y só com o mouse ou o dedo. Pelas barras, a etiqueta fica no meio da forma. */
type Vista = { forma: Forma; x?: number; y?: number };
type FormasProps = { desenho: Desenho; pais: string; lista: Linha[]; estado: string; aberta?: Forma; vista: Vista | null; ver: (v: Vista | null) => void; abrir: (l: Linha) => void };

function Formas({ desenho: { largura, altura, formas, quadros }, pais, lista, estado, aberta, vista, ver, abrir }: FormasProps) {
  const quadro = useRef<HTMLDivElement>(null);
  const porForma = new Map(lista.map((l) => [l.forma, l]));
  const cortes = faixas(lista.filter((l) => l.forma).map((l) => l.total));
  const apontar = (forma: Forma) => (e: MouseEvent) => {
    const { left, top } = quadro.current!.getBoundingClientRect();
    ver({ forma, x: e.clientX - left, y: e.clientY - top });
  };
  return (
    <>
      <div className="quadro-mapa" ref={quadro}>
        <svg viewBox={`0 0 ${largura} ${altura}`} role="img" aria-label={`${pais ? `Mapa de ${nomePais(pais)} por estado` : "Mapa do mundo por país"}. ${estado ? `A lista abaixo é das cidades de ${visivel(estado)}` : "A lista abaixo tem os mesmos números"}.`} onMouseLeave={() => ver(null)}>
          {quadros?.map(([x, y, l, a], i) => <rect key={i} x={x} y={y} width={l} height={a} rx="12" />)}
          {formas.map((f, i) => {
            const linha = porForma.get(f);
            const cor = linha && corDe(linha.total, cortes);
            const abre = linha && f !== aberta;
            return <path key={i} d={f.d} className={`${cor === undefined ? "" : `cor-${cor}`} ${abre ? "abre-lugar" : ""}`}
              onMouseMove={apontar(f)} onClick={abre ? () => abrir(linha) : apontar(f)} />;
          })}
          {aberta && <path className="contorno halo" d={aberta.d} />}
          {[aberta, vista?.forma].map((f, i) => f && <path key={`c${i}`} className="contorno" d={f.d} />)}
        </svg>
        {vista && <Etiqueta vista={vista} quadro={quadro} indice={formas.indexOf(vista.forma)} nome={nomeDe(porForma.get(vista.forma)?.nome ?? vista.forma.n, !pais)} total={porForma.get(vista.forma)?.total ?? 0} />}
      </div>
      {cortes.length > 0 && <Legenda cortes={cortes} />}
    </>
  );
}

/** Terra sem código de país, como a geleira de Siachen, fica com o nome que tem. */
const nomeDe = (nome: string, pais: boolean) => (pais && /^[A-Z]{2}$/.test(nome) ? nomePais(nome) : visivel(nome));

function Etiqueta({ vista: { forma, x, y }, quadro, indice, nome, total }: { vista: Vista; quadro: RefObject<HTMLDivElement | null>; indice: number; nome: string; total: number }) {
  const [meio, setMeio] = useState<{ x: number; y: number } | null>(null);
  useEffect(() => {
    const q = quadro.current!.getBoundingClientRect();
    const f = quadro.current!.querySelectorAll("path")[indice]!.getBoundingClientRect();
    setMeio({ x: f.left + f.width / 2 - q.left, y: f.top + f.height / 2 - q.top });
  }, [forma, quadro, indice]);
  const onde = x === undefined ? meio : { x, y: y! };
  if (!onde) return null;
  return (
    <div className={`etiqueta ${onde.y < 70 ? "embaixo" : ""}`} aria-hidden="true" style={{ left: `clamp(100px, ${onde.x}px, 100% - 100px)`, top: onde.y }}>
      <b>{total ? visitantes(total) : "Nenhum visitante"}</b><span><bdi>{nome}</bdi></span>
    </div>
  );
}

const Legenda = ({ cortes }: { cortes: Faixa[] }) => (
  <ul className="legenda" aria-label="Cores do mapa, em visitantes">
    <li><i />Nenhum</li>
    {cortes.map(({ de, cor }, i) => {
      const ate = cortes[i + 1] && cortes[i + 1]!.de - 1;
      return <li key={cor}><i className={`cor-${cor}`} />{ate === undefined ? `${numero(de)} ou mais` : ate === de ? numero(de) : `${numero(de)} a ${numero(ate)}`}</li>;
    })}
  </ul>
);

const NOMES = new Intl.ListFormat("pt-BR");
/** Quantos nomes sem forma cabem no texto. Todos estão nas barras. */
const SOLTAS = 5;

function ForaDoMapa({ dados: { local, desconhecido, fora }, pais, lista }: { dados: Lugares; pais: string; lista: Linha[] }) {
  const soma = (l: Linha[]) => l.reduce((s, { total }) => s + total, 0);
  const soltas = lista.filter((l) => !l.forma);
  const sem = desconhecido + fora + soma(soltas), todos = desconhecido + fora + soma(lista);
  const partes = [
    ...(local ? [`${visitantes(local)} da rede local`] : []),
    ...(desconhecido ? [`${visitantes(desconhecido)} ${pais ? "sem estado conhecido" : "sem localização"}`] : []),
    ...(fora ? [`${visitantes(fora)} de outros lugares`] : []),
    ...soltas.slice(0, SOLTAS).map((l) => `${nomeDe(l.nome, !pais)} (${numero(l.total)})`),
    ...(soltas.length > SOLTAS ? [`${contar(soltas.length - SOLTAS, "outro lugar", "outros lugares")} da lista abaixo (${numero(soma(soltas.slice(SOLTAS)))})`] : []),
  ];
  return partes.length > 0 && <p className="dica fora-do-mapa">{pais && lista.length > 0 && sem > todos / 2 && <strong>A maior parte não aparece no mapa: {numero(sem)} de {visitantes(todos)}. </strong>}Fora do mapa: {NOMES.format(partes)}.</p>;
}

type BarrasProps = { titulo: string; lista: Linha[]; vazia: Lugares; /** Os nomes são códigos de país. */ pais?: boolean; vista?: Forma; ver?: (l: Linha | null) => void; abrir?: (l: Linha) => void };

function Barras({ titulo, lista, vazia, pais = false, vista, ver, abrir }: BarrasProps) {
  const ul = useRef<HTMLUListElement>(null);
  const rola = useRola(ul, lista.length);
  if (!lista.length) {
    return vazia.local + vazia.desconhecido > 0
      ? <p className="fraco fora-do-mapa">Nenhum visitante com lugar conhecido neste período.</p>
      : !abrir ? <p className="fraco fora-do-mapa">Nenhum visitante deste estado neste período.</p>
      : <div className="falha-mapa"><p><strong>Ainda não há visitantes</strong><br /><span className="fraco">Quando alguém abrir um site, o lugar aparece aqui.</span></p></div>;
  }
  return (
    <>
      <h3 id="titulo-lugares">{titulo}</h3>
      <ul className="lugares" ref={ul} tabIndex={rola && !abrir ? 0 : undefined} aria-labelledby="titulo-lugares">
        {lista.map((l) => {
          const dentro = (
            <>
              <span>{pais && <span className="bandeira" aria-hidden="true"><Bandeira pais={l.nome} /></span>}<bdi>{nomeDe(l.nome, pais)}</bdi></span>
              <i style={{ width: `${Math.max(1, (l.total / lista[0]!.total) * 100)}%` }} />
              <b>{numero(l.total)}<span className="so-leitor"> {l.total === 1 ? "visitante" : "visitantes"}</span></b>
            </>
          );
          return (
            <li key={l.nome}>{abrir
              ? <button type="button" className={`lugar ${l.forma && l.forma === vista ? "vista" : ""}`} onClick={() => abrir(l)} onMouseEnter={() => ver!(l)} onMouseLeave={() => ver!(null)} onFocus={() => ver!(l)} onBlur={() => ver!(null)}>{dentro}</button>
              : <div className="lugar">{dentro}</div>}</li>
          );
        })}
      </ul>
    </>
  );
}
