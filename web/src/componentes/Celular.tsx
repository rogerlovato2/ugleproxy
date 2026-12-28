import { type FormEvent, type ReactNode, useRef, useState } from "react";
import type { Celular } from "../api";
import { useEnvio } from "../ganchos";
import { t } from "../i18n";
import { AvisoErro, BotaoCopiar, Campo, campoDe, Copiar } from "./basicos";

/** Sempre escuro sobre claro, com 4 quadrados de margem: é o que os leitores de QR esperam. */
export function Qr({ linhas }: { linhas: string[] }) {
  const lado = linhas.length + 8;
  const desenho = linhas.flatMap((linha, y) => [...linha.matchAll(/1+/g)].map((m) => `M${m.index + 4} ${y + 4}h${m[0].length}v1h-${m[0].length}z`)).join("");
  return (
    <svg className="qr" viewBox={`0 0 ${lado} ${lado}`} shapeRendering="crispEdges" role="img" aria-label={t("QR para ler com o celular. A chave escrita ao lado faz o mesmo.")}>
      <path d={desenho} />
    </svg>
  );
}

export function CodigosDeRecuperacao({ codigos }: { codigos: string[] }) {
  const lista = useRef<HTMLUListElement>(null);
  return (
    <div className="recuperacao">
      <ul ref={lista}>{codigos.map((c) => <li key={c}><code>{c}</code></li>)}</ul>
      <BotaoCopiar nome={t("Códigos de recuperação")} valor={codigos.join("\n")} alvo={lista} />
    </div>
  );
}

/** O QR e o primeiro código que o aplicativo mostra. */
export function LerQr({ celular, voltar, confirmar, depois }: { celular: Celular; voltar: (ocupado: boolean) => ReactNode; confirmar: (codigo: string) => Promise<string[]>; depois: (recuperacao: string[]) => void }) {
  const { ocupado, erro, enviar } = useEnvio();
  const [falta, setFalta] = useState("");
  const mandar = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (ocupado) return;
    const campo = campoDe(e.currentTarget, "codigo");
    setFalta(campo.value.trim() ? "" : t("Digite o código."));
    if (!campo.value.trim()) return campo.focus();
    void enviar(async () => {
      try {
        return await confirmar(campo.value);
      } catch (e) {
        campo.select();
        throw e;
      }
    }, depois);
  };
  return (
    <>
      <p className="abertura">{t("Abra um aplicativo de códigos (o Google Authenticator serve) e aponte para o desenho. Se não der, digite a conta e a chave.")}</p>
      <div className="celular">
        <Qr linhas={celular.qr} />
        <dl><Copiar nome={t("Conta")} valor={celular.conta} /><Copiar nome={t("Chave")} valor={celular.segredo} /></dl>
      </div>
      <form onSubmit={mandar} noValidate>
        <Campo rotulo={t("Código")} name="codigo" autoComplete="one-time-code" inputMode="numeric" erro={falta} dica={t("Os 6 números que o aplicativo mostra para o ugleproxy.")} />
        <AvisoErro erro={erro} />
        <div className="rodape">
          {voltar(ocupado)}
          <button className="botao forte" aria-disabled={ocupado}>{ocupado ? t("Conferindo") : t("Confirmar")}</button>
        </div>
      </form>
    </>
  );
}
