// Tipos de docs/api.md, o contrato com o painel.

import { t } from "./i18n";

export type Causa = { erro: string; acao: string; detalhe?: string };

export type Inicio = { falta_senha: boolean; entrada: boolean; sessao: boolean };
export type Entrada = { sessao: boolean; falta_codigo: boolean };
export type Papel = "administrador" | "gestor" | "leitura";
export const PAPEIS: Record<Papel, string> = { get administrador() { return t("Administrador"); }, get gestor() { return t("Gestor"); }, get leitura() { return t("Leitura"); } };
export type Conta = {
  id: number;
  nome: string;
  usuario: string;
  papel: Papel;
  ativo: boolean;
  sites: number[];
  ultimo_acesso: string | null;
  celular: boolean;
  celular_obrigatorio: boolean;
  recuperacao: number;
};
/** usuario_id 0: pessoa nova. Senão, quem teve o acesso redefinido. */
export type ConviteFeito = { id: number; usuario_id: number; nome: string; papel: Papel; sites: number[]; criado: string; vence: string };
export type LinkConvite = { id: number; link: string; vence: string };
export type Mudanca = { id: number; quando: string; autor_id: number; autor: string; acao: string; alvo: string; papel: Papel | "" };
export type Registros = { registro: Mudanca[]; proxima: number };
export type Convidado = { nome: string; usuario: string; papel: Papel };
export type Celular = { emissor: string; conta: string; segredo: string; qr: string[] };
export type TesteDestino = { endereco: string; destino: string; ok: boolean; ms: number; motivo: string; cert_proprio: boolean; sem_criptografia: boolean };
export type Zona = { endereco: string; atendida: boolean; zona: string; coberto: boolean; /** Do certificado que cobre, se alguém o enviou. */ nao_renova: boolean; navegador_avisa: boolean; /** A Cloudflare não respondeu: zona pode faltar por isso. */ sem_resposta: boolean; escolhas: { certificado: "so_este" | "todos"; nomes: string[] }[] };
/** nome: escolhido pela pessoa, pode ser vazio. */
export type Token = { id: number; nome: string; zonas: string[]; criado: string };
/** O que deixa de renovar sem o token. confirmar volta no pedido que apaga mesmo assim. */
export type SemRenovar = { confirmar: string; certificados: { nomes: string[]; fim: string | null; sites: { id: number; endereco: string }[] }[] };

export type Certificado = {
  id: number;
  nomes: string[];
  /** Só o de um site sai junto com o último site dele. O enviado nunca renova. */
  origem: "site" | "pedido" | "enviado";
  estado: "em_dia" | "renovando" | "falhou" | "vencendo" | "sem_conta" | "esperando";
  causa: Causa | null;
  token_id: number;
  trocar_token: boolean;
  inicio: string | null;
  fim: string | null;
  dias: number;
  resta: number;
  sites: { id: number; endereco: string }[];
};
export type SituacaoCopia = { ultima: string | null; guardadas: number; bytes: number; falha: { quando: string; causa: Causa } | null };

export type Rede = { rede: string; descricao: string };
/** Quem se trancou. semResposta: a conexão caiu antes de o painel dizer se salvou. */
export type Trancado = Redes & { semResposta?: boolean };
export type Redes = { versao: number; redes: Rede[]; seu_ip: string; sua_rede: string; fora: boolean; comando: string };

export type Operacao = "publicar" | "mudar_destino" | "mudar_certificado" | "mudar_opcoes" | "pausar" | "continuar" | "remover";
/** situacao "nenhum": o site não tem destino principal e url vem vazia. "pausado": ninguém testa. */
export type Destino = {
  url: string;
  situacao: "testando" | "respondendo" | "fora_do_ar" | "nenhum" | "pausado";
  ms: number;
  causa: Causa | null;
  cert_proprio: boolean;
  sem_criptografia: boolean;
  testado_em: string | null;
};
export type NomeOpcao = "cloudflare" | "outros" | "regras" | "cabecalhos" | "seguranca" | "senha" | "pagina";
export type Site = {
  id: number;
  endereco: string;
  url: string;
  estado: "publicando" | "no_ar" | "nao_publicado";
  /** Só com estado "no_ar": quem abre recebe um aviso de pausa. */
  pausado: boolean;
  operacao: Operacao | "";
  causa: Causa | null;
  certificado_id: number;
  token_id: number;
  trocar_token: boolean;
  destino: Destino;
  /** caminho: o da regra, vazio em um dos que dividem as visitas com o principal. */
  outros_destinos: (Destino & { caminho: string })[];
  /** Só os nomes: quem não é administrador não vê os valores. */
  opcoes: NomeOpcao[];
  sugere_cloudflare: boolean;
  certificado: { inicio: string; fim: string; causa: Causa | null } | null;
};
export type Sites = { sites: Site[] };

/** valor null: um secreto guardado, que não volta do painel. */
export type Cabecalho = { nome: string; valor: string | null; secreto: boolean };
export type Regra = { caminho: string; exata: boolean; destino: string; tirar_prefixo: boolean; cabecalhos: Cabecalho[] };
export type Balanceamento = "" | "peso" | "menos_conexoes" | "mesmo_servidor" | "reserva";
export type Avancadas = {
  /** Volta no PUT: o painel recusa se outra pessoa salvou depois. */
  versao: string;
  destino: string;
  opcoes: {
    cloudflare: "" | "confiar" | "exigir";
    outros: string[];
    balanceamento: Balanceamento;
    /** Só com "peso": o do destino principal e os de outros, na ordem. */
    pesos: number[];
    regras: Regra[];
    sem_regra: "" | "403" | "404";
    cabecalhos: Cabecalho[];
    seguranca: { hsts_dias: number; hsts_subdominios: boolean; hsts_preload: boolean; nosniff: boolean; referencia: string; esconder_servidor: boolean };
    /** valor null: a senha guardada continua. */
    senha: { usuario: string; valor: string | null } | null;
    pagina: string;
  };
};

export type Registro = { tipo: string; nome: string; valor: string };
export type Etapa = {
  nome: "destino" | "certificado" | "publicacao" | "dns" | "remocao";
  estado: "espera" | "andamento" | "concluida" | "aviso" | "erro";
  ms: number;
  causa: Causa | null;
  registro: Registro | null;
};
export type Andamento = { site_id: number; operacao: Operacao; situacao: "andamento" | "concluida" | "falhou"; etapas: Etapa[]; causa: Causa | null };

export type Posicao = { lat: number; lon: number };
/** pais: duas letras, "local" ou vazio. cidade e estado: vazios quando não se sabe. */
export type Visita = { id: number; hora: string; site: string; metodo: string; caminho: string; ip: string; status: number; ms: number; /** Quem respondeu foi a pausa do site. */ pausa: boolean; pais: string; cidade: string; estado: string; /** De onde veio. Vazia: não informou. Nula: o painel não sabe. */ origem: string | null; /** De quem é o robô, "?" sem dizer, vazio em uma pessoa. */ robo: string; navegador: string; sistema: string; posicao: Posicao | null };
export type Trafego = { estado: "ok" | "servidor_desconhecido"; visitas: Visita[]; proxima: string };

/** Visitantes por lugar. nome: o código do país, o estado ou a cidade. fora: os que passaram do limite da lista. */
export type Lugares = { lugares: { nome: string; total: number }[]; fora: number; local: number; desconhecido: number };

export type Problema = { tipo: "destino" | "certificado" | "publicacao" | "proxy" | "copia"; site_id: number; endereco: string; causa: Causa | null; /** O certificado enviado que precisa de um novo, ou 0. */ enviar_novo: number };
export type Resumo = {
  geral: { estado: "vazio" | "verificando" | "ok" | "atencao"; problemas: Problema[]; em_pausa: number };
  total: number;
  sem_erro: number;
  horas: number[];
  ultima_hora: string;
  sites: { site: string; total: number }[];
  paises: { pais: string; total: number }[];
  servidor: { pais: string; posicao: Posicao | null } | null;
};

/** O que só algumas recusas trazem. campo: a parte do pedido que não serve. */
type Mais = { campo?: string; /** As opções do site já são outras. */ mudou?: boolean; item?: number; seu_ip?: string; comando?: string } & Partial<SemRenovar>;

export class ErroApi extends Error {
  /** status 0: o painel não respondeu. */
  constructor(readonly status: number, readonly causa: Causa, readonly mais: Mais = {}) {
    super(causa.erro);
  }
}

export const avisarSessaoTerminou = () => dispatchEvent(new Event("sessao-terminou"));

const semContato = () => new ErroApi(0, { erro: t("o painel não está respondendo"), acao: t("Confira se você está na mesma rede do servidor ou na VPN. Se está, o seu endereço pode ter saído da lista de quem pode abrir o painel: peça a um administrador para conferir.") });

function recusa(status: number, dados: unknown): ErroApi {
  if (status === 401) avisarSessaoTerminou();
  const causa = dados as Partial<Causa> & Mais | null;
  return new ErroApi(status, {
    erro: causa?.erro || t("o painel deu uma resposta que esta tela não entende"),
    acao: causa?.acao || t("Atualize a página e tente de novo."),
    detalhe: causa?.detalhe,
  }, causa ?? {});
}

const comCorpo = (corpo: object) => ({ body: JSON.stringify(corpo), headers: { "Content-Type": "application/json" } });

/** Falha sempre com ErroApi. Sessão vencida também avisa o App, que mostra a entrada. */
export async function pedir<T>(metodo: "GET" | "POST" | "PUT" | "DELETE", caminho: string, corpo?: object, limite = 30_000, parar?: AbortSignal): Promise<T> {
  let resposta: Response;
  let dados: unknown;
  try {
    resposta = await fetch(caminho, { method: metodo, ...(corpo && comCorpo(corpo)), signal: AbortSignal.any([AbortSignal.timeout(limite), ...(parar ? [parar] : [])]) });
    const texto = await resposta.text();
    try {
      dados = JSON.parse(texto);
    } catch {
      dados = null;
    }
  } catch {
    throw semContato();
  }
  if (resposta.ok && dados) return dados as T;
  throw recusa(resposta.status, dados);
}

/**
 * Baixa a cópia de segurança. Com um arquivo escolhido pela pessoa, cada pedaço vai direto para o
 * disco e o navegador só troca o arquivo no fim. Sem isso (Firefox, Safari e celular), espera o
 * corpo inteiro e entrega como download. Só termina sem erro se tudo chegou.
 */
export async function baixarCopia(corpo: { atual: string; senha_copia: string }, arquivo: FileSystemFileHandle | null, sinal: AbortSignal): Promise<string> {
  let saida: FileSystemWritableFileStream | undefined;
  try {
    // Antes do pedido: uma pasta sem permissão não gasta o preparo no servidor.
    saida = await arquivo?.createWritable();
  } catch {
    throw new ErroApi(0, { erro: t("não deu para gravar nesse lugar"), acao: t("Tente de novo e escolha outra pasta.") });
  }
  try {
    const resposta = await fetch("/api/copia", { method: "POST", ...comCorpo(corpo), signal: sinal }).catch(() => { throw semContato(); });
    if (!resposta.ok) throw recusa(resposta.status, await resposta.json().catch(() => null));
    const nome = /filename="?([\w.-]+)/.exec(resposta.headers.get("Content-Disposition") ?? "")?.[1] ?? "ugleproxy.copia";
    if (saida) {
      await resposta.body!.pipeTo(saida);
      return arquivo!.name;
    }
    const link = document.createElement("a");
    link.href = URL.createObjectURL(await resposta.blob());
    link.download = nome;
    link.click();
    // O navegador ainda lê o endereço depois do clique.
    setTimeout(() => URL.revokeObjectURL(link.href), 60_000);
    return nome;
  } catch (e) {
    await saida?.abort().catch(() => {}); // o pipeTo que falhou já descartou
    if (e instanceof ErroApi) throw e;
    throw new ErroApi(0, { erro: t("a cópia não chegou inteira"), acao: t("O que chegou foi descartado. Confira a conexão e o espaço neste aparelho e tente de novo.") });
  }
}

/** Conversa com a Cloudflare ou com o DNS, que podem demorar. */
export const LIMITE_TOKEN = 5 * 60_000;
export const LIMITE_DNS = 45_000;
