import type { Page } from "@playwright/test";
import type { Avancadas } from "../web/src/api";
import { type Api, andamentos, capturar, conta, expect, foraDoAr, janela, semOpcoes, semSegredo, site, test, tresSites } from "./simulada";

const SEGREDO = "segredo-de-mentira-0123456789";
const HTML = "<!doctype html>\n<title>Voltamos logo</title>\n<h1>Voltamos logo</h1>";

const cheias = (): Avancadas => ({
  versao: "a1",
  destino: "http://192.0.2.21:3000",
  opcoes: {
    cloudflare: "exigir", outros: ["http://192.0.2.31:3000"], balanceamento: "", pesos: [], sem_regra: "",
    regras: [{ caminho: "/api", exata: false, destino: "http://192.0.2.32:4000", tirar_prefixo: true, cabecalhos: [{ nome: "X-Api-Key", valor: null, secreto: true }] }, { caminho: "/webhook", exata: true, destino: "http://192.0.2.33:5000", tirar_prefixo: false, cabecalhos: [] }],
    cabecalhos: [{ nome: "X-Ambiente", valor: "producao", secreto: false }, { nome: "X-Chave", valor: null, secreto: true }],
    seguranca: { hsts_dias: 30, hsts_subdominios: false, hsts_preload: false, nosniff: true, referencia: "same-origin", esconder_servidor: true },
    senha: { usuario: "convidado", valor: null }, pagina: "",
  },
});
const comTudo = () => [site(1, "hello.exemplo.com.br", { opcoes: ["cloudflare", "outros", "regras", "cabecalhos", "seguranca", "senha"], outros_destinos: [{ ...site(9, "x").destino, url: "http://192.0.2.31:3000", caminho: "" }] }), ...tresSites().slice(1)];

const abrir = async (page: Page, secao?: string) => {
  if (!page.url().endsWith("/sites")) await page.goto("/sites");
  await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
  await page.getByRole("button", { name: "Opções avançadas" }).click();
  await expect(page.getByRole("dialog", { name: "Opções avançadas de hello.exemplo.com.br" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Salvar tudo" })).toBeVisible();
  if (secao) {
    await page.getByRole("button", { name: `Mudar ${secao}` }).click();
    await expect(page.getByRole("dialog", { name: secao, exact: true })).toBeVisible();
  }
};
const pronto = (page: Page) => janela(page).getByRole("button", { name: "Pronto" }).click();
const salvar = (page: Page) => janela(page).getByRole("button", { name: "Salvar tudo" }).click();
const enviado = (api: Api) => api.pedidos.filter((p) => p.rota === "PUT /api/sites/1/opcoes").at(-1)?.corpo;

test.describe("fluxos", () => {
  test.beforeEach(({ api }) => { api.sites = tresSites(); });

  test("várias opções, um salvar só, com o resumo do que muda", async ({ page, api }) => {
    await abrir(page);
    await expect(janela(page).getByText("Ao salvar, muda isto")).toHaveCount(0);
    await page.getByRole("button", { name: "Mudar Senha antes de abrir" }).click();
    await page.getByLabel("Pedir usuário e senha").check();
    await page.getByRole("textbox", { name: "Usuário" }).fill("convidado");
    await expect(page.getByRole("textbox", { name: "Senha" })).toHaveAttribute("type", "password");
    await page.getByRole("textbox", { name: "Senha" }).fill(SEGREDO);
    await pronto(page);
    // Quem volta continua de onde estava.
    await expect(page.getByRole("button", { name: "Mudar Senha antes de abrir" })).toBeFocused();
    await page.getByRole("button", { name: "Mudar O que o site mostra" }).click();
    await page.getByRole("button", { name: "Dividir com outro destino" }).click();
    await page.getByLabel("Destino 2", { exact: true }).fill("192.0.2.31:3000");
    await pronto(page);
    await expect(janela(page).locator(".vai-mudar li")).toHaveText(["O que o site mostra: Divide os hits entre 2 destinos, em rodízio.", "Senha antes de abrir: Pede usuário e senha. O usuário é convidado."]);
    expect(enviado(api)).toBeUndefined();
    await salvar(page);
    await expect(janela(page)).toHaveCount(0);
    const quero = semOpcoes();
    quero.opcoes.outros = ["192.0.2.31:3000"];
    quero.opcoes.senha = { usuario: "convidado", valor: SEGREDO };
    expect(enviado(api)).toEqual(quero);
    await semSegredo(page, SEGREDO);
  });

  test("o tipo de balanceamento só aparece com dois destinos e o peso só no tipo dele", async ({ page, api }) => {
    await abrir(page, "O que o site mostra");
    const tipos = page.getByRole("group", { name: "Como dividir os hits" });
    await expect(tipos).toHaveCount(0);
    await page.getByRole("button", { name: "Dividir com outro destino" }).click();
    await page.getByLabel("Destino 2", { exact: true }).fill("192.0.2.31:3000");
    await page.getByRole("button", { name: "Dividir com outro destino" }).click();
    await page.getByLabel("Destino 3", { exact: true }).fill("192.0.2.32:3000");
    await expect(tipos.getByRole("radio")).toHaveCount(5);
    await expect(tipos.getByLabel("Rodízio", { exact: false }).first()).toBeChecked();
    await expect(page.getByLabel(/^Peso do destino/)).toHaveCount(0);
    await tipos.getByLabel("Rodízio com peso").check();
    await expect(page.getByLabel(/^Peso do destino/)).toHaveCount(3);
    await page.getByLabel("Peso do destino 1").fill("5");
    await page.getByLabel("Peso do destino 3").fill("7x");
    await expect(page.getByLabel("Peso do destino 3")).toHaveValue("7");
    // O peso acompanha o destino dele.
    await page.getByRole("button", { name: "Remover o destino 2" }).click();
    await expect(page.getByLabel("Peso do destino 2")).toHaveValue("7");
    await pronto(page);
    await expect(janela(page).locator(".vai-mudar li")).toHaveText(["O que o site mostra: Divide os hits entre 2 destinos, por peso."]);
    await salvar(page);
    await expect(janela(page)).toHaveCount(0);
    expect(enviado(api).opcoes).toMatchObject({ outros: ["192.0.2.32:3000"], balanceamento: "peso", pesos: [5, 7] });
  });

  test("voltar a um destino limpa o tipo e o peso", async ({ page, api }) => {
    api.opcoes = cheias();
    Object.assign(api.opcoes.opcoes, { balanceamento: "peso", pesos: [3, 2] });
    await abrir(page, "O que o site mostra");
    await expect(page.getByLabel("Peso do destino 1")).toHaveValue("3");
    await page.getByRole("button", { name: "Remover o destino 2" }).click();
    await expect(page.getByLabel(/^Peso do destino/)).toHaveCount(0);
    await page.getByRole("button", { name: "Dividir com outro destino" }).click();
    await expect(page.getByLabel(/^Peso do destino/)).toHaveCount(0);
    await page.getByRole("button", { name: "Remover o destino 2" }).click();
    await pronto(page);
    await salvar(page);
    await expect.poll(() => enviado(api)?.opcoes).toMatchObject({ outros: [], balanceamento: "", pesos: [] });
  });

  test("o peso que não serve é avisado antes de salvar", async ({ page, api }) => {
    api.opcoes = cheias();
    Object.assign(api.opcoes.opcoes, { balanceamento: "peso", pesos: [3, 2] });
    await abrir(page, "O que o site mostra");
    const campo = page.getByLabel("Peso do destino 2");
    for (const [valor, serve] of [["", false], ["0", false], ["101", false], ["1", true], ["100", true]] as const) {
      await campo.fill(valor);
      if (serve) await expect(page.getByText("Esse peso não serve.")).toHaveCount(0);
      else await expect(campo).toHaveAccessibleDescription(/Esse peso não serve\. Use um número inteiro de 1 a 100\./);
    }
    expect(enviado(api)).toBeUndefined();
  });

  test("a ajuda diz o que cada tipo faz de verdade", async ({ page, api }) => {
    api.opcoes = cheias();
    api.opcoes.opcoes.cloudflare = "";
    await abrir(page, "O que o site mostra");
    await expect(page.getByText("Depois de duas falhas, o que falhou fica 30 segundos de fora.")).toBeVisible();
    await expect(page.getByText(/quando ele não responde\. Um erro como 503 conta como resposta/)).toBeVisible();
    await page.getByLabel("Mesmo visitante, mesmo servidor").check();
    await expect(page.getByText(/Tirar um destino da lista também pode mudar/)).toBeVisible();
    await expect(page.getByText(/A Cloudflare pode parar de guardar/)).toHaveCount(0);
    await pronto(page);
    await page.getByRole("button", { name: "Mudar Cloudflare na frente" }).click();
    await page.getByLabel("Pela Cloudflare e direto").check();
    await pronto(page);
    await page.getByRole("button", { name: "Mudar O que o site mostra" }).click();
    await expect(page.getByText(/A Cloudflare pode parar de guardar/)).toBeVisible();
  });

  test("o peso recusado abre no campo dele", async ({ page, api }) => {
    api.opcoes = cheias();
    Object.assign(api.opcoes.opcoes, { balanceamento: "peso", pesos: [3, 2] });
    api.rotas["PUT /api/sites/1/opcoes"] = () => [422, { campo: "pesos.1", erro: "esse peso não serve", acao: "Use um número inteiro de 1 a 100." }];
    await abrir(page, "O que o site mostra");
    await page.getByLabel("Peso do destino 2").fill("");
    await pronto(page);
    await salvar(page);
    await expect(page.getByLabel("Peso do destino 2")).toBeFocused();
    await expect(page.getByLabel("Peso do destino 2")).toHaveAccessibleDescription(/Esse peso não serve\. Use um número inteiro de 1 a 100\./);
    expect(enviado(api).opcoes.pesos).toEqual([3, 0]);
  });

  test("regra com cabeçalho secreto", async ({ page, api }) => {
    await abrir(page, "Caminhos com outro destino");
    await page.getByRole("button", { name: "Adicionar regra" }).click();
    await page.getByLabel("Caminho", { exact: true }).fill("/api");
    await page.getByLabel("Destino da regra").fill("192.0.2.32:4000");
    await page.getByLabel("Tirar o caminho antes de enviar").check();
    await page.getByText("Cabeçalhos desta regra").click();
    await page.getByRole("button", { name: "Adicionar cabeçalho" }).click();
    await page.getByLabel("Nome").fill("X-Api-Key");
    await page.getByLabel("Valor").fill(SEGREDO);
    await expect(page.getByLabel("Valor")).toHaveAttribute("type", "password");
    await expect(page.getByLabel("Valor")).toHaveAttribute("autocomplete", "new-password");
    await pronto(page);
    await salvar(page);
    await expect(janela(page)).toHaveCount(0);
    expect(enviado(api).opcoes.regras).toEqual([{ caminho: "/api", exata: false, destino: "192.0.2.32:4000", tirar_prefixo: true, cabecalhos: [{ nome: "X-Api-Key", valor: SEGREDO, secreto: true }] }]);
    await semSegredo(page, SEGREDO);
  });

  test("salvar sem redigitar mantém o que é secreto", async ({ page, api }) => {
    api.opcoes = cheias();
    await abrir(page, "Cabeçalhos para o destino");
    await expect(page.getByText("O valor guardado continua. Digite só para trocar.")).toBeVisible();
    await page.getByLabel("Valor").first().fill("teste");
    await pronto(page);
    await expect(janela(page).locator(".vai-mudar li")).toHaveText(["Cabeçalhos para o destino: Manda X-Ambiente, X-Chave. O conteúdo mudou."]);
    await salvar(page);
    const quero = cheias();
    quero.opcoes.cabecalhos[0]!.valor = "teste";
    await expect.poll(() => enviado(api)).toEqual(quero);
  });

  test("a recusa do painel abre a opção e o campo certos", async ({ page, api }) => {
    api.opcoes = cheias();
    api.rotas["PUT /api/sites/1/opcoes"] = () => [422, { campo: "regras.1.caminho", erro: "esse caminho não serve", acao: "Comece com /." }];
    await abrir(page, "Caminhos com outro destino");
    await page.getByLabel("Caminho", { exact: true }).nth(1).fill("webhook");
    await pronto(page);
    await salvar(page);
    const campo = page.getByLabel("Caminho", { exact: true }).nth(1);
    await expect(campo).toBeFocused();
    await expect(campo).toHaveAccessibleDescription(/Esse caminho não serve\. Comece com \//);
    await campo.fill("/webhook2");
    await expect(page.getByText("Esse caminho não serve.")).toHaveCount(0);
    delete api.rotas["PUT /api/sites/1/opcoes"];
    await pronto(page);
    await salvar(page);
    await expect(janela(page)).toHaveCount(0);
  });

  test("erro que não é de um campo aparece na lista e nada se perde", async ({ page, api }) => {
    api.rotas["PUT /api/sites/1/opcoes"] = () => [409, { erro: "esse site já tem uma mudança em andamento", acao: "Espere ela terminar e tente de novo." }];
    await abrir(page, "Cloudflare na frente");
    await page.getByLabel("Só pela Cloudflare").check();
    await expect(page.getByText("Confira se a nuvem está laranja.")).toBeVisible();
    await pronto(page);
    await salvar(page);
    await expect(janela(page).getByText("Esse site já tem uma mudança em andamento.")).toBeVisible();
    await expect(janela(page).locator(".vai-mudar li")).toHaveCount(1);
  });

  test("opções mudadas por outra pessoa entram e o que foi digitado fica", async ({ page, api }) => {
    api.rotas["PUT /api/sites/1/opcoes"] = () => [409, { mudou: true, erro: "as opções do site mudaram enquanto você as editava", acao: "Abra as opções de novo, confira e repita a mudança." }];
    await abrir(page, "Segurança no navegador");
    await page.getByLabel("Não adivinhar o tipo dos arquivos").check();
    await pronto(page);
    const nova = semOpcoes();
    nova.versao = "b2";
    nova.opcoes.senha = { usuario: "convidado", valor: null };
    api.opcoes = nova;
    await salvar(page);
    const aviso = janela(page).getByText("Alguém salvou estas opções enquanto você editava.");
    await expect(aviso).toBeVisible();
    await expect(janela(page).getByText(/Entrou aqui o que mudou: Senha antes de abrir\./)).toBeVisible();
    await expect(janela(page).locator(".vai-mudar li")).toHaveText(["Segurança no navegador: Não adivinha o tipo dos arquivos."]);
    await expect(page.getByRole("button", { name: "Salvar tudo" })).toBeFocused();
    delete api.rotas["PUT /api/sites/1/opcoes"];
    await salvar(page);
    await expect(janela(page)).toHaveCount(0);
    expect(enviado(api)).toMatchObject({ versao: "b2", opcoes: { senha: { usuario: "convidado", valor: null }, seguranca: { nosniff: true } } });
  });

  test("a senha aleatória enche o campo e aparece para anotar", async ({ page, api }) => {
    await abrir(page, "Senha antes de abrir");
    await page.getByLabel("Pedir usuário e senha").check();
    await page.getByRole("textbox", { name: "Usuário" }).fill("convidado");
    await page.getByRole("button", { name: "Gerar senha aleatória" }).click();
    const sorteada = await page.getByRole("textbox", { name: "Senha" }).inputValue();
    expect(sorteada.length).toBeGreaterThanOrEqual(12);
    await expect(janela(page).locator("dl.comando")).toContainText("Senha sorteada");
    await expect(janela(page).locator("dl.comando")).toContainText(sorteada);
    await pronto(page);
    await salvar(page);
    await expect.poll(() => enviado(api)?.opcoes.senha).toEqual({ usuario: "convidado", valor: sorteada });
  });

  test("um site nasce protegido", async ({ page, api }) => {
    api.zona = { ...api.zona, atendida: true, zona: "exemplo.com.br", coberto: true };
    await proteger(page);
    // Fechar a janela não perde a proteção em silêncio.
    await janela(page).getByRole("button", { name: "Cancelar" }).click();
    await page.getByRole("button", { name: "Adicionar site" }).click();
    await expect(janela(page).getByText(/O site já nasce com: Senha antes de abrir, Cloudflare na frente/)).toBeVisible();
    let recusar = true;
    api.rotas["POST /api/sites"] = () => recusar ? [422, { campo: "senha.valor", erro: "a senha tem o tamanho errado", acao: "Use de 12 a 72 letras." }] : [202, { id: 1, aviso: null }];
    const publicar = async () => {
      await janela(page).getByRole("button", { name: /Continuar|Publicar site/ }).click();
      await janela(page).getByRole("button", { name: "Publicar site" }).click();
    };
    await publicar();
    const senha = page.getByRole("textbox", { name: "Senha" });
    await expect(senha).toBeFocused();
    await expect(senha).toHaveAccessibleDescription(/A senha tem o tamanho errado/);
    await senha.fill(SEGREDO);
    await pronto(page);
    recusar = false;
    await janela(page).getByRole("button", { name: "Usar no site" }).click();
    await janela(page).getByRole("button", { name: "Publicar site" }).click();
    await expect(page.getByRole("dialog", { name: "Adicionar site" })).toHaveCount(0);
    const corpo = api.pedidos.filter((p) => p.rota === "POST /api/sites").at(-1)!.corpo;
    expect(corpo).toMatchObject({ endereco: "hello.exemplo.com.br", destino: "https://192.0.2.20:3000", opcoes: { cloudflare: "exigir", senha: { usuario: "convidado", valor: SEGREDO } } });
    await semSegredo(page, SEGREDO);
  });

  test("um site de página fixa nasce sem pedir destino", async ({ page, api }) => {
    api.zona = { ...api.zona, atendida: true, zona: "exemplo.com.br", coberto: true };
    await page.goto("/");
    await page.getByRole("link", { name: "Sites" }).click();
    await page.getByRole("button", { name: "Adicionar site" }).click();
    await page.getByLabel("Endereço do site").fill("hello.exemplo.com.br");
    await page.getByRole("button", { name: "Proteger antes de publicar" }).click();
    await page.getByRole("button", { name: "Mudar O que o site mostra" }).click();
    await page.getByLabel("Uma página fixa").check();
    await page.getByLabel("HTML da página").fill(HTML);
    await page.goBack();
    await janela(page).getByRole("button", { name: "Usar no site" }).click();
    await expect(page.getByLabel("Onde ele está rodando")).toHaveCount(0);
    await janela(page).getByRole("button", { name: /Continuar|Publicar site/ }).click();
    await janela(page).getByRole("button", { name: "Publicar site" }).click();
    await expect.poll(() => api.pedidos.find((p) => p.rota === "POST /api/sites")?.corpo).toMatchObject({ destino: "", opcoes: { pagina: HTML } });
    expect(api.quantos("POST /api/destino/testar")).toBe(0);
  });

  test("o gestor não vê a proteção ao adicionar", async ({ page, api }) => {
    api.conta = conta(1, "Gê", { papel: "gestor" });
    await page.goto("/sites");
    await page.getByRole("button", { name: "Adicionar site" }).click();
    await expect(page.getByLabel("Endereço do site")).toBeVisible();
    await expect(page.getByRole("button", { name: "Proteger antes de publicar" })).toHaveCount(0);
  });

  test("remover diz que as opções se perdem", async ({ page, api }) => {
    api.sites = comTudo();
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
    await page.getByRole("button", { name: "Remover site" }).click();
    await expect(janela(page).getByText(/As opções avançadas dele se perdem: Cloudflare na frente, mais de um destino.*senha\./)).toBeVisible();
    await expect(janela(page).getByText(/O que roda em .* não muda/)).toBeVisible();
  });

  test("fechar com mudanças pergunta, e o Voltar do navegador não perde nada", async ({ page }) => {
    await page.goto("/");
    await page.getByRole("link", { name: "Sites" }).click();
    await abrir(page, "Cloudflare na frente");
    await page.getByLabel("Pela Cloudflare e direto").check();
    await page.goBack();
    await expect(page.getByRole("dialog", { name: "Opções avançadas de hello.exemplo.com.br" })).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(janela(page).getByText("As mudanças nas opções ainda não foram salvas.")).toBeVisible();
    await janela(page).getByRole("button", { name: "Voltar" }).click();
    await expect(janela(page).locator(".vai-mudar li")).toHaveCount(1);
    await janela(page).getByRole("button", { name: "Cancelar" }).click();
    await page.getByRole("button", { name: "Fechar e perder" }).click();
    await expect(janela(page)).toHaveCount(0);
  });

  test("a página fixa toma o lugar do destino", async ({ page, api }) => {
    await abrir(page, "O que o site mostra");
    await page.getByLabel("Uma página fixa").check();
    await page.getByLabel("HTML da página").fill(HTML);
    await expect(page.getByText(/Ao salvar, o site deixa de usar/)).toBeVisible();
    await pronto(page);
    await salvar(page);
    await expect.poll(() => enviado(api)?.destino).toBe("");
    expect(enviado(api).opcoes.pagina).toBe(HTML);
  });

  test("o gestor sabe que há opções e não as abre", async ({ page, api }) => {
    api.conta = conta(1, "Gê", { papel: "gestor" });
    api.sites = comTudo();
    api.sites[0]!.sugere_cloudflare = false;
    await page.goto("/sites");
    await expect(page.locator(".site").first()).toContainText("Com Cloudflare na frente, mais de um destino, caminhos com outro destino, cabeçalhos, segurança no navegador, senha");
    await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
    await expect(janela(page).getByText("Só um administrador vê e muda.")).toBeVisible();
    await expect(page.getByRole("button", { name: "Opções avançadas" })).toHaveCount(0);
    expect(api.quantos("GET /api/sites/1/opcoes")).toBe(0);
  });

  test("o gestor vê que um dos outros destinos parou, sem saber qual", async ({ page, api }) => {
    api.conta = conta(1, "Gê", { papel: "gestor" });
    const outro = { ...api.sites[0]!.destino, url: "", caminho: "" };
    // O que está bem vem depois: não pode apagar a causa do outro.
    api.sites[0]!.outros_destinos = [{ ...outro, situacao: "fora_do_ar", causa: { erro: "um dos outros destinos deste site não respondeu", acao: "Peça a um administrador do painel para conferir." } }, outro];
    await page.goto("/sites");
    await expect(page.getByText("Um dos outros destinos deste site não respondeu.")).toBeVisible();
  });

  test("a sugestão abre a opção da Cloudflare", async ({ page, api }) => {
    api.sites[0]!.sugere_cloudflare = true;
    await page.goto("/sites");
    await page.getByRole("button", { name: "Ver a opção Cloudflare na frente de hello.exemplo.com.br" }).click();
    await expect(page.getByRole("dialog", { name: "Cloudflare na frente", exact: true })).toBeVisible();
    await pronto(page);
    await expect(page.getByRole("dialog", { name: "Opções avançadas de hello.exemplo.com.br" })).toBeVisible();
  });

  test("Trocar certificado diz quando a Cloudflare não respondeu", async ({ page, api }) => {
    api.zona = { ...api.zona, coberto: true, atendida: true, nao_renova: true, sem_resposta: true };
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
    await page.getByRole("button", { name: "Trocar certificado" }).click();
    await expect(janela(page).getByText("A Cloudflare não respondeu.")).toBeVisible();
    api.zona = { ...api.zona, zona: "exemplo.com.br", sem_resposta: false };
    await janela(page).getByRole("button", { name: "Perguntar de novo" }).click();
    await expect(page.getByLabel(/Todos os subdomínios/)).toBeVisible();
    await expect(janela(page).getByText("A Cloudflare não respondeu.")).toHaveCount(0);
  });
});

const proteger = async (page: Page) => {
  await page.goto("/sites");
  await page.getByRole("button", { name: "Adicionar site" }).click();
  await page.getByLabel("Endereço do site").fill("hello.exemplo.com.br");
  await page.getByLabel("Onde ele está rodando").fill("192.0.2.20:3000");
  await page.getByRole("button", { name: "Proteger antes de publicar" }).click();
  await expect(page.getByRole("dialog", { name: "Proteger antes de publicar" })).toBeVisible();
  await page.getByRole("button", { name: "Mudar Senha antes de abrir" }).click();
  await page.getByLabel("Pedir usuário e senha").check();
  await page.getByRole("textbox", { name: "Usuário" }).fill("convidado");
  await page.getByRole("textbox", { name: "Senha" }).fill(SEGREDO);
  await pronto(page);
  await page.getByRole("button", { name: "Mudar Cloudflare na frente" }).click();
  await page.getByLabel("Só pela Cloudflare").check();
  await expect(page.getByText(/Qualquer conta da Cloudflare pode mandar hits/)).toBeVisible();
  await pronto(page);
  await janela(page).getByRole("button", { name: "Usar no site" }).click();
  await expect(page.getByRole("dialog", { name: "Adicionar site" })).toBeVisible();
};

const estado = (preparar: (page: Page, api: Api) => Promise<unknown>) => async (page: Page, api: Api) => {
  api.sites = tresSites();
  await preparar(page, api);
};
const editor = (secao: string) => estado(async (page, api) => {
  api.opcoes = cheias();
  await abrir(page, secao);
});

capturar({
  "t12-01-sites": estado(async (page, api) => {
    const [a, b, c] = comTudo();
    api.sites = [
      { ...a!, outros_destinos: [{ ...a!.destino, url: "http://192.0.2.31:3000", caminho: "", situacao: "fora_do_ar", causa: { ...foraDoAr, erro: "o destino http://192.0.2.31:3000 não respondeu: conexão recusada" } }] },
      { ...b!, sugere_cloudflare: true },
      { ...c!, opcoes: ["pagina"], destino: { ...c!.destino, url: "", situacao: "nenhum", cert_proprio: false } },
    ];
    await page.goto("/sites");
    await expect(page.getByText("No ar, com um destino parado")).toBeVisible();
  }),
  "t12-02-tudo-desligado": estado((page) => abrir(page)),
  "t12-03-tudo-ligado": estado(async (page, api) => {
    api.opcoes = cheias();
    await abrir(page);
  }),
  "t12-04-resumo": estado(async (page) => {
    await abrir(page, "Senha antes de abrir");
    await page.getByLabel("Pedir usuário e senha").check();
    await page.getByRole("textbox", { name: "Usuário" }).fill("convidado");
    await pronto(page);
    await page.getByRole("button", { name: "Mudar Cloudflare na frente" }).click();
    await page.getByLabel("Só pela Cloudflare").check();
    await pronto(page);
  }),
  "t12-05-destinos": editor("O que o site mostra"),
  "t28-01-peso": estado(async (page, api) => {
    api.opcoes = cheias();
    Object.assign(api.opcoes.opcoes, { balanceamento: "peso", pesos: [3, 1] });
    await abrir(page, "O que o site mostra");
    await expect(page.getByLabel("Peso do destino 2")).toHaveValue("1");
  }),
  "t28-02-mesmo-servidor": estado(async (page, api) => {
    api.opcoes = cheias();
    api.opcoes.opcoes.balanceamento = "mesmo_servidor";
    await abrir(page, "O que o site mostra");
    await expect(page.getByLabel("Mesmo visitante, mesmo servidor")).toBeChecked();
    await page.getByText("Se o destino da pessoa para").scrollIntoViewIfNeeded();
  }),
  "t28-03-reserva": estado(async (page, api) => {
    api.opcoes = cheias();
    api.opcoes.opcoes.balanceamento = "reserva";
    await abrir(page);
    await expect(janela(page).getByText("Envia para http://192.0.2.21:3000 e deixa 1 destino de reserva.")).toBeVisible();
  }),
  "t12-06-pagina": estado(async (page) => {
    await abrir(page, "O que o site mostra");
    await page.getByLabel("Uma página fixa").check();
    await page.getByLabel("HTML da página").fill(HTML);
  }),
  "t12-07-so-regras": estado(async (page) => {
    await abrir(page, "O que o site mostra");
    await page.getByLabel("Só os caminhos com regra").check();
  }),
  "t12-08-regras": editor("Caminhos com outro destino"),
  "t12-09-cabecalhos": editor("Cabeçalhos para o destino"),
  "t12-10-senha": editor("Senha antes de abrir"),
  "t12-11-seguranca": editor("Segurança no navegador"),
  "t12-12-cloudflare": editor("Cloudflare na frente"),
  "t12-13-erro-no-campo": estado(async (page, api) => {
    api.opcoes = cheias();
    api.rotas["PUT /api/sites/1/opcoes"] = () => [422, { campo: "senha.valor", erro: "a senha tem o tamanho errado", acao: "Use de 12 a 72 letras." }];
    await abrir(page, "Senha antes de abrir");
    await page.getByRole("textbox", { name: "Senha" }).fill("curta");
    await pronto(page);
    await salvar(page);
    await expect(page.getByText("A senha tem o tamanho errado.")).toBeVisible();
  }),
  "t12-14-perde": estado(async (page) => {
    await abrir(page, "Cloudflare na frente");
    await page.getByLabel("Só pela Cloudflare").check();
    await pronto(page);
    await page.keyboard.press("Escape");
  }),
  "t12-15-gestor": estado(async (page, api) => {
    api.conta = conta(1, "Gê", { papel: "gestor" });
    api.sites = comTudo();
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
  }),
  "t12-16-sem-destino": estado(async (page, api) => {
    api.sites = [site(1, "hello.exemplo.com.br", { opcoes: ["pagina"], destino: { url: "", situacao: "nenhum" } })];
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
  }),
  "t12-17-acompanhar": estado(async (page, api) => {
    api.andamento = { ...andamentos.noAr, operacao: "mudar_opcoes", etapas: [{ nome: "destino", estado: "aviso", ms: 0, causa: { ...foraDoAr, erro: "o destino http://192.0.2.31:3000 não respondeu: conexão recusada" }, registro: null }, { nome: "publicacao", estado: "concluida", ms: 0, causa: null, registro: null }] };
    api.sites = comTudo();
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
    await page.getByRole("button", { name: "Ver etapas e DNS" }).click();
    await expect(page.getByText("As opções novas já valem.").first()).toBeVisible();
  }),
  "t12-18-certificado-sem-resposta": estado(async (page, api) => {
    api.zona = { ...api.zona, coberto: true, atendida: true, nao_renova: true, sem_resposta: true };
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
    await page.getByRole("button", { name: "Trocar certificado" }).click();
    await expect(janela(page).getByText("A Cloudflare não respondeu.")).toBeVisible();
  }),
  "t12-19-mudou-em-outra-janela": estado(async (page, api) => {
    api.rotas["PUT /api/sites/1/opcoes"] = () => [409, { mudou: true, erro: "as opções do site mudaram enquanto você as editava", acao: "Abra as opções de novo, confira e repita a mudança." }];
    await abrir(page, "Cloudflare na frente");
    await page.getByLabel("Pela Cloudflare e direto").check();
    await pronto(page);
    api.opcoes = { ...cheias(), versao: "b2" };
    await salvar(page);
    await expect(janela(page).getByText("Alguém salvou estas opções enquanto você editava.")).toBeVisible();
  }),
  "t12-20-adicionar": estado(async (page) => {
    await page.goto("/sites");
    await page.getByRole("button", { name: "Adicionar site" }).click();
  }),
  "t12-21-adicionar-protegido": estado(async (page, api) => {
    api.zona = { ...api.zona, atendida: true, zona: "exemplo.com.br", coberto: true };
    await proteger(page);
  }),
  "t12-22-proteger": estado(async (page) => {
    await proteger(page);
    await page.getByRole("button", { name: "Mudar a proteção" }).click();
  }),
  "t12-23-remover": estado(async (page, api) => {
    api.sites = comTudo();
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
    await page.getByRole("button", { name: "Remover site" }).click();
  }),
});
