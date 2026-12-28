import { type Conferencia } from "../ganchos";
import { type TesteDestino } from "../api";
import { frase } from "../formato";
import { t } from "../i18n";
import { Aviso } from "./basicos";

/** Resultado do teste do destino, em Novo site e em Editar. */
export function ResultadoDestino({ teste, repetir }: { teste: Conferencia<TesteDestino>; repetir: () => void }) {
  const { r, erro, correndo } = teste;
  return (
    <div role="status">
      {correndo && <Aviso tipo="andamento">{t("Testando o destino.")}</Aviso>}
      {erro && erro.status !== 422 && <Aviso tipo="erro"><strong>{frase(erro.causa.erro)}</strong> {frase(erro.causa.acao)}</Aviso>}
      {r?.ok && <Aviso tipo="ok">{t("O destino respondeu em %s ms.", r.ms)}</Aviso>}
      {r && !r.ok && (
        <Aviso tipo="alerta">
          <strong>{t("O destino não respondeu.")}</strong> {frase(r.motivo)} {t("Você pode continuar, mas o site só abre quando ele responder.")}{" "}
          <button type="button" className="link" onClick={repetir}>{t("Testar de novo")}</button>
        </Aviso>
      )}
      {r?.sem_criptografia && <SemCriptografia />}
      {r?.cert_proprio && <CertProprio />}
    </div>
  );
}

export const SemCriptografia = () => (
  <Aviso tipo="alerta">
    <strong>{t("Sem criptografia até o destino.")}</strong> {t("Quem estiver na rede entre este servidor e o destino consegue ler o tráfego. Se o destino aceitar HTTPS, comece com https://.")}
  </Aviso>
);

export const CertProprio = () => (
  <Aviso tipo="alerta">
    <strong>{t("O destino usa um certificado próprio.")}</strong> {t("O tráfego até ele vai criptografado, mas não há como confirmar que é mesmo ele que responde.")}
  </Aviso>
);
