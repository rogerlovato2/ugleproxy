import { type RefObject, useEffect, useEffectEvent, useRef, useState } from "react";
import { type ErroApi, pedir, type Resumo, type Trafego as Pagina, type Visita } from "../api";
import { AvisoErro, Titulo } from "../componentes/basicos";
import { OssosDeVisitas, Visitas } from "../componentes/Visitas";
import { contar, visivel } from "../formato";
import { useConsulta, useFluxo, useNaTela } from "../ganchos";
import { t } from "../i18n";
import { type Filtro, juntar, maisNova, passa, recomecou, rotaTrafego, SEM_FILTRO } from "../trafego";

/** Quantas visitas ao vivo ficam guardadas para juntar com a página que está vindo. */
const GUARDADAS = 50;

export function Trafego() {
  const { dados: resumo, erro } = useConsulta<Resumo>("/api/resumo", 60_000);
  const [filtro, setFiltro] = useState(SEM_FILTRO);
  const [parado, setParado] = useState(false);
  const mudar = (parte: Partial<Filtro>) => setFiltro({ ...filtro, ...parte });
  const pais = resumo?.servidor?.pais;
  const vivas = useRef<Visita[]>([]);
  const receber = useRef<Receber>(() => {});
  // Fica aqui, e não na lista, para a troca de filtro não abrir o canal de novo.
  const { estado, queda } = useFluxo("/api/visitas", ["recentes", "visita"], (evento, corpo) => {
    const chegaram = evento === "recentes" ? (corpo as Visita[]) : [corpo as Visita];
    vivas.current = evento === "recentes" ? chegaram : [...chegaram, ...vivas.current].slice(0, GUARDADAS);
    receber.current(evento, chegaram);
  });
  const motivo = !resumo && erro ? "sem-filtros" : undefined;
  const limpar = () => {
    setFiltro(SEM_FILTRO);
    // O botão que limpou some junto com o aviso.
    document.querySelector("h1")?.focus({ preventScroll: true });
  };
  return (
    <>
      <div className="topo-tela">
        <div><Titulo aba={t("Tráfego")}>{t("Tráfego")}</Titulo><p className="fraco">{t("Os hits mais recentes, na hora em que chegam.")}</p></div>
        <div className="filtros" role="group" aria-label={t("Filtrar hits")}>
          <button type="button" className="botao" aria-pressed={!filtro.erro && !filtro.fora && !filtro.semRobos} onClick={() => mudar({ erro: false, fora: false, semRobos: false })}>{t("Todos")}</button>
          <button type="button" className="botao" aria-pressed={filtro.erro} onClick={() => mudar({ erro: !filtro.erro })}>{t("Com erro")}</button>
          <button type="button" className="botao" aria-pressed={filtro.fora} disabled={!resumo} aria-describedby={motivo} onClick={() => mudar({ fora: !filtro.fora })}>{pais === "BR" ? t("De fora do Brasil") : t("De outros países")}</button>
          <button type="button" className="botao" aria-pressed={filtro.semRobos} onClick={() => mudar({ semRobos: !filtro.semRobos })}>{t("Sem robôs")}</button>
          <select className="botao" aria-label={t("Site")} disabled={!resumo} aria-describedby={motivo} value={filtro.site} onChange={(e) => mudar({ site: e.target.value })}>
            <option value="">{t("Todos os sites")}</option>
            {resumo?.sites.map((s) => <option key={s.site} value={s.site}>{visivel(s.site)}</option>)}
          </select>
          {motivo && <p className="dica" id={motivo}>{t("Não deu para carregar os países e os sites. Estes filtros voltam sozinhos quando o painel responder.")}</p>}
        </div>
      </div>
      <Lista key={JSON.stringify([filtro, filtro.fora && pais])} filtro={filtro} pais={pais} vivas={vivas} receber={receber} aoVivo={estado === "aberto"} queda={queda} parado={parado} pausar={() => setParado(!parado)} limpar={limpar} />
    </>
  );
}

type Receber = (evento: string, chegaram: Visita[]) => void;
/** Lista aberta por horas volta ao tamanho de uma página. */
const MAXIMO = 300;

type Props = { filtro: Filtro; pais: string | undefined; vivas: RefObject<Visita[]>; receber: RefObject<Receber>; aoVivo: boolean; queda: string; parado: boolean; pausar: () => void; limpar: () => void };

function Lista({ filtro, pais, vivas, receber, aoVivo, queda, parado, pausar, limpar }: Props) {
  const [pagina, setPagina] = useState<(Pagina & { desde: number }) | null>(null);
  const [novas, setNovas] = useState(0);
  const [erro, setErro] = useState<ErroApi | null>(null);
  const [erroAntigas, setErroAntigas] = useState<ErroApi | null>(null);
  const [buscando, setBuscando] = useState<"" | "inicio" | "antigas">("");
  const naTela = useNaTela();
  const ocupado = useRef(false);
  /** As recentes que chegaram com uma busca em curso. */
  const durante = useRef<Visita[] | null>(null);
  const ratoEmCima = useRef(false);
  const lista = useRef<HTMLUListElement>(null);

  const buscar = async (antes = "") => {
    if (ocupado.current) return;
    ocupado.current = true;
    setBuscando(antes ? "antigas" : "inicio");
    setErro(null);
    setErroAntigas(null);
    let primeira = pagina?.visitas[0];
    try {
      const nova = await pedir<Pagina>("GET", rotaTrafego(filtro, antes));
      if (!naTela.current) return;
      if (antes) setPagina((atual) => atual && { ...atual, proxima: nova.proxima, visitas: [...atual.visitas, ...nova.visitas] });
      else {
        const visitas = nova.estado === "ok" ? juntar(vivas.current.filter((v) => passa(v, filtro, pais)), nova.visitas) : [];
        setPagina({ ...nova, visitas, desde: visitas[0]?.id ?? 0 });
        setNovas(0);
        primeira = nova.visitas[0];
      }
    } catch (e) {
      if (naTela.current) (antes ? setErroAntigas : setErro)(e as ErroApi);
    } finally {
      ocupado.current = false;
      const recentes = durante.current;
      durante.current = null;
      if (naTela.current) {
        setBuscando("");
        if (recentes && recomecou(primeira, recentes)) void buscar();
      }
    }
  };
  const comecar = useEffectEvent(() => void buscar());
  useEffect(() => comecar(), []);
  // Quem rolou a página ou está com o mouse na lista está lendo: nada pode sair do lugar.
  const lendo = () => parado || scrollY > 8 || ratoEmCima.current;
  const continuou = useEffectEvent(() => { if (novas && !lendo()) void buscar(); });
  useEffect(() => { if (!parado) continuou(); }, [parado]);

  const chegou = useEffectEvent<Receber>((evento, todas) => {
    const chegaram = todas.filter((v) => passa(v, filtro, pais));
    const primeira = pagina?.visitas[0];
    if (evento === "recentes") {
      // O número recomeçou: o que está na tela foi apagado, mesmo que alguém esteja lendo.
      if (ocupado.current) durante.current = todas;
      else if (recomecou(primeira, todas)) return void buscar();
      // Vem a cada conexão: só interessa o que passou enquanto a tela não ouvia.
      const perdidas = pagina ? chegaram.filter((v) => maisNova(v, primeira)).length : 0;
      if (perdidas && (lendo() || ocupado.current)) setNovas(perdidas);
      else if (perdidas) void buscar();
      return;
    }
    if (!chegaram.length || !pagina) return;
    // Com uma busca em curso, outra não sai: a visita espera no aviso.
    if (novas || lendo() || ocupado.current) setNovas((n) => n + 1);
    else if (pagina.visitas.length >= MAXIMO) void buscar();
    else setPagina((atual) => atual && { ...atual, visitas: [...chegaram, ...atual.visitas] });
  });
  useEffect(() => {
    receber.current = (evento, chegaram) => chegou(evento, chegaram);
    return () => { receber.current = () => {}; };
  }, [receber]);

  const verNovas = async () => {
    if (buscando) return;
    await buscar();
    scrollTo(0, 0);
    lista.current?.focus({ preventScroll: true });
  };
  const filtrada = filtro.erro || filtro.fora || filtro.semRobos || !!filtro.site;
  const visitas = pagina?.visitas ?? [];
  const quantas = contar(novas, t("hit novo"), t("hits novos"));
  return (
    <section className="painel trafego" aria-label={t("Hits")} onMouseLeave={() => { if (novas && !parado && scrollY <= 8) void buscar(); }}>
      <div className="barra-vivo">
        {novas > 0 && !parado && !queda
          ? <button type="button" className="botao forte" aria-disabled={!!buscando} onClick={verNovas}>{t("Ver %s", quantas)}</button>
          : <p><span role="status">{queda || (parado ? t("Lista pausada.") : pagina && aoVivo ? t("Ao vivo.") : "")}</span>{novas > 0 && ` ${quantas}.`}</p>}
        <button type="button" className="botao" onClick={pausar}>{parado ? t("Continuar") : t("Pausar")}</button>
      </div>
      <AvisoErro erro={erro} />
      {!pagina && !erro && <OssosDeVisitas quantos={8} />}
      {!pagina && !erro && <p className="so-leitor" role="status">{t("Carregando os hits.")}</p>}
      <div onPointerEnter={(e) => { ratoEmCima.current = e.pointerType === "mouse"; }} onPointerLeave={() => { ratoEmCima.current = false; }}>
        {visitas.length > 0 && <Visitas visitas={visitas} desde={pagina!.desde} ref={lista} />}
      </div>
      {pagina?.estado === "servidor_desconhecido" ? (
        <div className="vazio">
          <h2>{t("Ainda não dá para separar os hits de fora")}</h2>
          <p className="fraco">{t("O painel não sabe em que país o servidor está. Ele tenta descobrir sozinho.")}</p>
          <button type="button" className="botao" onClick={limpar}>{t("Ver todos os hits")}</button>
        </div>
      ) : pagina && !visitas.length && (
        <div className="vazio">
          <h2>{filtrada ? t("Nenhum hit com esse filtro") : t("Nenhum hit ainda")}</h2>
          <p className="fraco">{filtrada ? t("Nada parecido nas últimas 24 horas. Se chegar, aparece aqui na hora.") : t("Quando alguém abrir um site, o hit aparece aqui na hora.")}</p>
          {filtrada && <button type="button" className="botao" onClick={limpar}>{t("Ver todos os hits")}</button>}
        </div>
      )}
      <div className="fim-lista">
        <AvisoErro erro={erroAntigas} />
        {!pagina && erro && <button type="button" className="botao" onClick={() => buscar()}>{t("Tentar de novo")}</button>}
        {pagina?.proxima && <button type="button" className="botao" aria-disabled={!!buscando} onClick={() => buscar(pagina.proxima)}>{buscando === "antigas" ? t("Buscando") : t("Ver mais antigos")}</button>}
        {pagina && !pagina.proxima && visitas.length > 0 && <p className="dica">{t("Estes são os hits das últimas 24 horas.")}</p>}
      </div>
    </section>
  );
}
