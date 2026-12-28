import { useId } from "react";
import { niveis, VIDRO } from "../ampulheta";

/** A areia de cima é a parte do prazo que falta. vira gira uma vez, quando o certificado renova. */
export function Ampulheta({ resta, vira }: { resta: number; vira?: boolean }) {
  const id = useId();
  const { cima, baixo } = niveis(resta);
  return (
    <svg className={`ampulheta ${vira ? "vira" : ""}`} viewBox="0 0 80 112" aria-hidden="true">
      <clipPath id={`${id}v`}><path d={VIDRO} /></clipPath>
      <clipPath id={`${id}c`}><path d="M0 0H80V56H0Z" /></clipPath>
      <g className="gira">
        <path className="vidro" d={VIDRO} />
        <g clipPath={`url(#${id}v)`}>
          <g clipPath={`url(#${id}c)`}><path className="areia" transform={`translate(0 ${cima})`} d="M10 12Q40 17 70 12V56H10Z" /></g>
          <path className="areia" transform={`translate(0 ${baixo})`} d="M10 62Q40 50 70 62V102H10Z" />
          {resta > 0 && <path className="fio" d="M40 50V99" />}
        </g>
        <path className="base" d="M12 10H68M12 102H68" />
      </g>
    </svg>
  );
}
