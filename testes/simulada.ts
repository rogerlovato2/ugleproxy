import { type Page, test as base, expect } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";
import type { Andamento, Avancadas, Causa, Certificado, Conta, Convidado, ConviteFeito, Lugares, Mudanca, Papel, Posicao, Redes, Resumo, Site, SituacaoCopia, Token, Visita, Zona } from "../web/src/api";

// A API de docs/api.md simulada no navegador. As páginas vêm do programa de verdade.

export const foraDoAr: Causa = { erro: "o destino não respondeu: conexão recusada", acao: "Confira se o serviço está ligado e se o IP e a porta estão certos.", detalhe: "" };
export const daqui = (dias: number) => new Date(Date.now() + dias * 86_400_000 + 3_600_000).toISOString();

export function site(id: number, endereco: string, mais: Partial<Omit<Site, "destino">> & { destino?: Partial<Site["destino"]> } = {}): Site {
  return {
    id, endereco, url: `https://${endereco}`, estado: "no_ar", pausado: false, operacao: "", causa: null, certificado_id: id + 1, token_id: 3, trocar_token: false, outros_destinos: [], opcoes: [], sugere_cloudflare: false,
    certificado: { inicio: daqui(-1), fim: daqui(89), causa: null },
    ...mais,
    destino: { url: `https://192.0.2.${20 + id}:3000`, situacao: "respondendo", ms: 12, causa: null, cert_proprio: false, sem_criptografia: false, testado_em: daqui(0), ...mais.destino },
  };
}

/** O site em pausa como o painel o mostra: o destino não é testado. */
export const emPausa = (id: number, endereco: string, mais: Parameters<typeof site>[2] = {}) =>
  site(id, endereco, { pausado: true, ...mais, destino: { situacao: "pausado", ms: 0, testado_em: null, ...mais.destino } });

export const semOpcoes = (): Avancadas => ({
  versao: "a1",
  destino: "http://192.0.2.21:3000",
  opcoes: { cloudflare: "", outros: [], balanceamento: "", pesos: [], regras: [], sem_regra: "", cabecalhos: [], seguranca: { hsts_dias: 0, hsts_subdominios: false, hsts_preload: false, nosniff: false, referencia: "", esconder_servidor: false }, senha: null, pagina: "" },
});

export const tresSites = () => [site(1, "hello.exemplo.com.br"), site(2, "blog.exemplo.com.br", { destino: { url: "http://192.0.2.22:8080", sem_criptografia: true, ms: 31 } }), site(3, "arquivos.exemplo.com.br", { destino: { cert_proprio: true, ms: 8 } })];

const HORAS = [210, 150, 110, 90, 80, 120, 230, 390, 520, 610, 640, 690, 720, 680, 650, 670, 710, 760, 840, 930, 980, 790, 520, 390];
export function resumo(mais: Partial<Resumo> = {}): Resumo {
  return {
    geral: { estado: "ok", problemas: [], em_pausa: 0 }, total: 12_480, sem_erro: 12_381, horas: HORAS,
    ultima_hora: new Date(Math.floor(Date.now() / 3_600_000) * 3_600_000).toISOString(),
    sites: [{ site: "hello.exemplo.com.br", total: 7310 }, { site: "blog.exemplo.com.br", total: 3920 }, { site: "arquivos.exemplo.com.br", total: 1250 }],
    paises: [{ pais: "BR", total: 8940 }, { pais: "US", total: 1610 }, { pais: "PT", total: 720 }, { pais: "DE", total: 540 }, { pais: "AR", total: 410 }, { pais: "JP", total: 120 }, { pais: "local", total: 90 }, { pais: "", total: 50 }],
    servidor: { pais: "BR", posicao: { lat: -24, lon: -47 } },
    ...mais,
  };
}
export const semNada = () => resumo({ geral: { estado: "vazio", problemas: [], em_pausa: 0 }, total: 0, sem_erro: 0, horas: Array(24).fill(0), sites: [], paises: [] });
/** Com sites, mas ninguém passou por eles. */
export const semVisitas = () => resumo({ total: 0, sem_erro: 0, horas: Array(24).fill(0), paises: [], sites: resumo().sites.map((s) => ({ ...s, total: 0 })) });

export const visita = (id: number, caminho: string, mais: Partial<Visita> = {}): Visita => ({
  id, hora: new Date(Date.now() - (50 - id) * 7000).toISOString(), site: "hello.exemplo.com.br", metodo: "GET", caminho, ip: "203.0.113.77", status: 200, ms: 18, pausa: false, pais: "BR", cidade: "", estado: "", origem: null, robo: "", navegador: "", sistema: "", posicao: null, ...mais,
});
export const visitas = () => [visita(46, "/", { cidade: "Curitiba", estado: "Paraná", origem: "x.com", navegador: "Chrome", sistema: "iPhone" }), visita(45, "/posts/primeiro", { site: "blog.exemplo.com.br", ms: 42, pais: "PT", cidade: "Lisbon", estado: "Lisbon", origem: "", navegador: "Firefox", sistema: "Windows" }), visita(44, "/favicon.ico", { status: 404, ms: 6 }), visita(43, "/fotos/praia.jpg", { site: "arquivos.exemplo.com.br", ip: "2001:db8::77", ms: 1077, pais: "US", origem: "", robo: "Google" }), visita(42, "/sobre", { site: "blog.exemplo.com.br", ip: "192.168.0.30", ms: 31, pais: "local" }), visita(41, "/api/status", { status: 502, ms: 9, pais: "" })];
/** Mais de uma página de tráfego, com erros e países misturados. */
export const muitasVisitas = (quantas = 130) => Array.from({ length: quantas }, (_, i) => visita(quantas - i, `/pagina/${quantas - i}`, {
  hora: new Date(Date.now() - 60_000 - i * 5000).toISOString(), status: i % 10 === 3 ? 502 : 200, pais: ["BR", "BR", "PT", "US"][i % 4]!, site: i % 3 ? "hello.exemplo.com.br" : "blog.exemplo.com.br",
}));
export const LISBOA: Posicao = { lat: 39, lon: -9 };

const lugares = (totais: Record<string, number>, mais: Partial<Lugares> = {}): Lugares => ({ lugares: Object.entries(totais).map(([nome, total]) => ({ nome, total })).sort((a, b) => b.total - a.total), fora: 0, local: 0, desconhecido: 0, ...mais });
/** Por "pais/estado", como a base DB-IP escreve os nomes. */
export const mapa = (): Record<string, Lugares> => ({
  "": lugares({ BR: 18_420, US: 2310, PT: 940, DE: 512, AR: 388, FR: 201, JP: 120, GB: 96, ES: 74, MX: 41, IT: 33, CA: 21, SG: 14, AU: 9, IN: 6, ZA: 3, GI: 2, AO: 1 }, { local: 12, desconhecido: 7 }),
  "BR/": lugares({ "São Paulo": 8210, "Santa Catarina": 3105, "Rio de Janeiro": 1990, "Minas Gerais": 1422, Paraná: 1180, "Rio Grande do Sul": 904, Bahia: 512, "Distrito Federal": 380, Pernambuco: 277, Ceará: 190, Goiás: 121, Pará: 64, Amazonas: 31, "Mato Grosso": 12, Acre: 2 }, { desconhecido: 20 }),
  "BR/Santa Catarina": lugares({ Florianópolis: 1240, Joinville: 811, Blumenau: 502, Chapecó: 233, Itajaí: 140, Criciúma: 90, Lages: 44, "São José": 21, Palhoça: 12, Brusque: 7, Tubarão: 3, Urubici: 1 }, { desconhecido: 1 }),
  "US/": lugares({ California: 900, "New York": 610, Texas: 402, Washington: 200, "District of Columbia": 98, Alaska: 60, Hawaii: 40 }),
  "FR/": lugares({ "Île-de-France": 120, "Nouvelle-Aquitaine": 40, "New Aquitaine": 30, "Fort-de-france": 11 }),
  "SG/": lugares({ Singapore: 14 }),
});

const etapa = (nome: Andamento["etapas"][number]["nome"], estado: Andamento["etapas"][number]["estado"], mais = {}) => ({ nome, estado, ms: 0, causa: null, registro: null, ...mais });
export const andamentos = {
  meio: { site_id: 1, operacao: "publicar", situacao: "andamento", causa: null, etapas: [etapa("destino", "concluida", { ms: 12 }), etapa("certificado", "andamento"), etapa("publicacao", "espera"), etapa("dns", "espera")] },
  noAr: { site_id: 1, operacao: "publicar", situacao: "concluida", causa: null, etapas: [etapa("destino", "concluida", { ms: 12 }), etapa("certificado", "concluida"), etapa("publicacao", "concluida"), etapa("dns", "concluida")] },
  dns: {
    site_id: 1, operacao: "publicar", situacao: "concluida", causa: null,
    etapas: [etapa("destino", "aviso", { causa: foraDoAr }), etapa("certificado", "concluida"), etapa("publicacao", "concluida"),
      etapa("dns", "aviso", { causa: { erro: "o DNS do endereço ainda não aponta para este servidor", acao: "Crie o registro indicado no DNS do domínio.", detalhe: "" }, registro: { tipo: "A", nome: "hello.exemplo.com.br", valor: "203.0.113.9" } })],
  },
  mudouDestino: { site_id: 1, operacao: "mudar_destino", situacao: "concluida", causa: null, etapas: [etapa("destino", "concluida", { ms: 9 }), etapa("publicacao", "concluida")] },
  pausando: { site_id: 1, operacao: "pausar", situacao: "andamento", causa: null, etapas: [etapa("publicacao", "andamento")] },
  pausou: { site_id: 1, operacao: "pausar", situacao: "concluida", causa: null, etapas: [etapa("publicacao", "concluida")] },
  continuou: { site_id: 1, operacao: "continuar", situacao: "concluida", causa: null, etapas: [etapa("destino", "concluida", { ms: 9 }), etapa("publicacao", "concluida")] },
  removendo: { site_id: 1, operacao: "remover", situacao: "andamento", causa: null, etapas: [etapa("remocao", "andamento")] },
  semEtapas: { site_id: 1, operacao: "publicar", situacao: "concluida", causa: null, etapas: [] },
  falhou: {
    site_id: 1, operacao: "publicar", situacao: "falhou",
    causa: { erro: "a Cloudflare não aceitou o token", acao: "Ele está errado, expirou, foi revogado ou não vale para o IP deste servidor. Crie um token de usuário em Meu perfil, Tokens de API.", detalhe: "Mensagem do nginx: exemplo de detalhe técnico" },
    etapas: [etapa("destino", "concluida", { ms: 12 }), etapa("certificado", "erro"), etapa("publicacao", "espera"), etapa("dns", "espera")],
  },
} satisfies Record<string, Andamento>;

export const RECUPERACAO = ["ABCD-EFGH-IJKL-MNOP", "BCDE-FGHI-JKLM-NOPQ", "CDEF-GHIJ-KLMN-OPQR", "DEFG-HIJK-LMNO-PQRS", "EFGH-IJKL-MNOP-QRST", "FGHI-JKLM-NOPQ-RSTU", "GHIJ-KLMN-OPQR-STUV", "HIJK-LMNO-PQRS-TUVW"];
export const SEGREDO = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP";
/** Só tem cara de QR: três cantos marcados e o resto variado. */
const QR = Array.from({ length: 41 }, (_, y) => Array.from({ length: 41 }, (_, x) => {
  const canto = [[0, 0], [34, 0], [0, 34]].find(([a, b]) => x >= a! && x < a! + 7 && y >= b! && y < b! + 7);
  if (!canto) return (x * 7 + y * 13 + x * y) % 3 === 0 ? "1" : "0";
  const borda = Math.max(Math.abs(x - canto[0]! - 3), Math.abs(y - canto[1]! - 3));
  return borda === 2 ? "0" : "1";
}).join(""));

export const conta = (id: number, nome: string, mais: Partial<Conta> = {}): Conta => ({
  id, nome, usuario: `${nome.split(" ")[0]!.toLowerCase()}@exemplo.com.br`, papel: "gestor", ativo: true, sites: [], ultimo_acesso: new Date(Date.now() - 3_600_000).toISOString(), celular: true, celular_obrigatorio: id > 1, recuperacao: 7, ...mais,
});
export const tresPessoas = () => [conta(1, "Ana Exemplo", { papel: "administrador" }), conta(2, "Bia Exemplo", { sites: [2, 3], ultimo_acesso: daqui(-1) }), conta(3, "Davi Exemplo", { papel: "leitura", ativo: false, sites: [1], ultimo_acesso: null })];
export const umConvite = (mais: Partial<ConviteFeito> = {}): ConviteFeito => ({ id: 5, usuario_id: 0, nome: "Caio Exemplo", papel: "leitura", sites: [1, 2, 3], criado: daqui(-0.1), vence: daqui(1.9), ...mais });

export const PERMISSAO: Causa = { erro: "falta permissão no token", acao: "Na Cloudflare, dê a ele Zona > Zona > Ler e Zona > DNS > Editar.", detalhe: "" };
export const certificado = (id: number, nome: string, dias: number, mais: Partial<Certificado> = {}): Certificado => ({
  id, nomes: nome.startsWith("*.") ? [nome, nome.slice(2)] : [nome], origem: "site", estado: "em_dia", causa: null, token_id: 3, trocar_token: false,
  inicio: daqui(dias - 90), fim: daqui(dias), dias, resta: Math.round((dias / 90) * 100), sites: [{ id, endereco: nome.replace("*", "app") }], ...mais,
});
const CERTIFICADOS: [string, number, number][] = [["*.exemplo.org", 21, 2], ["wiki.exemplo.org", 33, 1], ["*.lab.exemplo.com.br", 38, 2], ["cliente-dois.exemplo.com", 49, 1], ["*.exemplo.com.br", 58, 3], ["cliente-um.exemplo.com", 66, 1], ["status.exemplo.net", 72, 1], ["*.familia.exemplo.net", 77, 5], ["loja.exemplo.net", 84, 1], ["fotos.exemplo.net", 86, 1], ["agenda.exemplo.net", 88, 1], ["atendimento-ao-cliente-com-nome-comprido.exemplo.com", 90, 1]];
/** Como o painel manda: primeiro o que falhou, depois quem vence antes. */
export const certificados = (quantos: number) => CERTIFICADOS.slice(0, quantos).map(([nome, dias, sites], i) => certificado(i + 2, nome, dias, {
  sites: Array.from({ length: sites }, (_, s) => ({ id: s + 1, endereco: nome.replace("*", ["app", "api", "blog", "agenda", "receitas"][s]!) })),
  ...(i === 0 && quantos > 1 && { estado: "falhou", trocar_token: true, causa: PERMISSAO }),
}));

const ENVIE: Causa = { erro: "este certificado foi enviado à mão, não renova sozinho e está perto do fim", acao: "Envie um novo em Certificados.", detalhe: "" };
/** Um cadastrado por alguém: vale, mas o painel nunca renova. */
export const enviado = (id: number, nome: string, dias: number, mais: Partial<Certificado> = {}) => certificado(id, nome, dias, {
  origem: "enviado", token_id: 0, sites: [], ...(dias <= 30 && { estado: "vencendo", causa: ENVIE }), ...mais,
});
/** Só tem cara de PEM. Montado aqui para nenhum arquivo do repositório parecer ter uma chave. */
export const pem = (tipo: string, texto: string) => ["-----BEGIN ", "-----\n", "\n-----END ", "-----\n"].reduce((s, p, i) => s + p + [tipo, btoa(texto), tipo, ""][i], "");
export const LIDO = { nomes: ["*.meu.exemplo.net", "meu.exemplo.net"], emissor: "Autoridade Exemplo, Exemplo R1", inicio: daqui(-5), fim: daqui(360), avisa_em: daqui(330), aviso: null as Causa | null };
export const AUTOASSINADO: Causa = { erro: "os navegadores podem não confiar neste certificado: ele é autoassinado", acao: "Use assim só se os seus aparelhos já confiam nele.", detalhe: "" };

export const CODIGO_CONVITE = "q3v0nTzL2xY8bWm4KcR1Dg";
export const SENHA = "uma frase bem comprida";
export const titulo = (page: Page) => page.getByRole("heading", { level: 1 });
export const janela = (page: Page) => page.getByRole("dialog");
const mudanca = (id: number, acao: string, alvo: string, mais: Partial<Mudanca> = {}): Mudanca => ({ id, quando: new Date(Date.now() - (100 - id) * 5_400_000).toISOString(), autor_id: 1, autor: "Ana Exemplo", acao, alvo, papel: "", ...mais });
export const mudancas = () => [
  mudanca(99, "site_destino_mudado", "blog.exemplo.com.br", { autor: "Bia Exemplo" }), mudanca(98, "pessoa_convidada", "Caio Exemplo", { papel: "leitura" }), mudanca(97, "certificado_falhou", "*.exemplo.org", { autor: "ugleproxy", autor_id: 0 }),
  mudanca(96, "copia_baixada", "ugleproxy-20261226-1403.copia"), mudanca(80, "site_adicionado", "arquivos.exemplo.com.br"),
];
export const LINK = `https://192.0.2.5:9443/#convite=${CODIGO_CONVITE}`;
const feito = (): Resposta => [200, { id: 5, link: LINK, vence: daqui(1.96) }];

/** A lista de quem pode abrir o painel, vista de 192.168.1.40. */
export const redes = (...lista: [rede: string, descricao?: string][]): Redes => ({
  versao: 3, redes: lista.map(([rede, descricao = ""]) => ({ rede, descricao })), seu_ip: "192.168.1.40", sua_rede: "192.168.1.0/24", fora: false, comando: COMANDO,
});
export const COMANDO = "cd /opt/ugleproxy && docker compose exec painel ugleproxy acesso adicionar 192.168.1.40";
export const TRANCA: Resposta = [428, { erro: "o seu endereço, 192.168.1.40, está fora desta lista", acao: "Confirme ou inclua o seu endereço.", seu_ip: "192.168.1.40", comando: COMANDO }];

/** O que o painel responde sobre um domínio já conectado. */
export const conectada = (papel: Papel = "administrador"): Zona => ({
  endereco: "hello.exemplo.com.br", atendida: true, zona: "exemplo.com.br", coberto: false, nao_renova: false, navegador_avisa: false, sem_resposta: false,
  escolhas: [{ certificado: "so_este", nomes: ["hello.exemplo.com.br"] }, ...(papel === "administrador" ? [{ certificado: "todos" as const, nomes: ["*.exemplo.com.br", "exemplo.com.br"] }] : [])],
});

export type Resposta = [status: number, corpo: unknown];
export class Api {
  inicio = { falta_senha: false, entrada: true, sessao: true };
  conta: Conta = conta(1, "Ana Exemplo", { papel: "administrador" });
  usuarios: Conta[] = tresPessoas();
  convites: ConviteFeito[] = [umConvite()];
  certificados: Certificado[] = certificados(3);
  tokens: Token[] = [{ id: 3, nome: "", zonas: ["exemplo.com.br", "exemplo.org"], criado: daqui(-20) }];
  mudancas: Mudanca[] = mudancas();
  copia: SituacaoCopia = { ultima: daqui(-0.5), guardadas: 7, bytes: 48_234_496, falha: null };
  redes: Redes = redes(["192.168.1.0/24", "Casa"], ["10.8.0.5"]);
  opcoes = semOpcoes();
  zona: Zona = { endereco: "hello.exemplo.com.br", atendida: false, zona: "", coberto: false, nao_renova: false, navegador_avisa: false, sem_resposta: false, escolhas: [] };
  set papel(papel: Papel) { this.conta.papel = papel; }
  convidado: Convidado = { nome: "Maria", usuario: "", papel: "gestor" };
  sites: Site[] = tresSites();
  resumo: Resumo = resumo();
  visitas: Visita[] = visitas();
  andamento: Andamento = andamentos.noAr;
  mapa = mapa();
  /** Respostas próprias do teste, por "MÉTODO /caminho". */
  rotas: Record<string, (corpo: any) => Resposta | Promise<Resposta>> = {};
  pedidos: { rota: string; corpo: any; busca: string }[] = [];
  fora = false;

  constructor(readonly page: Page) {}

  async ligar() {
    await this.page.addInitScript(fluxoSimulado);
    await this.page.route("**/api/**", async (route) => {
      if (this.fora) return route.abort("connectionrefused");
      const pedido = route.request();
      const { pathname, search, searchParams } = new URL(pedido.url());
      const rota = `${pedido.method()} ${pathname}`;
      const corpo = pedido.postData() ? pedido.postDataJSON() : null;
      this.pedidos.push({ rota, corpo, busca: search });
      let resposta: Resposta;
      try {
        resposta = await this.responder(rota, corpo, searchParams);
      } catch {
        return route.abort("connectionreset"); // a rota própria do teste cai sem responder
      }
      const [status, json] = resposta;
      await route.fulfill({ status, json });
    });
  }

  private responder(rota: string, corpo: any, busca: URLSearchParams): Resposta | Promise<Resposta> {
    const propria = this.rotas[rota];
    if (propria) return propria(corpo);
    const livre = ["GET /api/inicio", "POST /api/senha", "POST /api/entrar", "POST /api/entrar/codigo", "POST /api/convite", "POST /api/convite/aceitar", "POST /api/convite/confirmar"].includes(rota);
    if (!livre && !this.inicio.sessao) return [401, { erro: "a sessão terminou", acao: "Entre de novo com a senha." }];
    switch (rota.replace(/\/\d+/, "/N")) {
      case "GET /api/inicio": return [200, this.inicio];
      case "GET /api/conta": return [200, this.conta];
      case "POST /api/senha":
      case "POST /api/entrar":
      case "POST /api/entrar/codigo":
        this.inicio = { falta_senha: false, entrada: true, sessao: true };
        return [200, { sessao: true, falta_codigo: false }];
      case "POST /api/convite": return [200, this.convidado];
      case "POST /api/convite/aceitar": return [200, { emissor: "ugleproxy", conta: corpo.usuario, segredo: SEGREDO, qr: QR }];
      case "POST /api/convite/confirmar":
        this.inicio = { falta_senha: false, entrada: true, sessao: true };
        this.conta = conta(2, this.convidado.nome, { papel: this.convidado.papel });
        return [200, { sessao: true, recuperacao: RECUPERACAO }];
      case "POST /api/sair":
        this.inicio.sessao = false;
        return [200, { sessao: false }];
      case "GET /api/sites": return [200, { sites: this.sites }];
      case "GET /api/resumo": return [200, this.resumo];
      case "GET /api/trafego": return [200, this.trafego(busca)];
      case "GET /api/mapa": return [200, this.mapa[busca.has("pais") ? `${busca.get("pais")}/${busca.get("estado") ?? ""}` : ""] ?? lugares({})];
      case "DELETE /api/visitas":
        this.mapa = {};
        this.resumo = { ...this.resumo, ...semVisitas(), sites: this.resumo.sites.map((s) => ({ ...s, total: 0 })) };
        this.visitas = [];
        return [200, { zeradas: true }];
      case "GET /api/visitas": return [200, [["recentes", this.visitas]]];
      case "GET /api/sites/N/etapas": return [200, [["etapas", this.andamento]]];
      case "GET /api/sites/N/opcoes": return [200, this.opcoes];
      case "GET /api/zona": return [200, this.zona];
      case "GET /api/certificados": return [200, { certificados: this.certificados }];
      case "POST /api/certificados":
        this.certificados = [...this.certificados, certificado(40, corpo.endereco, 0, { origem: "pedido", estado: "renovando", inicio: null, fim: null, dias: 0, resta: 0, sites: [] })];
        return [202, { id: 40, guardado: false }];
      case "POST /api/certificados/enviado":
        if (!corpo.salvar) return [200, LIDO];
        this.certificados = [...this.certificados.filter((c) => c.id !== corpo.trocar), enviado(corpo.trocar || 41, LIDO.nomes[0]!, 360)];
        return [200, { id: corpo.trocar || 41 }];
      case "DELETE /api/certificados/N":
        this.certificados = this.certificados.filter((c) => c.id !== Number(rota.split("/").at(-1)));
        return [200, { id: 1 }];
      case "GET /api/tokens": return [200, { tokens: this.tokens }];
      case "DELETE /api/tokens/N":
        this.tokens = this.tokens.filter((t) => t.id !== Number(rota.split("/").at(-1)));
        return [200, { id: 3 }];
      case "GET /api/usuarios": return [200, { usuarios: this.usuarios }];
      case "GET /api/convites": return [200, { convites: this.convites }];
      case "GET /api/copia": return [200, this.copia];
      case "GET /api/redes": return [200, this.redes];
      case "PUT /api/redes":
        this.redes = { ...this.redes, versao: this.redes.versao + 1, redes: corpo.redes };
        return [200, this.redes];
      case "GET /api/registro": {
        const lista = this.mudancas.filter((m) => !busca.has("antes") || m.id < Number(busca.get("antes")));
        return [200, { registro: lista.slice(0, 50), proxima: lista.length > 50 ? lista[49]!.id : 0 }];
      }
      case "POST /api/convites":
      case "POST /api/convites/N/renovar":
      case "POST /api/usuarios/N/redefinir": return feito();
      case "PUT /api/usuarios/N": {
        const p = this.usuarios.find((u) => u.id === Number(rota.split("/").at(-1)))!;
        Object.assign(p, corpo);
        return [200, p];
      }
      case "DELETE /api/usuarios/N":
        this.usuarios = this.usuarios.filter((u) => u.id !== Number(rota.split("/").at(-1)));
        return [200, { id: 1 }];
      case "DELETE /api/convites/N":
        this.convites = [];
        return [200, { id: 5 }];
      case "PUT /api/conta":
        Object.assign(this.conta, corpo);
        return [200, this.conta];
      case "PUT /api/conta/senha": return [200, { sessao: true }];
      case "POST /api/conta/celular": return [200, { emissor: "ugleproxy", conta: this.conta.usuario, segredo: SEGREDO, qr: QR }];
      case "PUT /api/conta/celular":
      case "POST /api/conta/recuperacao":
        Object.assign(this.conta, { celular: true, recuperacao: 8 });
        return [200, { recuperacao: RECUPERACAO }];
      case "POST /api/conta/celular/desligar":
        Object.assign(this.conta, { celular: false, recuperacao: 0 });
        return [200, { celular: false }];
      case "POST /api/destino/testar": return [200, { endereco: "hello.exemplo.com.br", destino: "https://192.0.2.20:3000", ok: true, ms: 12, motivo: "", cert_proprio: false, sem_criptografia: false }];
      case "POST /api/sites/N/dns": return [200, etapa("dns", "concluida")];
      case "POST /api/tokens":
        this.zona = conectada(this.conta.papel);
        return [200, { id: 3, nome: "", zonas: ["exemplo.com.br"], criado: new Date().toISOString() }];
      case "PUT /api/tokens/N": return [200, { id: 3, nome: "", zonas: ["exemplo.com.br"], criado: new Date().toISOString() }];
      case "POST /api/sites":
        this.sites = [site(1, "hello.exemplo.com.br")];
        return [202, { id: 1, aviso: null }];
      default: return [202, { id: 1 }];
    }
  }

  private trafego(q: URLSearchParams) {
    const pais = this.resumo.servidor?.pais;
    if (q.has("fora") && !pais) return { estado: "servidor_desconhecido", visitas: [], proxima: "" };
    const lista = this.visitas.filter((v) => (!q.has("erro") || (v.status >= 500 && !v.pausa)) && (!q.has("sem_robos") || !v.robo) && (!q.has("site") || v.site === q.get("site")) && (!q.has("fora") || !["", "local", pais].includes(v.pais)));
    const de = q.has("antes") ? lista.findIndex((v) => `cursor-${v.id}` === q.get("antes")) + 1 : 0;
    const visitas = lista.slice(de, de + 50);
    return { estado: "ok", visitas, proxima: lista.length > de + 50 ? `cursor-${visitas.at(-1)!.id}` : "" };
  }

  /** Espera o fluxo entregar o estado inicial: o de verdade nunca manda um evento antes dele. */
  emitir = async (caminho: string, evento: string, dados: unknown) => {
    await this.page.waitForFunction((c) => (window as any).fluxos[c]?.comecou, caminho);
    await this.page.evaluate(([c, e, d]) => (window as any).fluxos[c as string].emitir(e, d), [caminho, evento, dados] as const);
  };
  /** Prende a resposta de uma rota. Devolve quem a solta. */
  segurar(rota: string, resposta: Resposta): () => void {
    let soltar = () => {};
    const solta = new Promise<void>((ok) => { soltar = ok; });
    this.rotas[rota] = () => solta.then(() => resposta);
    return soltar;
  }
  quantos = (rota: string) => this.pedidos.filter((p) => p.rota === rota).length;
  voltar = (caminho: string) => this.page.evaluate((c) => (window as any).fluxos[c].voltar(), caminho);
  derrubar = (caminho: string) => this.page.evaluate((c) => (window as any).fluxos[c].cair(), caminho);
}

// Roda na página. O EventSource de verdade é coberto no teste com o painel sem simulação.
function fluxoSimulado() {
  const w = window as any;
  w.violacoes = [];
  addEventListener("securitypolicyviolation", (e) => w.violacoes.push(`${e.violatedDirective} ${e.blockedURI} ${e.sourceFile}`));
  w.fluxos = {};
  class Fluxo extends EventTarget {
    static CLOSED = 2;
    readyState = 0;
    comecou = false;
    onopen: (() => void) | null = null;
    onerror: (() => void) | null = null;
    constructor(url: string) {
      super();
      w.fluxos[url.replace(/\?.*/, "")] = this;
      fetch(url).then(async (r) => {
        if (this.readyState === 2) return;
        if (!r.ok) return this.recusar();
        this.readyState = 1;
        this.onopen?.();
        for (const [evento, dados] of await r.json()) this.emitir(evento, dados);
        this.comecou = true;
      }, () => this.cair());
    }
    recusar() { this.readyState = 2; this.onerror?.(); }
    cair() { this.readyState = 0; this.onerror?.(); }
    voltar() { this.readyState = 1; this.onopen?.(); }
    // Fechado, o de verdade não entrega mais nada, nem o que já estava a caminho.
    emitir(evento: string, dados: unknown) { if (this.readyState !== 2) this.dispatchEvent(new MessageEvent(evento, { data: JSON.stringify(dados) })); }
    close() { this.readyState = 2; }
  }
  w.EventSource = Fluxo;
}

/** Todo teste falha com violação da política de conteúdo ou erro de JavaScript. */
export const test = base.extend<{ api: Api; erros: string[] }>({
  erros: [async ({ page }, use) => {
    const erros: string[] = [];
    page.on("pageerror", (e) => erros.push(String(e)));
    page.on("console", (m) => {
      if (m.type() === "error" && !m.text().startsWith("Failed to load resource")) erros.push(m.text());
      if (/Content.Security.Policy/i.test(m.text())) erros.push(m.text());
    });
    await use(erros);
    if (!page.isClosed()) erros.push(...((await page.evaluate(() => (window as any).violacoes).catch(() => null)) ?? []));
    expect(erros).toEqual([]);
  }, { auto: true }],
  api: async ({ page }, use) => {
    const api = new Api(page);
    await api.ligar();
    await use(api);
  },
});
export { expect };

export async function semRolagemLateral(page: Page) {
  // Espera o fluxo medir de novo depois de uma mudança de largura.
  await expect.poll(() => page.evaluate(() => {
    const d = document.documentElement;
    // O menu do celular rola de lado por desenho.
    const fora = [...document.querySelectorAll("body *")].filter((e) => e.getBoundingClientRect().right > d.clientWidth + 1 && !e.closest("svg, .so-leitor, nav a") && getComputedStyle(e.parentElement!).textOverflow !== "ellipsis").map((e) => `${e.tagName}.${e.className}`);
    return { rola: d.scrollWidth - d.clientWidth, fora };
  })).toEqual({ rola: 0, fora: [] });
}

/** Nada do que é secreto fica no navegador, no endereço nem na página. */
export async function semSegredo(page: Page, ...segredos: string[]) {
  const guardado = await page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }, document.cookie, location.href, history.state, document.documentElement.outerHTML, [...document.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>("input, textarea")].map((i) => i.value)]));
  for (const s of segredos) expect(guardado).not.toContain(s);
}

/** Cada estado de tela: axe, sem rolagem lateral, alvos de toque, 320 px e imagem. */
export const capturar = (estados: Record<string, (page: Page, api: Api) => Promise<void>>) => test.describe("estados", () => {
  for (const [nome, preparar] of Object.entries(estados)) {
    test(nome, async ({ page, api }, info) => {
      const celular = info.project.name.startsWith("celular");
      if (nome !== "15-painel") await page.emulateMedia({ reducedMotion: "reduce" });
      await preparar(page, api);
      await page.evaluate(() => document.fonts.ready);
      // O que se conta é cada pedido, um hit. Vale também para o que só o leitor de tela diz.
      expect(await page.evaluate(() => [document.title, document.body.textContent!, ...[...document.querySelectorAll("*")].flatMap((e) =>
        ["aria-label", "aria-description", "title", "placeholder", "alt"].map((a) => e.getAttribute(a) ?? ""))].filter((t) => /\bvisitas?\b/i.test(t)))).toEqual([]);
      const pasta = process.env.CAPTURAS;
      if (pasta) await page.screenshot({ path: `${pasta}/${nome}-${info.project.name}.png`, fullPage: nome !== "32-trafego-novas-esperando" && !(await janela(page).count()) });
      const { violations } = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa", "best-practice"]).analyze();
      expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(" ")}`)).toEqual([]);
      await semRolagemLateral(page);
      if (!celular) return;
      const pequenos = await page.evaluate(() =>
        [...document.querySelectorAll("button, summary, input, textarea, select, a")].filter((e) => {
          // Em uma opção, a frase inteira é o alvo.
          const { width, height } = (e.closest(".opcao") ?? e).getBoundingClientRect();
          // Link no meio de uma frase é exceção da norma. As barras têm a tabela como alternativa.
          const noTexto = e.tagName === "A" && getComputedStyle(e).display === "inline";
          return width > 0 && !noTexto && !e.closest(".barras") && (height < 44 || width < 44);
        }).map((e) => e.textContent || e.id));
      expect(pequenos).toEqual([]);
      await page.setViewportSize({ width: 320, height: 640 });
      await semRolagemLateral(page);
      if (pasta && info.project.name === "celular-claro") await page.screenshot({ path: `${pasta}/${nome}-320.png`, fullPage: !(await janela(page).count()) });
    });
  }
});
