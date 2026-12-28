import { type RefObject, useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from "react";
import type { Resumo, Visita } from "../api";
import { faixaDoSite, fluxoHorizontal, fluxoVertical, type No, principais } from "../fluxo";
import { contar, numero, plural, porcento } from "../formato";
import { t } from "../i18n";
import { Fechar, Janela } from "./Janela";

/** Pontos no ar ao mesmo tempo: uma enxurrada de visitas não pode travar o navegador. */
const MAX_PONTOS = 40;

const caixa = ({ x, y, w, h }: No) => ({ left: x, top: y, width: w, height: h });

/** Caminho das visitas. As medidas vêm da largura real, para o texto nunca encolher. */
export function Fluxo({ resumo, parado, receber }: { resumo: Resumo; parado: boolean; receber: RefObject<(v: Visita) => void> }) {
  const area = useRef<HTMLDivElement>(null);
  const [{ largura, alturas }, setMedida] = useState<{ largura: number; alturas: number[] }>({ largura: 0, alturas: [] });
  const { total, sem_erro } = resumo;
  const todos = resumo.sites.map((s) => ({ nome: s.site, total: s.total }));
  const sites = principais(todos);
  const outros = todos.filter((s) => s.total > 0).slice(5);
  const [aberta, setAberta] = useState(false);
  // O nome quebra em linhas: a altura de cada destino vem do texto já desenhado.
  const nomes = sites.map((s) => s.nome).join();
  useLayoutEffect(() => {
    const destinos = [...area.current!.querySelectorAll<HTMLElement>(".destino")];
    const medir = () => {
      const nova = { largura: area.current!.clientWidth, alturas: destinos.map((e) => e.offsetHeight) };
      setMedida((antes) => (JSON.stringify(antes) === JSON.stringify(nova) ? antes : nova));
    };
    medir();
    const olheiro = new ResizeObserver(medir);
    [area.current!, ...destinos].forEach((e) => olheiro.observe(e));
    return () => olheiro.disconnect();
  }, [nomes, largura > 0]);

  const [pontos, setPontos] = useState<{ id: number; site: string }[]>([]);
  const lancar = useEffectEvent(({ id, site }: Visita) => {
    // Com a aba escondida a animação não anda: os pontos sairiam todos juntos na volta.
    if (parado || document.hidden || matchMedia("(prefers-reduced-motion: reduce)").matches || faixaDoSite(todos, site) < 0) return;
    setPontos((antes) => (antes.length < MAX_PONTOS ? [...antes, { id, site }] : antes));
  });
  useEffect(() => {
    receber.current = (v) => lancar(v);
    return () => { receber.current = () => {}; };
  }, [receber]);

  const totais = sites.map((s) => s.total);
  const deitado = largura >= 760;
  const d = largura ? (deitado ? fluxoHorizontal(largura, totais, alturas) : fluxoVertical(largura, totais, alturas)) : null;
  return (
    <>
      <div className={`fluxo ${parado ? "parado" : ""}`} ref={area} style={{ height: d?.altura ?? 280 }}>
        {d && (
          <>
            <svg width={d.largura} height={d.altura} aria-hidden="true">
              {d.chegada > 0 && <path className="faixa" d={d.entrada} strokeWidth={d.chegada} />}
              {d.faixas.map((f, i) => f.largura > 0 && <path key={i} className="faixa" d={f.caminho} strokeWidth={f.largura} />)}
            </svg>
            {pontos.map(({ id, site }) => {
              const faixa = d.faixas[faixaDoSite(todos, site)];
              // O site pode sair do resumo com o ponto no ar: escondido, ele ainda termina e sai da lista.
              return <i key={id} className="ponto" style={faixa ? { offsetPath: `path("${faixa.ponto}")` } : { visibility: "hidden" }} onAnimationEnd={() => setPontos((antes) => antes.filter((p) => p.id !== id))} />;
            })}
            <div className="no" style={caixa(d.chegaram)}>
              <span>{t("Chegaram")}</span>
              <b>{numero(total)}</b>
              <span>{plural(total, t("hit"), t("hits"))}</span>
            </div>
            <div className="no" style={caixa(d.proxy)}>
              <span>ugleproxy</span>
              <b>{total ? porcento(sem_erro, total) : t("Pronto")}</b>
              <span>{total ? t("atendidos sem erro") : t("esperando hits")}</span>
            </div>
            <ul>
              {sites.map((s, i) => {
                const lugar = { ...caixa(d.destinos[i]!), height: "auto", minHeight: deitado ? 68 : 64 };
                const visitas = <span>{contar(s.total, t("hit"), t("hits"))}</span>;
                return i < 5
                  ? <li key={s.nome} className="no destino" style={lugar}><strong><bdi>{s.nome}</bdi></strong>{visitas}</li>
                  : <li key="outros"><button type="button" className="no destino abre" style={lugar} onClick={() => setAberta(true)}><strong>{t("Outros sites")}</strong>{visitas}</button></li>;
              })}
            </ul>
          </>
        )}
      </div>
      {aberta && (
        <Janela titulo={t("Outros sites")} fechar={() => setAberta(false)}>
          <p className="abertura">{t("Últimas 24 horas")}</p>
          {outros.length
            ? <ul className="lista-curta outros" tabIndex={0} aria-label={t("Hits por site")}>{outros.map((s) => <li key={s.nome}><bdi>{s.nome}</bdi><small>{contar(s.total, t("hit"), t("hits"))}</small></li>)}</ul>
            : <p>{t("Nenhum outro site recebeu hits.")}</p>}
          <div className="rodape"><Fechar>{t("Fechar")}</Fechar></div>
        </Janela>
      )}
    </>
  );
}
