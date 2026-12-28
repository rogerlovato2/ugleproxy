import { type RefObject, useCallback, useEffect, useEffectEvent, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import { avisarSessaoTerminou, ErroApi, pedir } from "./api";
import { frase, interpretarLembrado } from "./formato";
import { t } from "./i18n";

/** de: o caminho que deu os dados. Depois de trocar de caminho, eles são do anterior até a resposta chegar. */
export type Consulta<T> = { dados?: T; de?: string; erro?: ErroApi; em?: Date; recarregar: () => void };

const ler = <T>(caminho: string) => pedir<T>("GET", caminho);

/**
 * Busca de novo a cada intervalo. Em uma falha, mantém os últimos dados junto do erro. Sem caminho, não busca.
 * O erro de outro caminho não aparece. Ao recarregar, ele some, a não ser que só avise que os dados deste caminho estão velhos.
 */
export function useConsulta<T>(caminho: string | null, intervalo: number, buscarDe: (caminho: string) => Promise<T> = ler): Consulta<T> {
  const [estado, mudar] = useState<{ dados?: T; de?: string; erro?: ErroApi; erroDe?: string; em?: Date }>({});
  const [vez, setVez] = useState(0);
  useEffect(() => {
    if (!caminho) return;
    let vivo = true;
    let relogio = 0;
    mudar((antes) => (antes.erro && antes.de !== caminho ? { ...antes, erro: undefined } : antes));
    const buscar = async () => {
      try {
        const dados = await buscarDe(caminho);
        if (vivo) mudar({ dados, de: caminho, em: new Date() });
      } catch (erro) {
        if (vivo) mudar((antes) => ({ ...antes, erro: erro as ErroApi, erroDe: caminho }));
      }
      if (vivo) relogio = window.setTimeout(buscar, intervalo);
    };
    void buscar();
    return () => {
      vivo = false;
      clearTimeout(relogio);
    };
  }, [caminho, intervalo, vez, buscarDe]);
  const { dados, de, em } = estado;
  return { dados, de, em, erro: estado.erroDe === caminho ? estado.erro : undefined, recarregar: useCallback(() => setVez((v) => v + 1), []) };
}

/** Ouve um fluxo de eventos. caminho nulo fecha o fluxo. queda diz por que ele está caído. */
export function useFluxo(caminho: string | null, eventos: string[], aoReceber: (evento: string, dados: unknown) => void) {
  const [estado, setEstado] = useState<"abrindo" | "aberto" | "caido">("abrindo");
  const [recusa, setRecusa] = useState("");
  const receber = useEffectEvent(aoReceber);
  const nomes = eventos.join();
  useEffect(() => {
    if (!caminho) return;
    let fluxo: EventSource;
    let relogio = 0;
    const saida = new AbortController();
    const abrir = () => {
      fluxo = new EventSource(caminho);
      fluxo.onopen = () => {
        setEstado("aberto");
        setRecusa("");
      };
      for (const nome of nomes.split(",")) {
        fluxo.addEventListener(nome, (e) => receber(nome, JSON.parse((e as MessageEvent<string>).data)));
      }
      fluxo.addEventListener("sessao", () => {
        fluxo.close();
        avisarSessaoTerminou();
      });
      fluxo.onerror = async () => {
        // Queda de rede: o navegador reconecta sozinho. Recusa do painel: ele desiste.
        if (fluxo.readyState !== EventSource.CLOSED) return setEstado("caido");
        // O EventSource não mostra a resposta: pergunta de novo só para saber o motivo. No 401, pedir
        // avisa que a sessão terminou. Um fluxo que agora abre não acaba e cai no limite de tempo.
        const erro = await pedir("GET", caminho, undefined, 3000, saida.signal).then(() => null, (e: ErroApi) => e);
        if (saida.signal.aborted || erro?.status === 401) return;
        setRecusa(erro?.status === 503 ? `${frase(erro.causa.erro)} ${frase(erro.causa.acao)}` : "");
        setEstado("caido");
        relogio = window.setTimeout(abrir, 5000);
      };
    };
    abrir();
    return () => {
      saida.abort();
      clearTimeout(relogio);
      fluxo.close();
    };
  }, [caminho, nomes]);
  return { estado, queda: estado === "caido" ? recusa || t("Sem contato com o painel. Reconectando.") : "" };
}

/** Diz se a lista passou da altura dela: quem rola precisa receber o foco. */
export function useRola(lista: RefObject<HTMLElement | null>, conteudo: unknown) {
  const [rola, setRola] = useState(false);
  useLayoutEffect(() => {
    const e = lista.current;
    if (!e) return;
    const medir = () => setRola(e.scrollHeight > e.clientHeight);
    medir();
    const olheiro = new ResizeObserver(medir);
    olheiro.observe(e);
    return () => olheiro.disconnect();
  }, [lista, conteudo]);
  return rola;
}

const ESTREITA = "(max-width: 760px)";
/** Largura em que o CSS troca o menu lateral pela barra no topo. */
export const useTelaEstreita = () => useSyncExternalStore((mudou) => {
  const m = matchMedia(ESTREITA);
  m.addEventListener("change", mudou);
  return () => m.removeEventListener("change", mudou);
}, () => matchMedia(ESTREITA).matches);

/** Quem espera uma resposta confere .current antes de seguir: a pessoa pode ter saído da tela. */
export function useNaTela() {
  const naTela = useRef(true);
  useLayoutEffect(() => {
    naTela.current = true;
    return () => {
      naTela.current = false;
    };
  }, []);
  return naTela;
}

/** Recarregar ou fechar a aba pergunta antes enquanto temPerda disser que sim. */
export function useAvisoAoSair(temPerda: () => boolean) {
  const conferir = useEffectEvent((e: BeforeUnloadEvent) => { if (temPerda()) e.preventDefault(); });
  useEffect(() => {
    const aoSair = (e: BeforeUnloadEvent) => conferir(e);
    addEventListener("beforeunload", aoSair);
    return () => removeEventListener("beforeunload", aoSair);
  }, []);
}

/** Um envio por vez. depois só roda se a tela que pediu ainda está aberta. */
export function useEnvio() {
  const [ocupado, setOcupado] = useState(false);
  const [erro, setErro] = useState<ErroApi | null>(null);
  const preso = useRef(false);
  const naTela = useNaTela();
  const enviar = async <R>(fazer: () => Promise<R>, depois: (r: R) => void) => {
    if (preso.current) return;
    preso.current = true;
    setOcupado(true);
    setErro(null);
    try {
      const r = await fazer();
      if (naTela.current) depois(r);
    } catch (e) {
      if (!(e instanceof ErroApi)) throw e;
      setErro(e);
    } finally {
      preso.current = false;
      setOcupado(false);
    }
  };
  return { ocupado, erro, enviar };
}

export type Conferencia<R> = { r?: R; erro?: ErroApi; correndo?: boolean };

/**
 * Pergunta algo ao painel sobre o que foi digitado, uma vez para cada valor: quem sai do
 * campo e clica em Continuar espera a mesma resposta. Resposta de um valor antigo é ignorada.
 */
export function useConferencia<R>(perguntar: (...valores: string[]) => Promise<R>) {
  const [estado, setEstado] = useState<Conferencia<R>>({});
  const atual = useRef<{ chave: string; resposta: Promise<Conferencia<R>> } | null>(null);
  const limpar = () => {
    atual.current = null;
    setEstado({});
  };
  const conferir = (...valores: string[]): Promise<Conferencia<R>> => {
    const chave = JSON.stringify(valores);
    if (atual.current?.chave === chave) return atual.current.resposta;
    setEstado({ correndo: true });
    const resposta = perguntar(...valores).then(
      (r): Conferencia<R> => ({ r }),
      (erro: ErroApi): Conferencia<R> => ({ erro }),
    );
    const esta = { chave, resposta };
    atual.current = esta;
    void resposta.then((fim) => {
      if (atual.current !== esta) return;
      setEstado(fim);
      // Falha passageira não fica guardada: o próximo clique pergunta de novo.
      if (fim.erro && fim.erro.status !== 422) atual.current = null;
    });
    return resposta;
  };
  return { ...estado, conferir, limpar };
}

export type Tema = "light" | "dark" | "sistema";

/** Sem data-tema, o CSS segue o sistema. O tema.js aplica a escolha guardada antes do primeiro desenho. */
export function useTema() {
  const raiz = document.documentElement;
  const [tema, setTema] = useState<Tema>((raiz.dataset.tema as Tema | undefined) ?? "sistema");
  const escolher = (novo: Tema) => {
    if (novo === "sistema") delete raiz.dataset.tema;
    else raiz.dataset.tema = novo;
    setTema(novo);
    try {
      if (novo === "sistema") localStorage.removeItem("tema");
      else localStorage.setItem("tema", novo);
    } catch {
      // Sem localStorage, a escolha vale até fechar a página.
    }
  };
  return { tema, escolher };
}

/** Lembra o valor no navegador por chave, para a tela voltar como o usuário a deixou. `valido`
 * descarta um valor guardado que não serve mais (período que saiu da lista, tipo trocado). */
export function useLembrado<T>(chave: string, inicial: T, valido?: (v: T) => boolean): [T, (v: T) => void] {
  const [valor, setValor] = useState<T>(() => {
    try {
      return interpretarLembrado(localStorage.getItem(chave), inicial, valido);
    } catch {
      return inicial; // localStorage bloqueado (navegação privada)
    }
  });
  const lembrar = (novo: T) => {
    setValor(novo);
    try {
      localStorage.setItem(chave, JSON.stringify(novo));
    } catch {
      // Sem localStorage, a escolha vale até fechar a página.
    }
  };
  return [valor, lembrar];
}
