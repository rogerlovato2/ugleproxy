import { type KeyboardEvent, useRef, useState } from "react";
import { contar, type Hora, numero } from "../formato";

/** Barras por hora. Um só ponto de parada no teclado: as setas andam entre as horas. */
export function Horas({ horas }: { horas: Hora[] }) {
  const barras = useRef<HTMLDivElement>(null);
  const [vista, setVista] = useState<number | null>(null);
  const [parada, setParada] = useState(horas.length - 1);
  const pico = Math.max(...horas.map((h) => h.total));
  const hora = horas[vista ?? -1];
  const doPico = horas.findLast((h) => h.total === pico)!;

  const andar = (e: KeyboardEvent) => {
    const para = { ArrowLeft: parada - 1, ArrowRight: parada + 1, Home: 0, End: horas.length - 1 }[e.key];
    if (para === undefined || !horas[para]) return;
    e.preventDefault();
    setParada(para);
    (barras.current!.children[para] as HTMLElement).focus();
  };

  return (
    <section className="painel horas" aria-labelledby="titulo-horas">
      <div className="topo-painel">
        <h2 id="titulo-horas">Hits por hora</h2>
        <span className="fraco">
          {hora ? `${numero(hora.total)} às ${hora.rotulo}` : pico ? `Pico de ${numero(pico)} às ${doPico.rotulo}` : ""}
        </span>
      </div>
      {!pico && <p className="sem-visitas">As barras aparecem aqui depois do primeiro hit.</p>}
      {!!pico && <><div className="barras" ref={barras} role="group" aria-label="Hits por hora. Use as setas para andar entre as horas." onKeyDown={andar} onMouseLeave={() => setVista(null)}>
        {horas.map((h, i) => (
          <button key={i} type="button" tabIndex={i === parada ? 0 : -1} aria-label={`${h.rotulo} de ${h.dia}: ${contar(h.total, "hit", "hits")}`}
            onMouseEnter={() => setVista(i)} onFocus={() => { setVista(i); setParada(i); }} onBlur={() => setVista(null)} onClick={() => setVista(i)}>
            <i className={vista === i ? "vista" : ""} style={{ height: `${pico && (h.total / pico) * 100}%`, minHeight: h.total ? 2 : 0 }} />
          </button>
        ))}
      </div>
      <div className="eixo" aria-hidden="true">
        {[0, 6, 12, 18, 23].map((i) => <span key={i} style={{ gridColumn: i + 1 }}>{i === 23 ? "agora" : horas[i]?.rotulo}</span>)}
      </div>
      <details className="tabela">
        <summary>Ver em tabela</summary>
        <table>
          <caption className="so-leitor">Hits por hora nas últimas 24 horas</caption>
          <thead><tr><th scope="col">Dia</th><th scope="col">Hora</th><th scope="col">Hits</th></tr></thead>
          <tbody>{horas.toReversed().map((h, i) => <tr key={i}><td>{h.dia}</td><td>{h.rotulo}</td><td>{numero(h.total)}</td></tr>)}</tbody>
        </table>
      </details></>}
    </section>
  );
}
