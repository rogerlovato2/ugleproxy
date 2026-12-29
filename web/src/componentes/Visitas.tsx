import { Fragment, type Ref } from "react";
import type { Visita } from "../api";
import { bandeira, cidadeEEstado, horario, nomePais, numero, procedencia, situacaoVisita, visivel } from "../formato";
import { t } from "../i18n";
import { Bandeira, Quebravel } from "./basicos";

/** Linhas de visitas. As de número maior que desde chegaram com a tela aberta e acendem ao entrar. */
export const Visitas = ({ visitas, desde, ref }: { visitas: Visita[]; desde: number; ref?: Ref<HTMLUListElement> }) => (
  <ul className="visitas" ref={ref} tabIndex={ref ? -1 : undefined}>
    {visitas.map((v) => {
      const s = situacaoVisita(v);
      const veio = procedencia(v);
      return (
        <li key={v.id} className={v.id > desde ? "nova" : undefined}>
          <b><bdi><Quebravel texto={visivel(v.site)} /></bdi><bdi><Quebravel texto={visivel(v.caminho)} /></bdi></b>
          <span className={`marca ${s.ruim ? "ruim" : v.status >= 400 ? "neutra" : ""}`}>{s.texto}</span>
          <small>{horario(v.hora)}, {cidadeEEstado(v).map((nome, i, { length }) => <Fragment key={i}><bdi>{visivel(nome)}</bdi>{i < length - 1 ? ", " : " - "}</Fragment>)}{(v.pais === "local" || bandeira(v.pais)) && <span className="bandeira" aria-hidden="true"><Bandeira pais={v.pais} />&nbsp;</span>}{v.pais ? nomePais(v.pais) : t("país desconhecido")}, {visivel(v.ip)}, {numero(v.ms)}&nbsp;ms{v.status >= 400 && <>, {t("código")}&nbsp;{v.status}</>}</small>
          {veio.length > 0 && <small className="veio">{veio.map((parte, i) => <Fragment key={i}>{i > 0 && " · "}<bdi>{parte}</bdi></Fragment>)}</small>}
        </li>
      );
    })}
  </ul>
);

export const OssosDeVisitas = ({ quantos }: { quantos: number }) => (
  <div className="ossos" aria-hidden="true">{Array.from({ length: quantos }, (_, i) => <div key={i} className="osso" />)}</div>
);
