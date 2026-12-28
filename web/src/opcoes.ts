import type { Avancadas, Balanceamento, NomeOpcao } from "./api";
import { contar } from "./formato";
import { t } from "./i18n";

/** O que o site mostra decide quais campos valem. Os outros ficam guardados no rascunho para a pessoa poder voltar. */
export type Rascunho = Avancadas & { tipo: "servico" | "pagina" | "regras" };
export type Secao = "destino" | "regras" | "cabecalhos" | "senha" | "seguranca" | "cloudflare";

export const SECOES: Record<Secao, string> = {
  get destino() { return t("O que o site mostra"); },
  get regras() { return t("Caminhos com outro destino"); },
  get cabecalhos() { return t("Cabeçalhos para o destino"); },
  get senha() { return t("Senha antes de abrir"); },
  get seguranca() { return t("Segurança no navegador"); },
  get cloudflare() { return t("Cloudflare na frente"); },
};
/** Para a lista de sites, que só recebe os nomes. */
export const NOMES: Record<NomeOpcao, string> = {
  get outros() { return t("mais de um destino"); }, get regras() { return t("caminhos com outro destino"); }, get cabecalhos() { return t("cabeçalhos"); }, get senha() { return t("senha"); }, get pagina() { return t("página fixa"); }, get seguranca() { return t("segurança no navegador"); }, get cloudflare() { return t("Cloudflare na frente"); },
};

export const BALANCEAMENTOS: Record<Balanceamento, { titulo: string; texto: string; resumo: string }> = {
  "": { get titulo() { return t("Rodízio"); }, get texto() { return t("Um hit para cada destino, na vez. Use quando os servidores são parecidos."); }, get resumo() { return t("em rodízio"); } },
  peso: { get titulo() { return t("Rodízio com peso"); }, get texto() { return t("O destino com peso maior recebe mais hits. Use quando um servidor é mais forte. O peso fica junto de cada destino, acima."); }, get resumo() { return t("por peso"); } },
  menos_conexoes: { get titulo() { return t("Menos conexões"); }, get texto() { return t("O hit vai para o destino menos ocupado na hora. Use quando alguns pedidos demoram, como vídeo ou download."); }, get resumo() { return t("por menos conexões"); } },
  mesmo_servidor: { get titulo() { return t("Mesmo visitante, mesmo servidor"); }, get texto() { return t("Um cookie mantém a pessoa no destino em que ela começou. Use quando o login só vale nele."); }, get resumo() { return t("com cada visitante no mesmo servidor"); } },
  reserva: { get titulo() { return t("Reserva"); }, get texto() { return t("O destino 1 atende tudo e os outros só entram quando ele não responde. Um erro como 503 conta como resposta. Use quando os outros são só para emergência."); }, resumo: "" },
};

export const SEM_OPCOES: Avancadas["opcoes"] = {
  cloudflare: "", outros: [], balanceamento: "", pesos: [], regras: [], sem_regra: "", cabecalhos: [], senha: null, pagina: "",
  seguranca: { hsts_dias: 0, hsts_subdominios: false, hsts_preload: false, nosniff: false, referencia: "", esconder_servidor: false },
};

/** 20 sorteios entre 64 caracteres. 64 divide 256, então o resto não favorece nenhum. */
export const novaSenha = () =>
  Array.from(crypto.getRandomValues(new Uint8Array(20)), (n) => "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"[n % 64]).join("");

/** No rascunho, cada destino sempre tem um peso. */
export const rascunhoDe = (a: Avancadas): Rascunho => ({
  ...structuredClone(a),
  opcoes: { ...structuredClone(a.opcoes), pesos: a.opcoes.pesos.length ? [...a.opcoes.pesos] : [1, ...a.opcoes.outros.map(() => 1)] },
  tipo: a.opcoes.pagina ? "pagina" : a.opcoes.sem_regra ? "regras" : "servico",
});

export const pedidoDe = ({ versao, tipo, destino, opcoes }: Rascunho): Avancadas => ({
  versao,
  destino: tipo === "servico" ? destino.trim() : "",
  opcoes: {
    ...opcoes,
    outros: tipo === "servico" ? opcoes.outros : [],
    balanceamento: tipo === "servico" && opcoes.outros.length ? opcoes.balanceamento : "",
    pesos: tipo === "servico" && opcoes.outros.length && opcoes.balanceamento === "peso" ? opcoes.pesos : [],
    // O espaço faz o painel reclamar da página em branco, não do destino.
    pagina: tipo === "pagina" ? opcoes.pagina || " " : "",
    sem_regra: tipo === "regras" ? opcoes.sem_regra || "404" : "",
  },
});

/** Uma opção em palavras comuns. */
export function resumir(secao: Secao, { destino, opcoes: o }: Avancadas): string {
  switch (secao) {
    case "destino":
      if (o.pagina) return t("Mostra uma página fixa.");
      if (o.sem_regra) return t("Só abre os caminhos com regra. O resto recebe o erro %s.", o.sem_regra);
      if (o.outros.length && o.balanceamento !== "reserva") return t("Divide os hits entre %s destinos, %s.", o.outros.length + 1, BALANCEAMENTOS[o.balanceamento].resumo);
      {
      const para = destino || t("um destino que falta digitar");
      return o.outros.length ? t("Envia para %s e deixa %s de reserva.", para, contar(o.outros.length, t("destino"), t("destinos"))) : t("Envia para %s.", para);
    }
    case "regras": return o.regras.length ? `${contar(o.regras.length, t("regra"), t("regras"))}: ${o.regras.map((r) => r.caminho || t("sem caminho")).join(", ")}.` : t("Desligado. Todos os caminhos vão para o mesmo lugar.");
    case "cabecalhos": return o.cabecalhos.length ? t("Manda %s.", o.cabecalhos.map((c) => c.nome || t("um sem nome")).join(", ")) : t("Desligado.");
    case "senha": return o.senha ? t("Pede usuário e senha. O usuário é %s.", o.senha.usuario || t("o que falta digitar")) : t("Desligada. Qualquer pessoa abre o site.");
    case "seguranca": {
      const s = o.seguranca;
      const ligadas = [s.hsts_dias && t("só abre com HTTPS"), s.nosniff && t("não adivinha o tipo dos arquivos"), s.referencia && t("conta menos sobre de onde a pessoa veio"), s.esconder_servidor && t("esconde o programa do destino")].filter(Boolean).join(", ");
      return ligadas ? `${ligadas[0]!.toUpperCase()}${ligadas.slice(1)}.` : t("Desligada.");
    }
    case "cloudflare": return { "": t("Desligada."), confiar: t("Aceita hits pela Cloudflare e direto."), exigir: t("Só aceita hits que vêm da Cloudflare.") }[o.cloudflare];
  }
}

const parte = (secao: Secao, { destino, opcoes: o }: Avancadas) => (secao === "destino" ? [destino, o.outros, o.balanceamento, o.pesos, o.pagina, o.sem_regra] : o[secao]);

/** O que o Salvar vai mudar. */
export const mudancas = (antes: Avancadas, depois: Avancadas): { secao: Secao; texto: string }[] =>
  (Object.keys(SECOES) as Secao[]).filter((s) => JSON.stringify(parte(s, antes)) !== JSON.stringify(parte(s, depois))).map((secao) => {
    const texto = resumir(secao, depois);
    return { secao, texto: texto === resumir(secao, antes) ? t("%s O conteúdo mudou.", texto) : texto };
  });

/** Outra pessoa salvou no meio: o que não foi mexido aqui passa a ser o dela.
 * deFora: o que veio dela. trocadas: o que os dois mudaram e vale o daqui. */
export function reaplicar(r: Rascunho, antes: Avancadas, novas: Avancadas): { rascunho: Rascunho; deFora: Secao[]; trocadas: Secao[] } {
  const daqui = mudancas(antes, pedidoDe(r)).map((m) => m.secao);
  const dela = mudancas(antes, novas).map((m) => m.secao);
  const rascunho = rascunhoDe(novas);
  for (const s of daqui) {
    if (s !== "destino") Object.assign(rascunho.opcoes, { [s]: r.opcoes[s] });
    else {
      const { outros, balanceamento, pesos, pagina, sem_regra } = r.opcoes;
      Object.assign(rascunho, { tipo: r.tipo, destino: r.destino });
      Object.assign(rascunho.opcoes, { outros, balanceamento, pesos, pagina, sem_regra });
    }
  }
  return { rascunho, deFora: dela.filter((s) => !daqui.includes(s)), trocadas: dela.filter((s) => daqui.includes(s)) };
}

/** campo: o de docs/api.md, como "regras.0.caminho". */
export const secaoDoCampo = (campo = ""): Secao | undefined => {
  const nome = campo.split(".")[0]!;
  return ["outros", "balanceamento", "pesos", "pagina", "sem_regra"].includes(nome) ? "destino" : Object.hasOwn(SECOES, nome) ? (nome as Secao) : undefined;
};
