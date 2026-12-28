import { type FormEvent, useEffect, useRef, useState } from "react";
import { ErroApi, pedir, type Rede, type Redes as Lista, type Trancado } from "../api";
import { frase } from "../formato";
import { useEnvio } from "../ganchos";
import { t } from "../i18n";
import { redeNormal } from "../rede";
import { Aviso, Campo, campoDe, Copiar } from "./basicos";
import { Fechar, Fim, Janela } from "./Janela";

type Props = { atual: Lista; fechar: () => void; salvou: (nova: Trancado) => void; mudaram: () => void };

/** Quem pode abrir o painel. Nada vale antes de Salvar, que troca a lista inteira. */
export function Redes({ atual: ultima, fechar, salvou, mudaram }: Props) {
  // A versão que abriu: a releitura da tela atrás não pode esconder que a lista mudou.
  const [atual, setAtual] = useState(ultima);
  const [itens, setItens] = useState(atual.redes);
  const [enviados, setEnviados] = useState<Rede[]>();
  const [trancado, setTrancado] = useState<ErroApi | null>(null);
  const [erros, setErros] = useState<{ rede?: string; descricao?: string }>({});
  const [saiu, setSaiu] = useState("");
  const form = useRef<HTMLFormElement>(null);
  const titulo = useRef<HTMLHeadingElement>(null);
  const culpado = useRef<HTMLButtonElement>(null);
  const { ocupado, erro, enviar } = useEnvio();
  // O erro é da lista que foi enviada: mexer nela o tira da tela.
  const recusa = enviados === itens && erro?.status !== 428 ? erro : null;
  const item = recusa?.mais.item ?? -1;
  useEffect(() => culpado.current?.focus(), [recusa]);

  const somar = (rede: string, descricao = ""): Rede[] | null => {
    if (ocupado) return null;
    const igual = itens.find((i) => redeNormal(i.rede) === redeNormal(rede));
    if (igual) {
      setErros({ rede: t("%s já está na lista.", igual.rede) });
      return null;
    }
    const nova = [...itens, { rede, descricao }];
    setErros({});
    setSaiu("");
    setItens(nova);
    return nova;
  };
  const incluir = () => {
    if (ocupado) return null;
    const [rede, descricao] = ["rede", "descricao"].map((n) => campoDe(form.current!, n)) as [HTMLInputElement, HTMLInputElement];
    const texto = rede.value.trim();
    if (!texto) setErros({ rede: t("Digite um IP ou uma rede.") });
    // maxLength contaria um emoji como dois.
    if (texto && [...descricao.value.trim()].length > 80) {
      setErros({ descricao: t("Use até 80 caracteres.") });
      descricao.focus();
      return null;
    }
    const nova = texto ? somar(texto, descricao.value.trim()) : null;
    if (nova) form.current!.reset();
    rede.focus();
    return nova;
  };
  const mandar = (lista: Rede[], confirmar: boolean) => {
    if (ocupado) return;
    setEnviados(lista);
    void enviar(async () => {
      try {
        return await pedir<Trancado>("PUT", "/api/redes", { versao: atual.versao, redes: lista, confirmar });
      } catch (e) {
        const falha = e as ErroApi;
        // Caiu antes da resposta. Se nem o começo do painel abre, a lista deve ter valido e cortado este aparelho.
        if (falha.status === 0 && confirmar && !(await pedir("GET", "/api/inicio", undefined, 5000).catch(() => null))) {
          return { ...atual, redes: lista, fora: true, semResposta: true, comando: trancado!.mais.comando! };
        }
        // 422 ou 409 depois do aviso são da lista: ela volta para a tela.
        setTrancado(falha.status === 428 ? falha : falha.status === 0 && confirmar ? trancado : null);
        if (falha.status === 409) await juntar(lista);
        throw e;
      }
    }, salvou);
  };
  /** Refaz sobre a lista nova o que a pessoa tirou e incluiu. Sem conseguir lê-la, fica o erro do painel. */
  const juntar = async (minha: Rede[]) => {
    const nova = await pedir<Lista>("GET", "/api/redes").catch(() => null);
    mudaram();
    if (!nova) return;
    const incluidas = minha.filter((i) => !atual.redes.includes(i));
    const minhas = [...incluidas, ...atual.redes.filter((i) => !minha.includes(i))].map((i) => redeNormal(i.rede));
    const junta = [...nova.redes.filter((i) => !minhas.includes(redeNormal(i.rede))), ...incluidas];
    setAtual(nova);
    setItens(junta);
    setEnviados(junta);
    throw new ErroApi(409, { erro: t("a lista mudou enquanto você a editava"), acao: t("Ela aparece aqui já com as duas mudanças. Confira e salve de novo.") });
  };
  const salvar = () => {
    if (ocupado) return;
    // Quem digitou e foi direto em Salvar também quer o que digitou.
    const digitou = ["rede", "descricao"].some((n) => campoDe(form.current!, n).value.trim());
    const lista = digitou ? incluir() : itens;
    if (!lista) return;
    if (lista === atual.redes) return fechar();
    mandar(lista, false);
  };

  if (trancado) {
    const { seu_ip, comando } = trancado.mais;
    return (
      <Janela key="trancado" titulo={t("Você vai perder o acesso")} fechar={fechar} presa={ocupado} perda={t("A lista nova não foi salva.")}>
        <Aviso tipo="alerta"><strong>{t("Seu endereço, %s, não está na lista.", seu_ip!)}</strong> {t("Se salvar assim, o painel para de abrir neste aparelho na hora.")}</Aviso>
        <p>{t("Para voltar a entrar daqui, você vai precisar entrar no servidor e rodar:")}</p>
        <dl className="comando"><Copiar nome={t("Comando")} valor={comando!} /></dl>
        <Fim erro={erro?.status === 428 ? null : erro}>
          <button type="button" className="botao" aria-disabled={ocupado} onClick={() => !ocupado && setTrancado(null)}>{t("Voltar para a lista")}</button>
          <button type="button" className="botao perigo" aria-disabled={ocupado} onClick={() => mandar(itens, true)}>{ocupado ? t("Salvando") : t("Salvar e perder o acesso")}</button>
        </Fim>
      </Janela>
    );
  }
  const tem = (rede: string) => itens.some((i) => redeNormal(i.rede) === redeNormal(rede));
  return (
    <Janela key="lista" titulo={t("Quem pode abrir o painel")} fechar={fechar} perda={itens === atual.redes ? undefined : t("O que você mudou na lista se perde.")}>
      <p className="abertura">{t("Só os IPs e as redes desta lista abrem o painel. Com ela vazia, qualquer rede privada abre. Os sites publicados não mudam.")}</p>
      <h3 ref={titulo} tabIndex={-1}>{itens.length ? t("Na lista") : t("A lista está vazia")}</h3>
      <ul className="lista-curta redes">
        {itens.map((i, n) => (
          <li key={i.rede}>
            <div><b>{i.rede}</b>{i.descricao && <small><bdi>{i.descricao}</bdi></small>}</div>
            <button type="button" ref={n === item ? culpado : undefined} className="botao pequeno" aria-label={t("Remover %s", i.rede)} aria-describedby={n === item ? "erro-da-rede" : undefined} aria-disabled={ocupado} onClick={() => {
              if (ocupado) return;
              setItens(itens.filter((outro) => outro !== i));
              setSaiu(t("%s saiu da lista.", i.rede));
              titulo.current!.focus();
            }}>{t("Remover")}</button>
            {n === item && <div className="erro-campo" id="erro-da-rede" role="alert">{frase(recusa!.causa.erro)} {frase(recusa!.causa.acao)}</div>}
          </li>
        ))}
      </ul>
      <p className="so-leitor" role="status">{saiu}</p>
      <div role="status">
        {!itens.length && atual.redes.length > 0 && <Aviso tipo="alerta"><strong>{t("Ao salvar sem nenhum item, qualquer rede privada volta a abrir o painel.")}</strong></Aviso>}
        {itens.length > 0 && !atual.redes.length && <Aviso tipo="alerta"><strong>{t("Ao salvar, só o que está na lista abre o painel.")}</strong> {t("Hoje qualquer rede privada abre.")}</Aviso>}
      </div>
      <form ref={form} className="somar-rede" noValidate onSubmit={(e: FormEvent) => { e.preventDefault(); incluir(); }}>
        <Campo rotulo={t("IP ou rede")} name="rede" autoComplete="off" placeholder="192.168.1.0/24" erro={erros.rede} dica={t("Prefira a rede ao IP: o IP de casa pode mudar sozinho.")} />
        <Campo rotulo={t("Descrição, se quiser")} name="descricao" autoComplete="off" autoCapitalize="sentences" erro={erros.descricao} />
        <button className="botao" aria-disabled={ocupado}>{t("Incluir na lista")}</button>
      </form>
      <div className="voce">
        {atual.sua_rede ? (
          <>
            <p>{t("Você está em")} <b>{atual.seu_ip}</b>.</p>
            {tem(atual.sua_rede) && <p className="fraco">{t("A sua rede já está na lista.")}</p>}
            {!tem(atual.sua_rede) && <button type="button" className="botao" aria-disabled={ocupado} onClick={() => somar(atual.sua_rede)}>{t("Incluir a rede %s", atual.sua_rede)}</button>}
            {!tem(atual.sua_rede) && !tem(atual.seu_ip) && <button type="button" className="botao" aria-disabled={ocupado} onClick={() => somar(atual.seu_ip)}>{t("Incluir só este IP")}</button>}
          </>
        ) : <p>{t("Você abriu o painel por %s, que funciona sempre, com qualquer lista.", atual.seu_ip)}</p>}
      </div>
      <Fim erro={item < 0 ? recusa : null}><Fechar /><button type="button" className="botao forte" aria-disabled={ocupado} onClick={salvar}>{ocupado ? t("Salvando") : t("Salvar")}</button></Fim>
    </Janela>
  );
}
