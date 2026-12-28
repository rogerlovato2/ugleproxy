import type { Page } from "@playwright/test";
import { type Api, AUTOASSINADO, capturar, certificado, certificados, conta, daqui, enviado as proprio, expect, janela, COMANDO, LIDO, LINK, pem, PERMISSAO, RECUPERACAO, redes, SEGREDO, semRolagemLateral, semSegredo, SENHA, test, titulo, TRANCA, tresPessoas, umConvite, visita } from "./simulada";

const RECUSA = { erro: "a senha atual está errada", acao: "Confira e tente de novo." };
const FRASE = "outra frase, só da cópia";
const abrir = async (page: Page, tela: string, botao: string | RegExp) => {
  await page.goto(tela);
  await page.getByRole("button", { name: botao }).click();
  await expect(janela(page)).toBeVisible();
};

// Pedir api liga a simulação mesmo no teste que não a usa.
test.beforeEach(({ api }) => void api);

const TOKEN = "token-de-mentira-0123456789";
const CERT = pem("CERTIFICATE", "certificado de mentira");
const CHAVE = pem("PRIVATE KEY", "chave de mentira, bem comprida");
const SEM_TOKEN = [422, { erro: "nenhum token salvo atende o domínio deste endereço", acao: "Informe um token da Cloudflare.", campo: "token" }] as [number, unknown];
const adicionar = async (page: Page, caminho: RegExp) => {
  await abrir(page, "/certificados", "Adicionar certificado");
  await janela(page).getByRole("button", { name: caminho }).click();
};
const colar = async (page: Page, cert = CERT, chave = CHAVE) => {
  await page.getByRole("textbox", { name: "Certificado" }).fill(cert);
  await page.getByRole("textbox", { name: "Chave privada" }).fill(chave);
};
const conferir = (page: Page) => janela(page).getByRole("button", { name: "Conferir", exact: true }).click();

const CINCO = { id: 3, nome: "All Domains", zonas: ["exemplo.com.br", "exemplo.org", "exemplo.net", "outro.example", "ultimo.example"], criado: daqui(-20) };
/** A recusa que lista n certificados. */
const avisoDeConta = (n: number) => ({
  erro: "nenhuma outra conta salva provou que renova alguns certificados", acao: "Confira a lista e confirme para apagar mesmo assim.", detalhe: "", confirmar: `v${n}`,
  certificados: [{ nomes: ["wiki.exemplo.org"], fim: daqui(60), sites: [{ id: 1, endereco: "wiki.exemplo.org" }] }, { nomes: ["*.exemplo.com.br", "exemplo.com.br"], fim: null, sites: [] }].slice(0, n),
});
const SEM_CONTA = { erro: "nenhuma conta da Cloudflare guardada atende este domínio", acao: "Conecte uma para o painel emitir e renovar o certificado.", detalhe: "" };
const semConta = (api: Api) => {
  api.tokens = [];
  api.certificados = [certificado(4, "wiki.exemplo.org", 60, { estado: "sem_conta", token_id: 0, trocar_token: true, causa: SEM_CONTA })];
};

test.describe("certificados cadastrados à mão", () => {
  test("pedir um novo sem conta conectada pede o token ali mesmo e termina o pedido", async ({ page, api }) => {
    await adicionar(page, /Pedir um novo/);
    const pedir = janela(page).getByRole("button", { name: "Pedir certificado" });
    await pedir.click();
    await expect(janela(page).getByText("Digite o domínio.")).toBeVisible();
    await page.getByRole("textbox", { name: "Domínio" }).fill("wiki.exemplo.net");
    await expect(janela(page).getByText("Atende wiki.exemplo.net e os nomes")).toBeVisible();
    await janela(page).getByText("Todos os subdomínios").click();
    api.rotas["POST /api/certificados"] = () => SEM_TOKEN;
    await pedir.click();
    await expect(janela(page)).toHaveAccessibleName("Conecte a conta da Cloudflare");
    await page.getByLabel("Token da Cloudflare").fill(TOKEN);
    delete api.rotas["POST /api/certificados"];
    const contas = api.quantos("GET /api/tokens");
    await janela(page).getByRole("button", { name: "Conectar" }).click();
    // O pedido segue sozinho e a janela dele abre.
    await expect(janela(page)).toHaveAccessibleName("wiki.exemplo.net");
    await expect(janela(page).getByText("Emitindo. Pode levar alguns minutos.")).toBeVisible();
    expect(api.pedidos.filter((p) => p.rota === "POST /api/certificados").map((p) => p.corpo)).toEqual(Array(2).fill({ endereco: "wiki.exemplo.net", certificado: "todos" }));
    expect(api.quantos("GET /api/tokens")).toBeGreaterThan(contas);
    await semSegredo(page, TOKEN);
  });

  test("a recusa do endereço aparece no campo e a de um já coberto na janela", async ({ page, api }) => {
    await adicionar(page, /Pedir um novo/);
    await page.getByRole("textbox", { name: "Domínio" }).fill("não serve");
    api.rotas["POST /api/certificados"] = () => [422, { erro: "o endereço tem caracteres que não servem", acao: "Use letras, números e hífen.", campo: "endereco" }];
    await page.keyboard.press("Enter");
    await expect(page.getByRole("textbox", { name: "Domínio" })).toBeFocused();
    await expect(page.getByRole("textbox", { name: "Domínio" })).toHaveAttribute("aria-invalid", "true");
    await expect(janela(page).locator(".erro-campo")).toHaveText("O endereço tem caracteres que não servem. Use letras, números e hífen.");
    api.rotas["POST /api/certificados"] = () => [409, { erro: "o certificado de *.exemplo.org já atende esses nomes e vale até 01/03/2027", acao: "Não precisa de outro.", detalhe: "" }];
    await page.getByRole("textbox", { name: "Domínio" }).fill("wiki.exemplo.org");
    await expect(page.getByRole("textbox", { name: "Domínio" })).not.toHaveAttribute("aria-invalid", "true");
    await page.keyboard.press("Enter");
    await expect(janela(page).locator(".aviso.erro")).toContainText("já atende esses nomes");
  });

  test("pedir o que um site já tem só guarda e a tela diz isso", async ({ page, api }) => {
    await adicionar(page, /Pedir um novo/);
    await page.getByRole("textbox", { name: "Domínio" }).fill("wiki.exemplo.org");
    api.rotas["POST /api/certificados"] = () => [200, { id: 3, guardado: true }];
    const antes = api.quantos("GET /api/certificados");
    await page.keyboard.press("Enter");
    await expect(janela(page)).toHaveAccessibleName("Esse certificado já existe");
    await expect(janela(page).getByText("Agora ele fica guardado, mesmo que o site saia.")).toBeVisible();
    await janela(page).getByRole("button", { name: "Fechar" }).click();
    await expect(janela(page)).toHaveCount(0);
    await expect.poll(() => api.quantos("GET /api/certificados")).toBeGreaterThan(antes);
  });

  test("a conferência diz quando o painel vai avisar ou que já está perto do fim", async ({ page, api }) => {
    const data = (iso: string) => new Intl.DateTimeFormat("pt-BR", { dateStyle: "long", timeZone: "America/Sao_Paulo" }).format(new Date(iso));
    for (const [avisa_em, fim, frase] of [[daqui(330), daqui(360), `Ele avisa em ${data(daqui(330))}`], [daqui(-10), daqui(20), `Ele já está perto do fim: envie o próximo até ${data(daqui(20))}.`]] as const) {
      api.rotas["POST /api/certificados/enviado"] = () => [200, { ...LIDO, avisa_em, fim }];
      await adicionar(page, /Enviar o meu/);
      await colar(page);
      await conferir(page);
      await expect(janela(page).getByText(frase)).toBeVisible();
      await expect(janela(page).getByText("30 dias antes")).toHaveCount(0);
      await page.reload();
    }
  });

  test("um site no enviado pode ir para todos os subdomínios que renovam", async ({ page, api }) => {
    const usado = [{ id: 1, endereco: "hello.exemplo.com.br" }];
    api.certificados = [proprio(2, "*.exemplo.com.br", 200, { sites: usado }), proprio(7, "hello.exemplo.com.br", 200), certificado(8, "hello.exemplo.com.br", 50, { origem: "pedido", sites: usado })];
    api.zona = { ...api.zona, coberto: true, zona: "exemplo.com.br" };
    const trocar = async () => {
      await abrir(page, "/sites", "Editar hello.exemplo.com.br");
      await page.getByRole("button", { name: "Trocar certificado" }).click();
    };
    await trocar();
    await expect(janela(page).locator(".opcao small")).toHaveText([/^Já existe e nenhum site usa\. Vale até .* e não renova sozinho\.$/, /^Já existe, usado por 1 site\. Vale até /, /^Emite um novo\. Atende exemplo\.com\.br/]);
    await janela(page).getByText("Todos os subdomínios").click();
    await janela(page).getByRole("button", { name: "Trocar certificado" }).click();
    await expect.poll(() => api.pedidos.find((p) => p.rota === "PUT /api/sites/1/certificado")?.corpo).toEqual({ certificado: "todos" });
    // Com um que renova e atende o endereço, não há outro para emitir.
    api.certificados.push(certificado(9, "*.exemplo.com.br", 50));
    await trocar();
    await expect(janela(page).getByRole("radio")).toHaveCount(3);
    await expect(janela(page).getByText("Emite um novo.")).toHaveCount(0);
  });

  test("enviar mostra o que foi achado, só salva depois e tira a chave da tela", async ({ page, api }) => {
    await adicionar(page, /Enviar o meu/);
    await conferir(page);
    await expect(janela(page).locator(".erro-campo")).toHaveText(["Escolha o arquivo ou cole o certificado.", "Escolha o arquivo ou cole a chave."]);
    for (const [nome, texto] of [["certificado", CERT], ["chave privada", CHAVE]] as const) {
      const escolha = page.waitForEvent("filechooser");
      await janela(page).getByRole("button", { name: `Escolher arquivo de ${nome}` }).click();
      await (await escolha).setFiles({ name: "arquivo.pem", mimeType: "application/x-pem-file", buffer: Buffer.from(texto) });
      await expect(page.getByRole("textbox", { name: nome, exact: false })).toHaveValue(texto);
    }
    await conferir(page);
    await expect(janela(page)).toHaveAccessibleName("Salvar este certificado?");
    for (const texto of [...LIDO.nomes, LIDO.emissor]) await expect(janela(page).getByText(texto, { exact: true })).toBeVisible();
    await expect(janela(page).getByText("O painel não renova este certificado.")).toBeVisible();
    await semSegredo(page, CHAVE);
    expect(api.pedidos.filter((p) => p.corpo?.salvar)).toEqual([]);
    await janela(page).getByRole("button", { name: "Salvar", exact: true }).dblclick();
    await expect(janela(page)).toHaveAccessibleName("*.meu.exemplo.net");
    const enviados = api.pedidos.filter((p) => p.rota === "POST /api/certificados/enviado").map((p) => p.corpo);
    expect(enviados).toEqual([false, true].map((salvar) => ({ certificado: CERT, chave: CHAVE, trocar: 0, salvar, confirmar: false })));
    await semSegredo(page, CHAVE, btoa("chave de mentira, bem comprida"));
  });

  test("cada recusa fica no campo dela e some quando ele muda", async ({ page, api }) => {
    await adicionar(page, /Enviar o meu/);
    await colar(page);
    const chave = page.getByRole("textbox", { name: "Chave privada" });
    api.rotas["POST /api/certificados/enviado"] = () => [422, { erro: "a chave está protegida por senha", acao: "No seu computador, rode openssl pkey -in chave.pem -out chave-sem-senha.pem, envie o arquivo novo e depois apague-o.", campo: "chave" }];
    await conferir(page);
    await expect(chave).toBeFocused();
    await expect(chave).toHaveAttribute("aria-invalid", "true");
    await expect(janela(page).locator(".erro-campo").nth(1)).toContainText("openssl pkey");
    await expect(janela(page).locator(".aviso.erro")).toHaveCount(0);
    await chave.fill(CHAVE + "x");
    await expect(janela(page).locator(".erro-campo").nth(1)).toBeEmpty();
    api.rotas["POST /api/certificados/enviado"] = () => [422, { erro: "este certificado já venceu", acao: "Envie um que ainda valha.", campo: "certificado" }];
    await conferir(page);
    await expect(page.getByRole("textbox", { name: "Certificado" })).toBeFocused();
    await expect(janela(page).locator(".erro-campo").first()).toContainText("já venceu");
    const escolha = page.waitForEvent("filechooser");
    await janela(page).getByRole("button", { name: "Escolher arquivo de certificado" }).click();
    await (await escolha).setFiles({ name: "grande.pem", mimeType: "text/plain", buffer: Buffer.alloc(70_000, "a") });
    await expect(janela(page).locator(".erro-campo").first()).toContainText("grande demais");
  });

  test("autoassinado só salva com a confirmação e a falha ao salvar pede a chave de novo", async ({ page, api }) => {
    await adicionar(page, /Enviar o meu/);
    await colar(page);
    api.rotas["POST /api/certificados/enviado"] = (c) => c.salvar ? [500, { erro: "o certificado não foi gravado", acao: "Confira o espaço em disco do servidor e tente de novo." }] : [200, { ...LIDO, aviso: AUTOASSINADO }];
    await conferir(page);
    await expect(janela(page).getByText("ele é autoassinado")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(janela(page)).toHaveAccessibleName("Fechar mesmo assim?");
    await page.keyboard.press("Escape");
    await janela(page).getByRole("button", { name: "Salvar mesmo assim" }).click();
    await expect(janela(page).getByText("O certificado não foi gravado.")).toBeVisible();
    expect(api.pedidos.at(-1)!.corpo).toMatchObject({ salvar: true, confirmar: true });
    await expect(page.getByRole("textbox", { name: "Certificado" })).toHaveValue(CERT);
    await expect(page.getByRole("textbox", { name: "Chave privada" })).toHaveValue("");
    await expect(janela(page).getByText("coloque a chave de novo")).toBeVisible();
    await semSegredo(page, CHAVE);
  });

  test("o enviado não oferece renovar: troca por outro e sai quando nenhum site usa", async ({ page, api }) => {
    const sites = [{ id: 1, endereco: "app.meu.exemplo.net" }, { id: 2, endereco: "api.meu.exemplo.net" }];
    api.certificados = [proprio(41, "*.meu.exemplo.net", 12, { sites }), certificado(4, "wiki.exemplo.org", 60), certificado(5, "pedido.exemplo.org", 60, { origem: "pedido", sites: [] })];
    await abrir(page, "/certificados", /meu\.exemplo\.net.*Envie um novo/);
    await expect(janela(page).getByRole("button", { name: "Renovar agora" })).toHaveCount(0);
    await expect(janela(page).getByRole("button", { name: "Remover" })).toHaveCount(0);
    await janela(page).getByRole("button", { name: "Enviar um novo" }).click();
    await expect(janela(page).getByText("Ele passa a valer nos 2 sites que usam o atual, sem tirar nenhum do ar.")).toBeVisible();
    await colar(page);
    api.rotas["POST /api/certificados/enviado"] = () => [422, { erro: "o certificado novo não atende api.meu.exemplo.net, que usa o atual", acao: "Envie um que atenda.", campo: "certificado" }];
    await conferir(page);
    await expect(janela(page).locator(".erro-campo").first()).toContainText("api.meu.exemplo.net");
    delete api.rotas["POST /api/certificados/enviado"];
    await conferir(page);
    await janela(page).getByRole("button", { name: "Trocar", exact: true }).click();
    await expect(janela(page).getByText("Envie um novo até")).toBeVisible();
    expect(api.pedidos.filter((p) => p.corpo?.salvar).map((p) => p.corpo.trocar)).toEqual([41]);
    // Agora sem site: dá para remover, com confirmação.
    await janela(page).getByRole("button", { name: "Remover" }).click();
    await expect(janela(page)).toHaveAccessibleName("Remover *.meu.exemplo.net?");
    expect(api.quantos("DELETE /api/certificados/41")).toBe(0);
    api.rotas["DELETE /api/certificados/41"] = () => [409, { erro: "um site usa este certificado", acao: "Troque o certificado do site antes de remover." }];
    await janela(page).getByRole("button", { name: "Remover" }).click();
    await expect(janela(page).getByText("Um site usa este certificado.", { exact: true })).toBeVisible();
    delete api.rotas["DELETE /api/certificados/41"];
    await janela(page).getByRole("button", { name: "Remover" }).click();
    await expect(janela(page)).toHaveCount(0);
    await expect(page.locator(".certificado")).toHaveCount(2);
    // O pedido sem site renova e sai. O de um site só renova.
    await page.getByRole("button", { name: /pedido\.exemplo/ }).click();
    await expect(janela(page).getByRole("button")).toHaveText(["Fechar", "Remover", "Renovar agora"]);
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: /wiki/ }).click();
    await expect(janela(page).getByRole("button")).toHaveText(["Fechar", "Renovar agora"]);
  });

  test("conectar conta pede um nome livre e o token e atualiza a lista", async ({ page, api }) => {
    api.tokens = [];
    await abrir(page, "/certificados", "Conectar conta");
    const conectar = janela(page).getByRole("button", { name: "Conectar", exact: true });
    const [nome, token] = [page.getByRole("textbox", { name: "Nome" }), page.getByLabel("Token da Cloudflare")];
    await expect(page.getByLabel("Domínio")).toHaveCount(0);
    await conectar.click();
    await expect(janela(page).getByText("Cole o token para continuar.")).toBeVisible();
    await expect(janela(page).getByText("Todas as zonas")).toBeVisible();
    await expect(token).toHaveAttribute("type", "password");
    for (const marca of ["data-1p-ignore", "data-lpignore", "data-bwignore"]) await expect(token).toHaveAttribute(marca, "true");
    await nome.fill("x");
    await token.fill(TOKEN);
    api.rotas["POST /api/tokens"] = () => [422, { erro: "esse nome não serve para a conta", acao: "Use até 60 caracteres.", campo: "nome" }];
    await conectar.click();
    await expect(janela(page).locator(".erro-campo").first()).toContainText("não serve para a conta");
    await expect(nome).toBeFocused();
    api.rotas["POST /api/tokens"] = () => {
      api.tokens = [{ ...CINCO, nome: "<i>All Domains</i>" }];
      return [200, api.tokens[0]];
    };
    await nome.fill("<i>All Domains</i>");
    await token.fill(TOKEN);
    await conectar.click();
    await expect(janela(page)).toHaveAccessibleName("Conta conectada");
    await expect(janela(page)).toContainText("<i>All Domains</i> atende 5 domínios.");
    await expect(janela(page)).toContainText("testou a edição do DNS só em exemplo.com.br");
    expect(api.pedidos.findLast((p) => p.rota === "POST /api/tokens")!.corpo).toEqual({ nome: "<i>All Domains</i>", token: TOKEN });
    await semSegredo(page, TOKEN);
    await janela(page).getByRole("button", { name: "Fechar" }).click();
    const contas = page.getByRole("region", { name: "Contas da Cloudflare" });
    await expect(contas).toContainText("5 domínios: exemplo.com.br, exemplo.org, exemplo.net e mais 2");
    await expect(contas.getByText("ultimo.example")).toBeHidden();
    await contas.locator("summary").focus();
    await page.keyboard.press("Enter");
    await expect(contas.getByText("ultimo.example")).toBeVisible();

    await contas.getByRole("button", { name: "Trocar token de <i>All Domains</i>" }).click();
    await expect(nome).toHaveValue("<i>All Domains</i>");
    await nome.fill("");
    await token.fill(TOKEN);
    await janela(page).getByRole("button", { name: "Trocar token" }).click();
    await expect(janela(page)).toHaveAccessibleName("Token trocado");
    expect(api.pedidos.findLast((p) => p.rota === "PUT /api/tokens/3")!.corpo).toEqual({ nome: "", token: TOKEN });
  });

  test("apagar diz o que está esperando", async ({ page, api }) => {
    const soltar = api.segurar("DELETE /api/tokens/3", [200, { id: 3 }]);
    await abrir(page, "/certificados", /^Apagar conta/);
    await expect(janela(page).getByRole("status")).toHaveText("");
    await janela(page).getByRole("button", { name: "Apagar" }).click();
    await expect(janela(page).getByRole("status")).toContainText("Pode levar 1 minuto");
    soltar();
    await expect(janela(page)).toHaveCount(0);
  });

  test("a recusa do token aparece na tela com o guia aberto", async ({ page, api }) => {
    await page.setViewportSize({ width: page.viewportSize()!.width, height: 640 });
    api.rotas["POST /api/tokens"] = () => [422, { erro: "a Cloudflare não deixou este token ler os domínios", acao: "Na Cloudflare, dê a ele a permissão." }];
    await abrir(page, "/certificados", "Conectar conta");
    await expect(janela(page).locator(".guia")).toHaveAttribute("open");
    await page.getByLabel("Token da Cloudflare").fill(TOKEN);
    await page.keyboard.press("Enter");
    await expect(janela(page).getByRole("alert").getByText("não deixou este token")).toBeInViewport({ ratio: 1 });
    await expect(page.getByLabel("Token da Cloudflare")).toBeFocused();
  });

  test("renomear conta não pede o token", async ({ page, api }) => {
    api.tokens = [CINCO];
    await abrir(page, "/certificados", "Renomear conta All Domains");
    await expect(page.getByLabel("Token da Cloudflare")).toHaveCount(0);
    const nome = page.getByRole("textbox", { name: "Nome" });
    await expect(nome).toHaveValue("All Domains");
    api.rotas["PUT /api/tokens/3"] = () => [422, { erro: "esse nome não serve para a conta", acao: "Use até 60 caracteres.", campo: "nome" }];
    await nome.fill("ruim");
    await page.keyboard.press("Enter");
    await expect(janela(page).locator(".erro-campo")).toContainText("não serve para a conta");
    await expect(nome).toBeFocused();
    api.rotas["PUT /api/tokens/3"] = () => {
      api.tokens = [{ ...CINCO, nome: "Casa" }];
      return [200, api.tokens[0]];
    };
    await nome.fill(" Casa ");
    await janela(page).getByRole("button", { name: "Salvar" }).click();
    await expect(janela(page)).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Renomear conta Casa" })).toBeFocused();
    expect(api.pedidos.findLast((p) => p.rota === "PUT /api/tokens/3")!.corpo).toEqual({ nome: "Casa" });
  });

  test("a chave privada fica fora dos cofres de senhas", async ({ page }) => {
    await adicionar(page, /Enviar o meu/);
    for (const marca of ["data-1p-ignore", "data-lpignore", "data-bwignore"]) await expect(page.getByLabel("Chave privada", { exact: true })).toHaveAttribute(marca, "true");
  });

  test("site com certificado sem conta oferece conectar", async ({ page, api }) => {
    api.sites = [{ ...api.sites[0]!, token_id: 0, trocar_token: true, certificado: { inicio: daqui(-30), fim: daqui(60), causa: SEM_CONTA } }];
    await page.goto("/sites");
    await page.getByRole("button", { name: "Conectar conta" }).click();
    await expect(janela(page)).toHaveAccessibleName("Conectar conta da Cloudflare");
  });

  test("apagar conta sem certificado pergunta uma vez e tira da lista", async ({ page, api }) => {
    api.tokens = [CINCO, { id: 8, nome: "", zonas: ["antiga.example"], criado: daqui(-1) }];
    await abrir(page, "/certificados", "Apagar conta All Domains");
    await expect(janela(page)).toHaveAccessibleName("Apagar All Domains?");
    await expect(janela(page)).toContainText("Isso não apaga o token na Cloudflare");
    await expect(janela(page).getByRole("link", { name: /página de tokens/ })).toHaveAttribute("href", "https://dash.cloudflare.com/profile/api-tokens");
    await page.keyboard.press("Escape");
    expect(api.quantos("DELETE /api/tokens/3")).toBe(0);
    await page.getByRole("button", { name: "Apagar conta All Domains" }).click();
    await janela(page).getByRole("button", { name: "Apagar", exact: true }).click();
    await expect(janela(page)).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Apagar conta All Domains" })).toHaveCount(0);
    await expect(page.getByRole("heading", { name: "Contas da Cloudflare" })).toBeFocused();
    expect(api.quantos("DELETE /api/tokens/3")).toBe(1);
    // Outra pessoa apagou antes: o resultado é o mesmo.
    api.rotas["DELETE /api/tokens/8"] = () => {
      api.tokens = [];
      return [404, { erro: "isso não existe mais", acao: "Atualize a página." }];
    };
    await page.getByRole("button", { name: "Apagar conta antiga.example" }).click();
    await janela(page).getByRole("button", { name: "Apagar", exact: true }).click();
    await expect(page.getByText("Nenhuma conta ainda.")).toBeVisible();
  });

  test("apagar a conta de certificados em uso avisa quais e pergunta de novo", async ({ page, api }) => {
    let vez = 0;
    const caminhos: string[] = [];
    page.on("request", (r) => { if (r.method() === "DELETE") caminhos.push(new URL(r.url()).search); });
    api.rotas["DELETE /api/tokens/3"] = () => [428, avisoDeConta(++vez)];
    await abrir(page, "/certificados", /Apagar conta/);
    await janela(page).getByRole("button", { name: "Apagar", exact: true }).click();
    await expect(janela(page)).toHaveAccessibleName(/mesmo assim\?$/);
    await expect(janela(page).getByRole("heading")).toBeFocused();
    await expect(janela(page)).toContainText("Este certificado pode parar de renovar.");
    await expect(janela(page)).toContainText("Os sites continuam no ar até o certificado de cada um vencer.");
    await expect(janela(page)).toContainText("Usado por wiki.exemplo.org");
    // Mudou desde o aviso: a lista nova aparece antes de apagar.
    await janela(page).getByRole("button", { name: "Apagar mesmo assim" }).click();
    await expect(janela(page)).toContainText("Estes 2 certificados podem parar de renovar.");
    await expect(janela(page)).toContainText("ainda não foi emitido");
    delete api.rotas["DELETE /api/tokens/3"];
    await janela(page).getByRole("button", { name: "Apagar mesmo assim" }).click();
    await expect(page.getByText("Nenhuma conta ainda.")).toBeVisible();
    expect(caminhos).toEqual(["", "?confirmar=v1", "?confirmar=v2"]);
  });

  test("certificado sem conta continua na lista e volta com outro token", async ({ page, api }) => {
    semConta(api);
    await abrir(page, "/certificados", /wiki/);
    await expect(janela(page)).toContainText("Nenhuma conta da Cloudflare guardada atende este domínio.");
    await expect(janela(page)).toContainText("Os sites continuam no ar até o prazo acabar.");
    await janela(page).getByRole("button", { name: "Conectar conta" }).click();
    await page.getByLabel("Token da Cloudflare").fill(TOKEN);
    await janela(page).getByRole("button", { name: "Conectar", exact: true }).click();
    await expect(janela(page)).toHaveAccessibleName("Conta conectada");
    expect(api.pedidos.findLast((p) => p.rota === "POST /api/tokens")!.corpo).toEqual({ token: TOKEN, endereco: "wiki.exemplo.org" });
  });

  test("sem nenhum certificado, os dois caminhos estão na tela", async ({ page, api }) => {
    Object.assign(api, { certificados: [], tokens: [] });
    await page.goto("/certificados");
    await expect(page.getByText("Adicionar um site")).toHaveCount(0);
    for (const [botao, nome] of [["Pedir um novo", "Pedir um certificado"], ["Enviar o meu", "Enviar um certificado"]] as const) {
      await page.getByRole("button", { name: botao }).click();
      await expect(janela(page)).toHaveAccessibleName(nome);
      await page.keyboard.press("Escape");
    }
  });
});

test.describe("certificados", () => {
  test("renovar um em dia confirma antes, gira e só então troca o número", async ({ page, api }) => {
    api.certificados = [certificado(4, "wiki.exemplo.org", 60), certificado(5, "loja.exemplo.net", 70)];
    await abrir(page, "/certificados", /wiki/);
    await janela(page).getByRole("button", { name: "Renovar agora" }).click();
    await expect(janela(page)).toHaveAccessibleName("Renovar antes da hora?");
    expect(api.quantos("POST /api/certificados/4/renovar")).toBe(0);
    api.rotas["POST /api/certificados/4/renovar"] = () => {
      api.certificados = [certificado(4, "wiki.exemplo.org", 60, { estado: "renovando" }), certificado(5, "loja.exemplo.net", 70)];
      return [202, { id: 4 }];
    };
    await janela(page).getByRole("button", { name: "Renovar agora" }).dblclick();
    await expect(janela(page).getByText("Renovando. Pode levar alguns minutos.")).toBeVisible();
    await expect(janela(page).getByRole("button", { name: "Renovar agora" })).toHaveCount(0);
    expect(api.quantos("POST /api/certificados/4/renovar")).toBe(1);
    api.certificados = [certificado(5, "loja.exemplo.net", 70), certificado(4, "wiki.exemplo.org", 90)];
    await expect(janela(page).locator(".ampulheta.vira")).toHaveCount(1);
    await expect(janela(page).getByText("60 dias")).toBeVisible();
    await expect(janela(page).getByText("90 dias")).toBeVisible();
    await expect(page.locator(".vira")).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(page.locator(".certificado b").first()).toHaveText("loja.exemplo.net");
  });

  test("com movimento reduzido nada gira nem cai", async ({ page, api }) => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    api.certificados = [certificado(4, "wiki.exemplo.org", 2, { estado: "renovando" })];
    await page.goto("/certificados");
    await expect(page.getByText("2 dias")).toBeVisible();
    await expect(page.locator(".fio")).toHaveCSS("animation-name", "none");
    await page.evaluate(() => new MutationObserver(() => { if (document.querySelector(".vira")) (window as any).girou = true; }).observe(document.body, { subtree: true, attributes: true }));
    api.certificados = [certificado(4, "wiki.exemplo.org", 90)];
    await expect(page.getByText("90 dias")).toBeVisible();
    expect(await page.evaluate(() => (window as any).girou)).toBeUndefined();
  });

  test("o que falhou também confirma, mostra a recusa e troca o token", async ({ page, api }) => {
    await abrir(page, "/certificados", /Não renovou/);
    await expect(janela(page).getByText("Falta permissão no token.")).toBeVisible();
    await expect(janela(page).getByText("Os sites continuam no ar até o prazo acabar.")).toBeVisible();
    api.rotas["POST /api/certificados/2/renovar"] = () => [409, { erro: "a renovação já está em andamento", acao: "Espere terminar." }];
    await janela(page).getByRole("button", { name: "Renovar agora" }).click();
    await expect(janela(page)).toHaveAccessibleName("Tentar renovar agora?");
    await expect(janela(page).getByText("gasta uma das tentativas")).toBeVisible();
    expect(api.quantos("POST /api/certificados/2/renovar")).toBe(0);
    await janela(page).getByRole("button", { name: "Renovar agora" }).click();
    await expect(janela(page).getByText("A renovação já está em andamento.")).toBeVisible();
    await page.keyboard.press("Escape");
    await janela(page).getByRole("button", { name: "Trocar token" }).click();
    await page.getByLabel("Token da Cloudflare").fill("token-de-mentira-0123456789");
    await page.keyboard.press("Escape");
    await expect(janela(page)).toHaveAccessibleName("Fechar mesmo assim?");
    await page.getByRole("button", { name: "Fechar e perder" }).click();
    await semSegredo(page, "token-de-mentira-0123456789");
    expect(api.quantos("PUT /api/tokens/3")).toBe(0);
  });

  test("vencido renova direto", async ({ page, api }) => {
    api.certificados = [certificado(4, "wiki.exemplo.org", -2, { estado: "falhou", causa: PERMISSAO })];
    await abrir(page, "/certificados", /wiki/);
    api.rotas["POST /api/certificados/4/renovar"] = () => [202, { id: 4 }];
    await janela(page).getByRole("button", { name: "Renovar agora" }).click();
    await expect.poll(() => api.quantos("POST /api/certificados/4/renovar")).toBe(1);
  });

  test("a escolha do certificado não muda quando a lista é relida", async ({ page, api }) => {
    await page.clock.install();
    const [dele, um, outro] = [certificado(2, "hello.exemplo.com.br", 60), certificado(9, "*.exemplo.com.br", 40), certificado(10, "*.exemplo.com.br", 30)];
    api.certificados = [dele, um];
    // Sem saber o domínio, a janela não oferece todos os subdomínios.
    await abrir(page, "/sites", "Editar hello.exemplo.com.br");
    await page.getByRole("button", { name: "Trocar certificado" }).click();
    await expect(janela(page).getByRole("radio")).toBeChecked();
    api.certificados = [outro, dele, um];
    await page.clock.runFor(61_000);
    await expect(janela(page).getByRole("radio")).toHaveCount(2);
    await expect(janela(page).getByRole("radio").nth(1)).toBeChecked();
    api.rotas["PUT /api/sites/1/certificado"] = () => [202, { id: 1 }];
    await janela(page).getByRole("button", { name: "Trocar certificado" }).click();
    await expect.poll(() => api.pedidos.find((p) => p.rota === "PUT /api/sites/1/certificado")?.corpo).toEqual({ certificado_id: 9 });
  });

  test("a escolha que sumiu da lista volta para uma que existe", async ({ page, api }) => {
    await page.clock.install();
    const [dele, um, outro] = [certificado(2, "hello.exemplo.com.br", 60), certificado(9, "*.exemplo.com.br", 40), certificado(10, "*.exemplo.com.br", 30)];
    api.certificados = [dele, um];
    await abrir(page, "/sites", "Editar hello.exemplo.com.br");
    await page.getByRole("button", { name: "Trocar certificado" }).click();
    await expect(janela(page).getByRole("radio")).toBeChecked();
    api.certificados = [dele, outro];
    const antes = api.quantos("GET /api/certificados");
    await page.clock.runFor(61_000);
    await expect.poll(() => api.quantos("GET /api/certificados")).toBeGreaterThan(antes);
    await expect(janela(page).getByRole("radio")).toBeChecked();
    api.rotas["PUT /api/sites/1/certificado"] = () => [202, { id: 1 }];
    await janela(page).getByRole("button", { name: "Trocar certificado" }).click();
    await expect.poll(() => api.pedidos.find((p) => p.rota === "PUT /api/sites/1/certificado")?.corpo).toEqual({ certificado_id: 10 });
  });

  test("todos os subdomínios só com o domínio conhecido", async ({ page, api }) => {
    api.certificados = [certificado(2, "hello.exemplo.com.br", 60)];
    for (const conhecido of [false, true]) {
      if (conhecido) api.zona = { ...api.zona, coberto: true, zona: "exemplo.com.br" };
      await abrir(page, "/sites", "Editar hello.exemplo.com.br");
      await page.getByRole("button", { name: "Trocar certificado" }).click();
      if (conhecido) await expect(janela(page).getByText("Atende exemplo.com.br e os nomes")).toBeVisible();
      else await expect(janela(page).getByText("Nenhum outro certificado atende este endereço agora.")).toBeVisible();
      await expect(janela(page).getByRole("radio")).toHaveCount(conhecido ? 1 : 0);
    }
  });

  for (const quantos of [1, 3, 12]) {
    test(`${quantos} na grade têm o mesmo tamanho`, async ({ page, api }, info) => {
      api.certificados = certificados(quantos);
      await page.goto("/certificados");
      await expect(page.locator(".certificado")).toHaveCount(quantos);
      const caixas = await page.locator(".certificado").evaluateAll((es) => es.map((e) => { const r = e.getBoundingClientRect(); return { x: Math.round(r.x), w: Math.round(r.width), h: Math.round(r.height) }; }));
      expect(new Set(caixas.map((c) => `${c.w}x${c.h}`)).size).toBe(1);
      expect(new Set(caixas.map((c) => c.x)).size).toBe(info.project.name.startsWith("celular") ? 1 : Math.min(quantos, 4));
      await semRolagemLateral(page);
    });
  }
});

test.describe("usuários", () => {
  test("convidar mostra o link uma vez, copia e não deixa rastro", async ({ page, api }) => {
    await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
    await abrir(page, "/usuarios", "Convidar pessoa");
    await page.getByRole("button", { name: "Criar link" }).click();
    await expect(page.getByLabel("Nome")).toBeFocused();
    await expect(page.getByText("Digite o nome da pessoa.")).toBeVisible();
    await page.getByLabel("Nome").fill("Edu Exemplo");
    await page.getByLabel("Papel", { exact: true }).selectOption("leitura");
    await page.getByLabel("hello.exemplo.com.br").check();
    await page.getByRole("button", { name: "Criar link" }).dblclick();
    await expect(janela(page)).toHaveAccessibleName("Link para Edu Exemplo");
    const enviados = api.pedidos.filter((p) => p.rota === "POST /api/convites");
    expect(enviados.map((p) => p.corpo)).toEqual([{ nome: "Edu Exemplo", papel: "leitura", sites: [1] }]);
    await expect(janela(page).getByText(/^Vale até/)).toBeVisible();
    await page.getByRole("button", { name: "Copiar link" }).click();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(LINK);
    // O Esc pergunta: o link não aparece de novo.
    await page.keyboard.press("Escape");
    await expect(page.getByText("O link não aparece de novo. Se você")).toBeVisible();
    await page.getByRole("button", { name: "Voltar" }).click();
    await expect(janela(page).getByText(/^https:/)).toBeVisible();
    await page.getByRole("button", { name: "Já copiei" }).click();
    await expect(janela(page)).toHaveCount(0);
    await semSegredo(page, LINK, LINK.split("=")[1]!);
  });

  test("administrador não escolhe sites e todos marca os de hoje", async ({ page, api }) => {
    await abrir(page, "/usuarios", "Convidar pessoa");
    await page.getByLabel("Nome").fill("Edu");
    await page.getByLabel("Todos os de hoje").check();
    for (const c of await janela(page).getByRole("checkbox").all()) await expect(c).toBeChecked();
    await page.getByLabel("Papel", { exact: true }).selectOption("administrador");
    await expect(janela(page).getByRole("checkbox")).toHaveCount(0);
    await page.getByRole("button", { name: "Criar link" }).click();
    await expect(janela(page)).toHaveAccessibleName("Link para Edu");
    expect(api.pedidos.find((p) => p.rota === "POST /api/convites")!.corpo).toEqual({ nome: "Edu", papel: "administrador", sites: [] });
  });

  test("mudar o papel avisa que a pessoa sai e envia tudo", async ({ page, api }) => {
    await abrir(page, "/usuarios", "Editar Bia Exemplo");
    await page.getByLabel("Papel", { exact: true }).selectOption("leitura");
    await expect(page.getByText("Ao salvar, a pessoa sai do painel")).toBeVisible();
    await page.getByRole("button", { name: "Salvar" }).click();
    await expect(janela(page)).toHaveCount(0);
    expect(api.pedidos.find((p) => p.rota === "PUT /api/usuarios/2")!.corpo).toEqual({ papel: "leitura", ativo: true, sites: [2, 3] });
  });

  test("desativar, reativar, redefinir e remover dizem a consequência", async ({ page, api }) => {
    const abrirAcao = async (nome: string, acao: string) => {
      await page.getByRole("button", { name: `Editar ${nome}` }).click();
      await page.getByRole("button", { name: acao, exact: true }).click();
    };
    await page.goto("/usuarios");
    await abrirAcao("Bia Exemplo", "Desativar");
    await expect(page.getByText("A pessoa sai do painel agora e não consegue entrar até ser reativada.")).toBeVisible();
    await page.getByRole("button", { name: "Desativar" }).click();
    await expect(page.getByRole("listitem").filter({ hasText: "Bia Exemplo" }).getByText("Desativada")).toBeVisible();
    expect(api.pedidos.find((p) => p.rota === "PUT /api/usuarios/2")!.corpo).toEqual({ papel: "gestor", ativo: false, sites: [2, 3] });
    await abrirAcao("Davi Exemplo", "Reativar");
    await expect(page.getByText("volta a entrar com a mesma senha")).toBeVisible();
    await page.getByRole("button", { name: "Reativar" }).click();
    await expect(janela(page)).toHaveCount(0);
    await abrirAcao("Davi Exemplo", "Redefinir acesso");
    await expect(page.getByText("só volta por um link novo")).toBeVisible();
    await page.getByRole("button", { name: "Redefinir acesso" }).click();
    await expect(janela(page)).toHaveAccessibleName("Link para Davi Exemplo");
    await page.getByRole("button", { name: "Já copiei" }).click();
    await abrirAcao("Davi Exemplo", "Remover pessoa");
    await expect(page.getByText("Não dá para desfazer")).toBeVisible();
    await page.getByRole("button", { name: "Remover pessoa" }).click();
    await expect(page.getByText("Davi Exemplo", { exact: true })).toHaveCount(0);
  });

  test("a única pessoa administradora ativa não muda e a tela diz por quê", async ({ page }) => {
    await abrir(page, "/usuarios", "Editar Ana Exemplo");
    await expect(page.getByText("É a única pessoa administradora ativa.")).toBeVisible();
    await expect(page.getByLabel("Papel", { exact: true })).toBeDisabled();
    await expect(janela(page).getByRole("button", { name: /Salvar|Desativar|Remover|Redefinir/ })).toHaveCount(0);
  });

  test("administrador que sai ou é rebaixado leva os convites dele, com texto próprio para si mesmo", async ({ page, api }) => {
    api.usuarios.push(conta(4, "Edu Exemplo", { papel: "administrador" }));
    await abrir(page, "/usuarios", "Editar Edu Exemplo");
    await page.getByLabel("Papel", { exact: true }).selectOption("gestor");
    await expect(page.getByText("Os convites pendentes que a pessoa fez são cancelados.")).toBeVisible();
    await page.getByRole("button", { name: "Remover pessoa" }).click();
    await expect(page.getByText("Os convites pendentes que a pessoa fez são cancelados.")).toBeVisible();
    await abrir(page, "/usuarios", "Editar Ana Exemplo");
    await page.getByRole("button", { name: "Desativar" }).click();
    await expect(page.getByText("Você sai do painel agora e só outro administrador pode reativar seu acesso.")).toBeVisible();
  });

  test("renovar e cancelar um convite pendente", async ({ page, api }) => {
    await abrir(page, "/usuarios", "Editar Caio Exemplo");
    await page.getByRole("button", { name: "Renovar convite" }).click();
    await expect(janela(page)).toHaveAccessibleName("Link para Caio Exemplo");
    await page.getByRole("button", { name: "Já copiei" }).click();
    await page.getByRole("button", { name: "Editar Caio Exemplo" }).click();
    await page.getByRole("button", { name: "Cancelar convite" }).click();
    await expect(page.getByText("O link para de funcionar agora.")).toBeVisible();
    await page.getByRole("button", { name: "Cancelar convite" }).click();
    await expect(janela(page)).toHaveCount(0);
    expect(api.quantos("DELETE /api/convites/5")).toBe(1);
    await expect(page.getByRole("button", { name: "Editar Caio Exemplo" })).toHaveCount(0);
  });

  test("o registro busca as mais antigas e tenta de novo na falha", async ({ page, api }) => {
    const base = api.mudancas[4]!;
    api.mudancas = Array.from({ length: 70 }, (_, i) => ({ ...base, id: 100 - i, alvo: `app${100 - i}.exemplo.com.br` }));
    await page.goto("/usuarios");
    const linhas = page.getByRole("region", { name: "Quem mudou o quê" }).getByRole("listitem");
    await expect(linhas).toHaveCount(50);
    api.rotas["GET /api/registro"] = () => [500, { erro: "algo deu errado", acao: "Tente de novo." }];
    await page.getByRole("button", { name: "Ver mais antigas" }).click();
    await expect(page.getByText("Algo deu errado.")).toBeVisible();
    await expect(linhas).toHaveCount(50);
    delete api.rotas["GET /api/registro"];
    await page.getByRole("button", { name: "Ver mais antigas" }).click();
    await expect(linhas).toHaveCount(70);
    await expect(page.getByRole("button", { name: "Ver mais antigas" })).toHaveCount(0);
  });

  test("nome hostil aparece como texto", async ({ page, api }) => {
    const ruim = `<img src=x onerror=alert(1)>${"x".repeat(70)}`;
    api.usuarios[1]!.nome = ruim;
    api.mudancas[0]!.autor = ruim;
    api.mudancas[0]!.alvo = ruim;
    await page.goto("/usuarios");
    await expect(page.locator(".linha").filter({ hasText: "<img src=x" })).toBeVisible();
    await expect(page.locator("main img")).toHaveCount(0);
    await semRolagemLateral(page);
    await page.locator(".linha").nth(1).getByRole("button").click();
    await semRolagemLateral(page);
  });
});

test.describe("configurações", () => {
  test("ligar o código no celular: senha, desenho, código e recuperação", async ({ page, api }) => {
    Object.assign(api.conta, { celular: false, recuperacao: 0 });
    await page.goto("/");
    await page.getByRole("link", { name: "Ligar em Configurações" }).click();
    await page.getByRole("button", { name: "Ligar código no celular" }).click();
    api.rotas["POST /api/conta/celular"] = () => [403, RECUSA];
    await page.getByLabel("Sua senha").fill("errada");
    await page.keyboard.press("Enter");
    await expect(page.getByText("A senha atual está errada.")).toBeVisible();
    delete api.rotas["POST /api/conta/celular"];
    await page.getByLabel("Sua senha").fill(SENHA);
    await page.keyboard.press("Enter");
    await expect(janela(page).locator(".qr")).toBeVisible();
    // O painel reiniciou e esqueceu o começo: volta para a senha, com o motivo.
    api.rotas["PUT /api/conta/celular"] = () => [409, { erro: "a troca do celular expirou", acao: "Comece de novo." }];
    await page.getByRole("textbox", { name: "Código" }).fill("123456");
    await page.keyboard.press("Enter");
    await expect(page.getByText("A troca do celular expirou.")).toBeVisible();
    await semSegredo(page, SEGREDO, SENHA);
    delete api.rotas["PUT /api/conta/celular"];
    await page.getByLabel("Sua senha").fill(SENHA);
    await page.keyboard.press("Enter");
    await page.getByRole("textbox", { name: "Código" }).fill("123456");
    await page.keyboard.press("Enter");
    await expect(janela(page)).toHaveAccessibleName("Guarde estes códigos");
    await page.keyboard.press("Escape");
    await expect(janela(page)).toHaveAccessibleName("Fechar mesmo assim?");
    await page.getByRole("button", { name: "Voltar" }).click();
    await page.getByRole("button", { name: "Guardei" }).click();
    await expect(page.getByText("Código no celular ligado.")).toBeVisible();
    await expect(page.getByText("restam 8 códigos de recuperação")).toBeVisible();
    await semSegredo(page, SEGREDO, SENHA, ...RECUPERACAO);
  });

  test("gerar códigos e desligar, mas não para quem entrou por convite", async ({ page, api }) => {
    await abrir(page, "/configuracoes", "Mudar código no celular");
    await page.getByRole("button", { name: /Gerar novos/ }).click();
    await page.getByLabel("Sua senha").fill(SENHA);
    await page.keyboard.press("Enter");
    await expect(janela(page).getByText(RECUPERACAO[0]!)).toBeVisible();
    await page.getByRole("button", { name: "Guardei" }).click();
    await page.getByRole("button", { name: "Mudar código no celular" }).click();
    await page.getByRole("button", { name: /^Desligar/ }).click();
    await page.getByLabel("Sua senha").fill(SENHA);
    await page.getByRole("button", { name: "Desligar" }).click();
    await expect(page.getByText("Código no celular desligado.")).toBeVisible();
    Object.assign(api.conta, { celular: true, celular_obrigatorio: true });
    await abrir(page, "/configuracoes", "Mudar código no celular");
    await expect(page.getByText("Quem entra por convite sempre usa o código.")).toBeVisible();
    await expect(page.getByRole("button", { name: /^Desligar/ })).toHaveCount(0);
  });

  test("nome, usuário e senha", async ({ page, api }) => {
    await abrir(page, "/configuracoes", "Editar nome e usuário");
    api.rotas["PUT /api/conta"] = () => [409, { erro: "esse usuário já existe", acao: "Escolha outro." }];
    await page.getByLabel("Usuário", { exact: true }).fill("bia");
    await page.keyboard.press("Enter");
    await expect(page.getByText("Esse usuário já existe.")).toBeVisible();
    delete api.rotas["PUT /api/conta"];
    await page.getByLabel("Seu nome").fill("Ana Nova");
    await page.keyboard.press("Enter");
    await expect(page.getByText("Nome e usuário salvos.")).toBeVisible();
    await expect(page.locator(".quem")).toContainText("Ana Nova");
    await page.getByRole("button", { name: "Trocar senha" }).click();
    await page.getByLabel("Senha atual").fill(SENHA);
    await page.getByLabel("Senha nova", { exact: true }).fill(FRASE);
    await page.getByLabel("Repita a senha nova").fill("outra coisa qualquer");
    await page.keyboard.press("Enter");
    await expect(page.getByText("As duas senhas estão diferentes.")).toBeVisible();
    expect(api.quantos("PUT /api/conta/senha")).toBe(0);
    await page.getByLabel("Repita a senha nova").fill(FRASE);
    await page.keyboard.press("Enter");
    await expect(page.getByText("Senha trocada.")).toBeVisible();
    await semSegredo(page, SENHA, FRASE);
  });

  test("nome salvo sem conseguir reler a conta avisa e deixa tentar de novo", async ({ page, api }) => {
    await abrir(page, "/configuracoes", "Editar nome e usuário");
    api.rotas["GET /api/conta"] = () => [500, { erro: "algo deu errado", acao: "Tente de novo." }];
    await page.getByLabel("Seu nome").fill("Ana Nova");
    await page.keyboard.press("Enter");
    await expect(page.getByText("Nome e usuário salvos.")).toBeVisible();
    const aviso = page.getByRole("alert").filter({ hasText: "Esta tela pode estar com os seus dados antigos." });
    await expect(aviso).toContainText("Algo deu errado.");
    delete api.rotas["GET /api/conta"];
    await aviso.getByRole("button", { name: "Tentar de novo" }).click();
    await expect(aviso).toHaveCount(0);
    await expect(page.locator(".quem")).toContainText("Ana Nova");
  });

  test("quem perde o acesso no meio volta para a entrada sem segredo na tela", async ({ page, api }) => {
    for (const [tela, botao, campo] of [["/configuracoes", "Copiar agora", "Senha para a cópia"], ["/usuarios", "Convidar pessoa", "Nome"], ["/certificados", /Trocar token de/, "Token da Cloudflare"]] as const) {
      api.inicio.sessao = true;
      await page.addInitScript(() => { delete (window as any).showSaveFilePicker; });
      await abrir(page, tela, botao);
      if (tela === "/configuracoes") {
        await page.getByLabel("Sua senha do painel").fill(SENHA);
        await page.getByLabel("Repita a senha da cópia").fill(FRASE);
      }
      await page.getByLabel(campo, { exact: true }).fill(FRASE);
      api.inicio.sessao = false;
      await page.keyboard.press("Enter");
      await expect(titulo(page)).toHaveText("Entre de novo para continuar");
      await expect(janela(page)).toHaveCount(0);
      await semSegredo(page, SENHA, FRASE);
    }
  });
});

const PUBLICO = { erro: "esse endereço é público e o painel só abre em rede privada", acao: "Cadastre a rede local ou a da VPN." };
const ILEGIVEL = { erro: "a lista de quem pode abrir o painel não pôde ser lida, e ele só abre no servidor, em https://127.0.0.1:9443", acao: "No servidor, rode cd /opt/ugleproxy && docker compose exec painel ugleproxy acesso liberar para esvaziá-la." };
const MUDAR = "Mudar quem pode abrir o painel";
/** Salva, confirma e perde o acesso: depois da resposta, o painel não atende mais ninguém daqui. */
const trancar = async (page: Page, api: Api, resposta = true) => {
  api.rotas["PUT /api/redes"] = (corpo) => {
    if (!corpo.confirmar) return TRANCA;
    api.fora = true;
    if (!resposta) throw new Error("caiu antes da resposta");
    return [200, { ...api.redes, versao: 4, redes: corpo.redes, fora: true }];
  };
  await abrir(page, "/configuracoes", MUDAR);
  await page.getByRole("button", { name: "Remover 192.168.1.0/24" }).click();
  await page.getByRole("button", { name: "Salvar" }).click();
  await page.getByRole("button", { name: "Salvar e perder o acesso" }).click();
};

test.describe("quem pode abrir o painel", () => {
  const itens = (page: Page) => janela(page).locator(".redes li b");
  const salvar = (page: Page) => janela(page).getByRole("button", { name: "Salvar" }).click();
  const enviado = (api: Api) => api.pedidos.filter((p) => p.rota === "PUT /api/redes").at(-1)?.corpo;

  test("a linha diz o que vale e o endereço antigo continua servindo", async ({ page, api }) => {
    await page.goto("/ajustes");
    await expect(titulo(page)).toHaveText("Configurações");
    await expect(page).toHaveTitle("Configurações | ugleproxy");
    await expect(page.locator("[aria-current=page]")).toHaveText("Configurações");
    await expect(page.getByText("Só 2 redes")).toBeVisible();
    api.redes = redes(["10.0.0.0/8"]);
    await page.reload();
    await expect(page.getByText("Só 1 rede", { exact: true })).toBeVisible();
    api.redes = redes();
    await page.reload();
    await expect(page.getByText("Qualquer rede privada", { exact: true })).toBeVisible();
  });

  test("incluir, remover e salvar a lista inteira, só com o teclado", async ({ page, api }) => {
    await page.goto("/configuracoes");
    await page.getByRole("button", { name: MUDAR }).press("Enter");
    await expect(itens(page)).toHaveText(["192.168.1.0/24", "10.8.0.5"]);
    await expect(janela(page).getByText("Casa", { exact: true })).toBeVisible();
    await expect(janela(page).getByText("A sua rede já está na lista.")).toBeVisible();
    await page.getByLabel("IP ou rede").fill("10.9.0.7/24");
    await page.getByLabel("Descrição").fill("VPN");
    await page.keyboard.press("Enter");
    await expect(itens(page)).toHaveText(["192.168.1.0/24", "10.8.0.5", "10.9.0.7/24"]);
    await expect(page.getByLabel("IP ou rede")).toBeFocused();
    await expect(page.getByLabel("IP ou rede")).toHaveValue("");
    await page.keyboard.type("10.8.0.5");
    await page.keyboard.press("Enter");
    await expect(janela(page).getByText("10.8.0.5 já está na lista.")).toBeVisible();
    await page.getByLabel("IP ou rede").fill("");
    await page.getByRole("button", { name: "Remover 10.8.0.5" }).press("Enter");
    await expect(janela(page).getByText("10.8.0.5 saiu da lista.")).toBeAttached();
    await expect(janela(page).getByRole("heading", { name: "Na lista" })).toBeFocused();
    expect(api.quantos("PUT /api/redes")).toBe(0);
    api.rotas["PUT /api/redes"] = () => {
      delete api.rotas["PUT /api/redes"];
      api.redes = redes(["192.168.1.0/24", "Casa"], ["10.9.0.0/24", "VPN"]);
      return [200, api.redes];
    };
    await janela(page).getByRole("button", { name: "Salvar" }).press("Enter");
    // A resposta mostra a rede como o painel a guardou.
    await expect(page.getByText("Só estas redes abrem o painel: 192.168.1.0/24, 10.9.0.0/24.")).toBeVisible();
    expect(enviado(api)).toEqual({ versao: 3, redes: [{ rede: "192.168.1.0/24", descricao: "Casa" }, { rede: "10.9.0.7/24", descricao: "VPN" }], confirmar: false });
    await expect(page.getByRole("button", { name: MUDAR })).toBeFocused();
  });

  test("a primeira e a última dizem o que muda, e o que foi digitado entra ao salvar", async ({ page, api }) => {
    api.redes = redes();
    await abrir(page, "/configuracoes", MUDAR);
    await expect(janela(page).getByText("A lista está vazia")).toBeVisible();
    await page.getByRole("button", { name: "Incluir só este IP" }).click();
    await expect(itens(page)).toHaveText(["192.168.1.40"]);
    await expect(janela(page).getByText("Ao salvar, só o que está na lista abre o painel.")).toBeVisible();
    await page.getByRole("button", { name: "Incluir a rede 192.168.1.0/24" }).click();
    await page.getByLabel("IP ou rede").fill("10.8.0.5");
    await salvar(page);
    await expect(page.getByText("Só estas redes abrem o painel")).toBeVisible();
    expect(enviado(api).redes.map((r: any) => r.rede)).toEqual(["192.168.1.40", "192.168.1.0/24", "10.8.0.5"]);
    await page.getByRole("button", { name: MUDAR }).click();
    for (const r of ["192.168.1.40", "192.168.1.0/24", "10.8.0.5"]) await page.getByRole("button", { name: `Remover ${r}`, exact: true }).click();
    await expect(janela(page).getByText("qualquer rede privada volta a abrir o painel")).toBeVisible();
    await salvar(page);
    await expect(page.getByText("A lista está vazia: qualquer rede privada abre o painel.")).toBeVisible();
    expect(enviado(api)).toEqual({ versao: 4, redes: [], confirmar: false });
  });

  test("o erro do painel aparece no item culpado e some quando ele sai", async ({ page, api }) => {
    await abrir(page, "/configuracoes", MUDAR);
    await page.getByLabel("IP ou rede").fill("8.8.8.8");
    await page.keyboard.press("Enter");
    api.rotas["PUT /api/redes"] = () => [422, { ...PUBLICO, item: 2 }];
    await salvar(page);
    const culpado = janela(page).getByRole("listitem").filter({ hasText: "8.8.8.8" });
    await expect(culpado.getByRole("alert")).toHaveText("Esse endereço é público e o painel só abre em rede privada. Cadastre a rede local ou a da VPN.");
    await expect(culpado.getByRole("button")).toBeFocused();
    await expect(culpado.getByRole("button")).toHaveAccessibleDescription(/público/);
    await page.keyboard.press("Enter");
    await expect(janela(page).getByText(/público/)).toHaveCount(0);
    api.rotas["PUT /api/redes"] = () => [422, { erro: "a lista passa de 50 itens", acao: "Junte IPs vizinhos.", item: -1 }];
    await page.getByLabel("IP ou rede").fill("10.0.0.1");
    await salvar(page);
    await expect(janela(page).getByText("A lista passa de 50 itens.")).toBeVisible();
  });

  test("mudança de outra pessoa ou do comando não é apagada", async ({ page, api }) => {
    await abrir(page, "/configuracoes", MUDAR);
    api.redes = { ...redes(["192.168.1.0/24", "Casa"], ["10.8.0.5"], ["10.0.0.0/8"]), versao: 4 };
    api.rotas["PUT /api/redes"] = () => [409, { erro: "a lista mudou enquanto você a editava", acao: "Abra a lista de novo, confira e repita a mudança." }];
    await page.getByRole("button", { name: "Remover 10.8.0.5" }).click();
    await page.getByLabel("IP ou rede").fill("10.9.0.0/24");
    await salvar(page);
    // A lista nova, com o que a pessoa fez por cima: nada some e nada é gravado sem ela ver.
    await expect(janela(page).getByText("A lista mudou enquanto você a editava.")).toBeVisible();
    await expect(itens(page)).toHaveText(["192.168.1.0/24", "10.0.0.0/8", "10.9.0.0/24"]);
    delete api.rotas["PUT /api/redes"];
    await salvar(page);
    await expect(page.getByText("Só estas redes abrem o painel: 192.168.1.0/24, 10.0.0.0/8, 10.9.0.0/24.")).toBeVisible();
    expect(enviado(api).versao).toBe(4);
  });

  test("enquanto salva, a lista não muda", async ({ page, api }) => {
    await abrir(page, "/configuracoes", MUDAR);
    const soltar = api.segurar("PUT /api/redes", [422, { erro: "a lista passa de 50 itens", acao: "Junte IPs vizinhos.", item: -1 }]);
    await page.getByLabel("IP ou rede").fill("10.9.0.0/24");
    await salvar(page);
    await expect(janela(page).getByRole("button", { name: "Salvando" })).toBeVisible();
    await page.getByRole("button", { name: "Remover 10.8.0.5" }).click({ force: true });
    await page.getByLabel("IP ou rede").fill("10.1.0.0/24");
    await page.keyboard.press("Enter");
    await expect(itens(page)).toHaveCount(3);
    soltar();
    await expect(janela(page).getByText("A lista passa de 50 itens.")).toBeVisible();
    await page.getByRole("button", { name: "Remover 10.8.0.5" }).click();
    await expect(itens(page)).toHaveCount(2);
  });

  test("a mesma rede escrita de outro jeito não entra duas vezes ao juntar", async ({ page, api }) => {
    await abrir(page, "/configuracoes", MUDAR);
    await page.getByLabel("IP ou rede").fill("192.168.1.40/24");
    await page.keyboard.press("Enter");
    await expect(janela(page).getByText("192.168.1.0/24 já está na lista.")).toBeVisible();
    api.redes = { ...redes(["192.168.1.0/24", "Casa"], ["10.8.0.5"], ["10.9.0.0/24", "VPN"]), versao: 4 };
    api.rotas["PUT /api/redes"] = () => [409, { erro: "a lista mudou", acao: "Confira." }];
    await page.getByLabel("IP ou rede").fill("10.9.0.7/24");
    await salvar(page);
    await expect(itens(page)).toHaveText(["192.168.1.0/24", "10.8.0.5", "10.9.0.7/24"]);
  });

  test("fechar com mudança pergunta antes", async ({ page, api }) => {
    await abrir(page, "/configuracoes", MUDAR);
    await page.keyboard.press("Escape");
    await expect(janela(page)).toHaveCount(0);
    await page.getByRole("button", { name: MUDAR }).click();
    await page.getByRole("button", { name: "Remover 10.8.0.5" }).click();
    await page.getByRole("button", { name: "Cancelar" }).click();
    await expect(janela(page)).toHaveAccessibleName("Fechar mesmo assim?");
    await page.getByRole("button", { name: "Fechar e perder" }).click();
    await expect(page.getByText("Só 2 redes")).toBeVisible();
    expect(api.quantos("PUT /api/redes")).toBe(0);
  });

  test("quem vai se trancar é avisado, pode voltar e só salva se confirmar", async ({ page, api }) => {
    api.rotas["PUT /api/redes"] = () => TRANCA;
    await abrir(page, "/configuracoes", MUDAR);
    await page.getByRole("button", { name: "Remover 192.168.1.0/24" }).click();
    await salvar(page);
    await expect(janela(page)).toHaveAccessibleName("Você vai perder o acesso");
    await expect(janela(page)).toContainText("192.168.1.40");
    await expect(janela(page).locator("code")).toHaveText(COMANDO);
    expect(enviado(api).confirmar).toBe(false);
    await page.getByRole("button", { name: "Voltar para a lista" }).click();
    await expect(itens(page)).toHaveText(["10.8.0.5"]);
    await expect(janela(page).getByRole("alert").filter({ hasText: /./ })).toHaveCount(0);
    delete api.rotas["PUT /api/redes"];
    await page.getByRole("button", { name: "Incluir só este IP" }).click();
    await salvar(page);
    await expect(page.getByText("Só estas redes abrem o painel: 10.8.0.5, 192.168.1.40.")).toBeVisible();
  });

  test("a versão que mudou durante o aviso devolve a lista com o motivo", async ({ page, api }) => {
    api.rotas["PUT /api/redes"] = (c) => c.confirmar ? [409, { erro: "a lista mudou enquanto você a editava", acao: "Abra de novo." }] : TRANCA;
    await abrir(page, "/configuracoes", MUDAR);
    await page.getByRole("button", { name: "Remover 192.168.1.0/24" }).click();
    await salvar(page);
    await page.getByRole("button", { name: "Salvar e perder o acesso" }).click();
    await expect(janela(page)).toHaveAccessibleName("Quem pode abrir o painel");
    await expect(janela(page).getByText("A lista mudou enquanto você a editava.")).toBeVisible();
  });

  for (const resposta of [true, false]) {
    test(`quem se trancou vê o fim e como voltar, ${resposta ? "com" : "sem"} a resposta do painel`, async ({ page, api }) => {
      await trancar(page, api, resposta);
      await expect(titulo(page)).toHaveText(resposta ? "Este aparelho não abre mais o painel" : "O painel parou de responder");
      await expect(titulo(page)).toBeFocused();
      await expect(page.getByText("192.168.1.40", { exact: true })).toBeVisible();
      // Sem a resposta, a lista pode não ter mudado: primeiro conferir, depois cadastrar.
      await expect(page.locator("main code")).toHaveText(resposta ? [COMANDO] : [COMANDO.replace(" adicionar 192.168.1.40", ""), COMANDO]);
      await expect(page.getByText("A lista nova foi salva")).toHaveCount(resposta ? 1 : 0);
      await expect(page.getByText("A lista nova provavelmente foi salva")).toHaveCount(resposta ? 0 : 1);
      await expect(page.getByText("não está respondendo")).toHaveCount(0);
      // Nada mais fica tentando falar com o painel.
      const antes = api.pedidos.length;
      await page.waitForTimeout(500);
      expect(api.pedidos.length).toBe(antes);
      await page.getByRole("button", { name: "Tentar abrir" }).click();
      await expect(page.getByText("O painel ainda não abre neste aparelho.")).toBeVisible();
      api.fora = false;
      await page.getByRole("button", { name: "Tentar abrir" }).click();
      await expect(titulo(page)).toHaveText("Configurações");
    });
  }

  test("a descrição conta os 80 caracteres como o painel conta", async ({ page, api }) => {
    await abrir(page, "/configuracoes", MUDAR);
    await page.getByLabel("IP ou rede").fill("10.9.0.0/24");
    await page.getByLabel("Descrição").fill("🏠".repeat(81));
    await page.keyboard.press("Enter");
    await expect(page.getByLabel("Descrição")).toHaveAccessibleDescription(/Use até 80 caracteres/);
    await expect(page.getByLabel("Descrição")).toBeFocused();
    await expect(itens(page)).toHaveCount(2);
    await page.getByLabel("Descrição").fill("🏠".repeat(80));
    await salvar(page);
    await expect(page.getByText("Só estas redes abrem o painel")).toBeVisible();
    expect(enviado(api).redes[2].descricao).toBe("🏠".repeat(80));
  });

  test("quem saiu da lista por outra pessoa recebe a pista", async ({ page, api }) => {
    api.fora = true;
    await page.goto("/");
    await expect(page.getByText("o seu endereço pode ter saído da lista")).toBeVisible();
  });

  test("sem resposta, mas com o painel atendendo, a lista não foi salva", async ({ page, api }) => {
    await trancar(page, api, false);
    api.fora = false;
    await abrir(page, "/configuracoes", MUDAR);
    api.rotas["PUT /api/redes"] = (corpo) => {
      if (!corpo.confirmar) return TRANCA;
      throw new Error("a rede falhou uma vez");
    };
    await page.getByRole("button", { name: "Remover 192.168.1.0/24" }).click();
    await salvar(page);
    await page.getByRole("button", { name: "Salvar e perder o acesso" }).click();
    await expect(janela(page).getByText("O painel não está respondendo.")).toBeVisible();
    await expect(janela(page)).toHaveAccessibleName("Você vai perder o acesso");
  });

  test("no próprio servidor não há o que incluir", async ({ page, api }) => {
    api.redes = { ...redes(["10.8.0.5"]), seu_ip: "127.0.0.1", sua_rede: "" };
    await abrir(page, "/configuracoes", MUDAR);
    await expect(janela(page).getByText("Você abriu o painel por 127.0.0.1, que funciona sempre, com qualquer lista.")).toBeVisible();
    await expect(page.getByRole("button", { name: /Incluir (a rede|só)/ })).toHaveCount(0);
  });
});

test.describe("zerar os dados de hits", () => {
  const ROTA = "DELETE /api/visitas";
  const zerar = (page: Page) => abrir(page, "/configuracoes", "Zerar os dados de hits");
  const agora = (page: Page) => janela(page).getByRole("button", { name: "Zerar agora" });

  test("diz o que apaga e cancelar não apaga nada", async ({ page, api }) => {
    await zerar(page);
    await expect(page.getByText("Lista de hits, totais, países, estados e visitantes do mapa")).toBeVisible();
    await expect(janela(page)).toHaveAccessibleName("Zerar os dados de hits?");
    for (const parte of ["os visitantes do mapa", "de todos os sites", "Não dá para desfazer", "registro de mudanças continuam", "cópias de segurança já feitas"]) await expect(janela(page)).toContainText(parte);
    await janela(page).getByRole("button", { name: "Cancelar" }).click();
    await expect(janela(page)).toHaveCount(0);
    expect(api.quantos(ROTA)).toBe(0);
  });

  test("confirmar esvazia o Painel e o Tráfego, e a visita de número 1 aparece neles", async ({ page, api }) => {
    await zerar(page);
    await agora(page).click();
    await expect(page.getByText("Dados de hits zerados. Os próximos hits já contam.")).toBeVisible();
    await expect(janela(page)).toHaveCount(0);
    expect(api.quantos(ROTA)).toBe(1);
    const chega = async (v: ReturnType<typeof visita>) => {
      api.visitas.unshift(v);
      await api.emitir("/api/visitas", "visita", v);
    };
    const linhas = page.locator(".visitas li");
    await page.getByRole("link", { name: "Painel" }).click();
    await expect(page.locator(".numeros dd")).toHaveText(["0", "0", "0"]);
    await expect(page.getByText("Nenhum hit ainda.")).toBeVisible();
    await chega(visita(1, "/primeira", { hora: new Date().toISOString() }));
    await expect(linhas).toHaveCount(1);
    await expect(linhas).toHaveClass("nova");
    api.visitas = [];
    await page.getByRole("link", { name: "Tráfego" }).click();
    await expect(page.getByText("Nenhum hit ainda")).toBeVisible();
    await chega(visita(1, "/primeira", { hora: new Date().toISOString() }));
    await expect(linhas).toHaveCount(1);
    await expect(linhas).toHaveClass("nova");
  });

  test("a falha do painel aparece na janela e deixa repetir", async ({ page, api }) => {
    api.rotas[ROTA] = () => [500, { erro: "o painel não conseguiu atender o pedido", acao: "Tente de novo." }];
    await zerar(page);
    await agora(page).click();
    await expect(janela(page).getByRole("alert")).toContainText("O painel não conseguiu atender o pedido.");
    await expect(page.getByText("Dados de hits zerados")).toHaveCount(0);
    delete api.rotas[ROTA];
    await agora(page).click();
    await expect(page.getByText("Dados de hits zerados")).toBeVisible();
  });
});

test.describe("cópia de segurança", () => {
  const preencher = async (page: Page) => {
    await abrir(page, "/configuracoes", "Copiar agora");
    await page.getByLabel("Sua senha do painel").fill(SENHA);
    await page.getByLabel("Senha para a cópia").fill(FRASE);
    await page.getByLabel("Repita a senha da cópia").fill(FRASE);
  };
  const enviar = (page: Page) => janela(page).getByRole("button", { name: "Copiar agora" }).click();
  /** jeito: "inteira", "cortada" no meio ou "parada" sem terminar. direto: com o seletor de arquivo, em uma pasta do navegador. */
  const servir = (page: Page, jeito: string, direto: boolean) => page.addInitScript(([jeito, direto]) => {
    const w = window as any;
    delete w.showSaveFilePicker;
    if (direto) w.showSaveFilePicker = async ({ suggestedName }: any) => {
      w.abriu = (w.abriu ?? 0) + 1;
      return (await navigator.storage.getDirectory()).getFileHandle(suggestedName, { create: true });
    };
    const original = window.fetch;
    window.fetch = async (url: any, opcoes: any) => {
      if (url !== "/api/copia" || opcoes?.method !== "POST") return original(url, opcoes);
      if (w.recusar) return new Response(JSON.stringify(w.recusar), { status: 403 });
      const corpo = new ReadableStream({
        start(c) {
          c.enqueue(new TextEncoder().encode("UGLE"));
          opcoes.signal.addEventListener("abort", () => { w.abortou = true; c.error(opcoes.signal.reason); });
          if (jeito === "inteira") c.enqueue(new TextEncoder().encode("PROXY")), c.close();
          if (jeito === "cortada") setTimeout(() => c.error(new TypeError("network error")), 100);
        },
      });
      return new Response(corpo, { headers: { "Content-Disposition": 'attachment; filename="ugleproxy-20261227-1403.copia"' } });
    };
  }, [jeito, direto] as const);
  const naPasta = (page: Page) => page.evaluate(async () => {
    const achados: string[] = [];
    for await (const [nome, h] of (await navigator.storage.getDirectory() as any).entries()) achados.push(`${nome.replace(/\d/g, "0")}:${await (await h.getFile()).text()}`);
    return achados;
  });

  test("inteira, pelo navegador", async ({ page }) => {
    await servir(page, "inteira", false);
    await preencher(page);
    const baixado = page.waitForEvent("download");
    await enviar(page);
    expect((await baixado).suggestedFilename()).toBe("ugleproxy-20261227-1403.copia");
    await expect(page.getByText("A cópia chegou inteira.")).toBeVisible();
    await semSegredo(page, SENHA, FRASE);
  });

  test("inteira, direto no arquivo, depois de uma senha errada", async ({ page }) => {
    await servir(page, "inteira", true);
    await preencher(page);
    await page.evaluate((r) => { (window as any).recusar = r; }, RECUSA);
    await enviar(page);
    await expect(page.getByText("A senha atual está errada.")).toBeVisible();
    await page.evaluate(() => { delete (window as any).recusar; });
    await enviar(page);
    await expect(page.getByText("A cópia inteira está em")).toBeVisible();
    expect(await page.evaluate(() => (window as any).abriu)).toBe(1);
    await page.getByRole("button", { name: "Fechar" }).click();
    expect(await naPasta(page)).toEqual(["ugleproxy-00000000-0000.copia:UGLEPROXY"]);
  });

  for (const direto of [true, false]) {
    test(`cortada no meio não anuncia sucesso, ${direto ? "direto no arquivo" : "pelo navegador"}`, async ({ page }) => {
      let baixou = false;
      page.on("download", () => { baixou = true; });
      await servir(page, "cortada", direto);
      await preencher(page);
      await enviar(page);
      await expect(page.getByText("A cópia não chegou inteira.")).toBeVisible();
      await expect(janela(page)).toHaveAccessibleName("Copiar agora");
      await expect(page.getByText("Cópia pronta")).toHaveCount(0);
      expect(await naPasta(page)).toEqual([]);
      expect(baixou).toBe(false);
    });
  }

  test("desistir do seletor não baixa nada e um seletor bloqueado usa o navegador", async ({ page }) => {
    await servir(page, "inteira", false);
    await preencher(page);
    const seletor = (erro: string) => page.evaluate((nome) => { (window as any).showSaveFilePicker = async () => { throw new DOMException("", nome); }; }, erro);
    await seletor("AbortError");
    await enviar(page);
    await expect(janela(page).getByRole("button", { name: "Copiar agora" })).toHaveAttribute("aria-disabled", "false");
    await expect(janela(page)).toHaveAccessibleName("Copiar agora");
    await seletor("SecurityError");
    const baixado = page.waitForEvent("download");
    await enviar(page);
    await baixado;
    await expect(page.getByText("A cópia chegou inteira.")).toBeVisible();
  });

  test("parar no meio corta o pedido e não deixa arquivo", async ({ page }) => {
    await servir(page, "parada", true);
    await preencher(page);
    await enviar(page);
    await expect(page.getByText("Preparando e baixando a cópia.")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(janela(page)).toHaveCount(1);
    await page.getByRole("button", { name: "Parar" }).click();
    await expect(janela(page)).toHaveCount(0);
    await expect.poll(() => page.evaluate(() => (window as any).abortou)).toBe(true);
    await expect.poll(() => naPasta(page)).toEqual([]);
  });
});

test.describe("janela", () => {
  test("o foco entra, fica e volta. O Esc pergunta quando há algo digitado", async ({ page }) => {
    await page.goto("/usuarios");
    const botao = page.getByRole("button", { name: "Convidar pessoa" });
    await botao.focus();
    await page.keyboard.press("Enter");
    await expect(janela(page).getByRole("heading")).toBeFocused();
    for (let i = 0; i < 14; i++) {
      await page.keyboard.press("Tab");
      expect(await page.evaluate(() => document.activeElement === document.body || !!document.activeElement!.closest("dialog"))).toBe(true);
    }
    await page.keyboard.press("Escape");
    await expect(janela(page)).toHaveCount(0);
    await expect(botao).toBeFocused();
    await page.keyboard.press("Enter");
    await page.getByLabel("Nome").fill("Edu");
    // Nem dois Esc seguidos fecham sem perguntar.
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await expect(janela(page)).toBeVisible();
    await expect(page.getByLabel("Nome")).toHaveValue("Edu");
    await page.getByRole("button", { name: "Voltar" }).click();
    await page.getByRole("button", { name: "Cancelar" }).click();
    await page.getByRole("button", { name: "Fechar e perder" }).click();
    await expect(botao).toBeFocused();
  });

  /** Chega pelo menu, para o Voltar ter uma tela do painel antes. */
  const peloMenu = async (page: Page, tela: string, botao: string) => {
    await page.goto("/");
    await page.getByRole("link", { name: tela, exact: true }).click();
    await page.getByRole("button", { name: botao }).click();
    await expect(janela(page)).toBeVisible();
  };

  test("o Voltar do navegador não perde os códigos de recuperação", async ({ page, api }) => {
    await peloMenu(page, "Configurações", "Mudar código no celular");
    await page.getByRole("button", { name: /Gerar novos/ }).click();
    await page.getByLabel("Sua senha").fill(SENHA);
    const soltar = api.segurar("POST /api/conta/recuperacao", [200, { recuperacao: RECUPERACAO }]);
    await page.keyboard.press("Enter");
    await expect(page.getByRole("button", { name: "Conferindo" })).toBeVisible();
    // Durante o pedido a janela está presa.
    await page.goBack();
    await expect(page).toHaveURL("/configuracoes");
    const leituras = api.quantos("GET /api/conta");
    // A conta é relida assim que os códigos chegam. Se a leitura falhar, eles continuam na tela.
    api.rotas["GET /api/conta"] = () => [500, { erro: "algo deu errado", acao: "Tente de novo." }];
    soltar();
    await expect(janela(page)).toHaveAccessibleName("Guarde estes códigos");
    await expect.poll(() => api.quantos("GET /api/conta")).toBeGreaterThan(leituras);
    await page.goBack();
    await expect(janela(page)).toHaveAccessibleName("Fechar mesmo assim?");
    await page.goBack();
    await expect(page).toHaveURL("/configuracoes");
    await expect(janela(page)).toHaveAccessibleName("Fechar mesmo assim?");
    await page.getByRole("button", { name: "Voltar" }).click();
    await expect(page.getByText(RECUPERACAO[0]!)).toBeVisible();
    // Fechar a aba também pergunta.
    const aviso = page.waitForEvent("dialog");
    await page.close({ runBeforeUnload: true });
    expect((await aviso).type()).toBe("beforeunload");
    await (await aviso).dismiss();
    await expect(page.getByText(RECUPERACAO[0]!)).toBeVisible();
    delete api.rotas["GET /api/conta"];
    await page.getByRole("button", { name: "Guardei" }).click();
    await page.goBack();
    await expect(page).toHaveURL("/");
  });

  for (const antigo of [false, true]) {
    test(`o Voltar do navegador não perde o link do convite nem o que foi digitado${antigo ? ", sem a Navigation API" : ""}`, async ({ page }) => {
      if (antigo) await page.addInitScript(() => { Object.defineProperty(window, "navigation", { value: undefined }); });
      await peloMenu(page, "Usuários", "Convidar pessoa");
      await page.getByLabel("Nome").fill("Edu");
      await page.goBack();
      await expect(janela(page)).toHaveAccessibleName("Fechar mesmo assim?");
      await expect(page).toHaveURL("/usuarios");
      await page.getByRole("button", { name: "Voltar" }).click();
      await expect(page.getByLabel("Nome")).toHaveValue("Edu");
      await page.getByRole("button", { name: "Criar link" }).click();
      await expect(janela(page)).toHaveAccessibleName("Link para Edu");
      await page.goBack();
      await expect(janela(page)).toHaveAccessibleName("Fechar mesmo assim?");
      await page.getByRole("button", { name: "Voltar" }).click();
      await expect(janela(page).getByText(/^https:/)).toBeVisible();
      await page.goBack();
      await page.getByRole("button", { name: "Fechar e perder" }).click();
      await expect(janela(page)).toHaveCount(0);
      await expect(page).toHaveURL("/usuarios");
    });
  }

  test("sem nada a perder, o Voltar do navegador só volta", async ({ page }) => {
    let avisou = false;
    page.on("dialog", (d) => { avisou = true; void d.accept(); });
    await peloMenu(page, "Usuários", "Convidar pessoa");
    await page.goBack();
    await expect(page).toHaveURL("/");
    await expect(janela(page)).toHaveCount(0);
    // O rascunho do site fica guardado: também só volta.
    await page.getByRole("link", { name: "Sites", exact: true }).click();
    await page.getByRole("button", { name: "Adicionar site" }).click();
    await page.getByLabel("Endereço do site").fill("app.exemplo.com.br");
    await page.goBack();
    await expect(page).toHaveURL("/");
    await expect(janela(page)).toHaveCount(0);
    await page.reload();
    expect(avisou).toBe(false);
  });

  test("no celular ocupa a tela e rola por dentro", async ({ page }, info) => {
    test.skip(!info.project.name.startsWith("celular"));
    await page.setViewportSize({ width: 390, height: 500 });
    await abrir(page, "/usuarios", "Convidar pessoa");
    const d = await janela(page).evaluate((e) => ({ ...e.getBoundingClientRect().toJSON(), rola: e.scrollHeight > e.clientHeight, fundo: getComputedStyle(document.documentElement).overflowY }));
    expect(d).toMatchObject({ x: 0, y: 0, width: 390, height: 500, rola: true, fundo: "hidden" });
  });
});

test("o lembrete do celular some por 30 dias e só aparece para quem precisa", async ({ page, api }) => {
  await page.goto("/");
  const lembrete = page.getByRole("region", { name: "Lembrete" });
  await expect(page.getByRole("button", { name: "Adicionar site" }).first()).toBeVisible();
  await expect(lembrete).toHaveCount(0);
  api.conta.celular = false;
  await page.reload();
  await page.getByRole("button", { name: "Agora não" }).click();
  await expect(titulo(page)).toBeFocused();
  await page.reload();
  await expect(titulo(page)).toBeVisible();
  await expect(lembrete).toHaveCount(0);
  await page.evaluate(() => localStorage.setItem("lembrete-celular", String(Date.now() - 31 * 86_400_000)));
  await page.reload();
  await expect(lembrete).toBeVisible();
  api.papel = "gestor";
  await page.reload();
  await expect(page.getByRole("button", { name: "Adicionar site" }).first()).toBeVisible();
  await expect(lembrete).toHaveCount(0);
});

for (const [papel, telas] of [["administrador", "Painel Sites Tráfego Usuários Certificados Configurações"], ["gestor", "Painel Sites Tráfego Configurações"], ["leitura", "Painel Tráfego Configurações"]] as const) {
  test(`${papel} vê só o que pode abrir`, async ({ page, api }) => {
    api.papel = papel;
    await page.goto("/configuracoes");
    await expect(page.getByRole("navigation").getByRole("link")).toHaveText(telas.split(" "));
    await expect(page.getByRole("button", { name: "Trocar senha" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Copiar agora" })).toHaveCount(papel === "administrador" ? 1 : 0);
    await expect(page.getByRole("button", { name: "Zerar os dados de hits" })).toHaveCount(papel === "administrador" ? 1 : 0);
    await expect(page.getByRole("heading", { level: 2 })).toHaveText(papel === "administrador" ? ["Sistema", "Seu acesso"] : ["Seu acesso"]);
    if (papel === "administrador") return;
    for (const tela of ["/usuarios", "/certificados"]) {
      await page.goto(tela);
      await expect(page.locator("[aria-current=page]")).toHaveText("Painel");
    }
    for (const rota of ["usuarios", "certificados", "tokens", "convites", "copia", "redes", "registro"]) expect(api.quantos(`GET /api/${rota}`)).toBe(0);
  });
}

const comCertificados = (quantos: number) => async (page: Page, api: Api) => {
  api.certificados = certificados(quantos);
  await page.goto("/certificados");
  if (quantos) await expect(page.locator(".certificado")).toHaveCount(quantos);
  else await expect(page.getByText("Nenhum certificado ainda")).toBeVisible();
  await expect(page.getByText(/exemplo\.com\.br, exemplo\.org|Nenhuma conta ainda/)).toBeVisible();
};
const celularAte = (passo: "senha" | "qr" | "codigos") => async (page: Page, api: Api) => {
  Object.assign(api.conta, { celular: false, recuperacao: 0 });
  await abrir(page, "/configuracoes", "Ligar código no celular");
  if (passo === "senha") return;
  await page.getByLabel("Sua senha").fill(SENHA);
  await page.keyboard.press("Enter");
  await expect(janela(page).locator(".qr")).toBeVisible();
  if (passo === "qr") return;
  await page.getByRole("textbox", { name: "Código" }).fill("123456");
  await page.keyboard.press("Enter");
  await expect(janela(page)).toHaveAccessibleName("Guarde estes códigos");
};
const pessoa = (nome: string, acao?: string) => async (page: Page) => {
  await abrir(page, "/usuarios", `Editar ${nome}`);
  if (acao) await page.getByRole("button", { name: acao, exact: true }).click();
};

const comEnviados = (api: Api) => {
  api.certificados = [proprio(41, "*.meu.exemplo.net", 12, { sites: [{ id: 1, endereco: "app.meu.exemplo.net" }] }), proprio(42, "intranet.exemplo.net", 200), certificado(4, "wiki.exemplo.org", 60), certificado(5, "pedido.exemplo.org", 70, { origem: "pedido", sites: [] })];
};
const ateConferir = (aviso: typeof LIDO.aviso, trocar = false) => async (page: Page, api: Api) => {
  api.rotas["POST /api/certificados/enviado"] = () => [200, { ...LIDO, aviso }];
  if (trocar) {
    comEnviados(api);
    await abrir(page, "/certificados", /meu\.exemplo/);
    await janela(page).getByRole("button", { name: "Enviar um novo" }).click();
  } else await adicionar(page, /Enviar o meu/);
  await colar(page);
  await conferir(page);
  await expect(janela(page).getByText(LIDO.emissor)).toBeVisible();
};

capturar({
  "t20-01-zerar-visitas": async (page) => abrir(page, "/configuracoes", "Zerar os dados de hits"),
  "t20-02-visitas-zeradas": async (page) => {
    await abrir(page, "/configuracoes", "Zerar os dados de hits");
    await janela(page).getByRole("button", { name: "Zerar agora" }).click();
    await expect(page.getByText("Dados de hits zerados.")).toBeVisible();
  },
  "t13-09-renomear": async (page, api) => {
    api.tokens = [CINCO];
    await abrir(page, "/certificados", /Renomear conta/);
  },
  "t13-10-permissao": async (page, api) => {
    api.rotas["POST /api/tokens"] = () => [422, { erro: "a Cloudflare não deixou este token editar o DNS de exemplo.com.br", acao: "Na Cloudflare, dê a ele Zona > DNS > Editar (DNS > Edit) e confira se ele inclui esse domínio. Se mudar o token, salve a alteração lá.", detalhe: "Resposta da Cloudflare: HTTP 403, código 10000" }];
    await abrir(page, "/certificados", "Conectar conta");
    await page.getByLabel("Token da Cloudflare").fill(TOKEN);
    await janela(page).getByRole("button", { name: "Conectar", exact: true }).click();
    await expect(janela(page).getByText("código 10000")).toBeAttached();
  },
  "t13-01-conectar": async (page) => abrir(page, "/certificados", "Conectar conta"),
  "t13-02-conectada": async (page, api) => {
    api.rotas["POST /api/tokens"] = () => [200, CINCO];
    await abrir(page, "/certificados", "Conectar conta");
    await page.getByLabel("Token da Cloudflare").fill(TOKEN);
    await janela(page).getByRole("button", { name: "Conectar", exact: true }).click();
    await expect(janela(page)).toHaveAccessibleName("Conta conectada");
  },
  "t13-03-contas": async (page, api) => {
    api.tokens = [CINCO, { id: 8, nome: "", zonas: ["antiga.example"], criado: daqui(-1) }];
    await page.goto("/certificados");
    await page.getByText("e mais 2").click();
    await expect(page.getByText("ultimo.example")).toBeVisible();
    await page.getByRole("region", { name: "Contas da Cloudflare" }).scrollIntoViewIfNeeded();
  },
  "t13-04-apagar": async (page, api) => {
    api.tokens = [CINCO];
    await abrir(page, "/certificados", /Apagar conta/);
  },
  "t13-05-apagar-em-uso": async (page, api) => {
    api.tokens = [CINCO];
    api.rotas["DELETE /api/tokens/3"] = () => [428, avisoDeConta(2)];
    await abrir(page, "/certificados", /Apagar conta/);
    await janela(page).getByRole("button", { name: "Apagar", exact: true }).click();
    await expect(janela(page)).toContainText("Estes 2 certificados");
  },
  "t13-06-sem-conta": async (page, api) => {
    semConta(api);
    await page.goto("/certificados");
    await expect(page.getByText("Não renova sem uma conta")).toBeVisible();
  },
  "t13-07-sem-conta-detalhes": async (page, api) => {
    semConta(api);
    await abrir(page, "/certificados", /wiki/);
  },
  "t13-08-trocar": async (page, api) => {
    api.tokens = [CINCO];
    await abrir(page, "/certificados", /Trocar token de/);
  },
  "t11-01-lista": async (page, api) => {
    comEnviados(api);
    await page.goto("/certificados");
    await expect(page.locator(".certificado")).toHaveCount(4);
    await expect(page.getByText(/exemplo\.com\.br, exemplo\.org/)).toBeVisible();
  },
  "t11-02-vazio": async (page, api) => {
    api.tokens = [];
    await comCertificados(0)(page, api);
  },
  "t11-03-escolher": async (page) => abrir(page, "/certificados", "Adicionar certificado"),
  "t11-17-guardado": async (page, api) => {
    api.rotas["POST /api/certificados"] = () => [200, { id: 3, guardado: true }];
    await adicionar(page, /Pedir um novo/);
    await page.getByRole("textbox", { name: "Domínio" }).fill("wiki.exemplo.org");
    await page.keyboard.press("Enter");
    await expect(janela(page).getByText("fica guardado")).toBeVisible();
  },
  "t11-18-conferir-perto-do-fim": async (page, api) => {
    api.rotas["POST /api/certificados/enviado"] = () => [200, { ...LIDO, avisa_em: daqui(-10), fim: daqui(20) }];
    await adicionar(page, /Enviar o meu/);
    await colar(page);
    await conferir(page);
    await expect(janela(page).getByText("já está perto do fim")).toBeVisible();
  },
  "t11-19-sair-do-enviado": async (page, api) => {
    api.certificados = [proprio(2, "*.exemplo.com.br", 200), proprio(7, "hello.exemplo.com.br", 200)];
    api.zona = { ...api.zona, coberto: true, zona: "exemplo.com.br" };
    await abrir(page, "/sites", "Editar hello.exemplo.com.br");
    await page.getByRole("button", { name: "Trocar certificado" }).click();
    await expect(janela(page).getByText("Emite um novo.")).toBeVisible();
  },
  "t11-04-pedir": async (page) => {
    await adicionar(page, /Pedir um novo/);
    await page.getByRole("textbox", { name: "Domínio" }).fill("exemplo.net");
  },
  "t11-05-pedir-token": async (page, api) => {
    api.rotas["POST /api/certificados"] = () => SEM_TOKEN;
    await adicionar(page, /Pedir um novo/);
    await page.getByRole("textbox", { name: "Domínio" }).fill("exemplo.net");
    await page.keyboard.press("Enter");
    await expect(page.getByLabel("Token da Cloudflare")).toBeVisible();
  },
  "t11-06-emitindo": async (page) => {
    await adicionar(page, /Pedir um novo/);
    await page.getByRole("textbox", { name: "Domínio" }).fill("exemplo.net");
    await page.keyboard.press("Enter");
    await expect(janela(page).getByText("Emitindo. Pode levar")).toBeVisible();
  },
  "t11-07-enviar": async (page) => adicionar(page, /Enviar o meu/),
  "t11-08-enviar-recusa": async (page, api) => {
    api.rotas["POST /api/certificados/enviado"] = () => [422, { erro: "a chave está protegida por senha", acao: "No seu computador, rode openssl pkey -in chave.pem -out chave-sem-senha.pem, envie o arquivo novo e depois apague-o.", campo: "chave" }];
    await adicionar(page, /Enviar o meu/);
    await colar(page);
    await conferir(page);
    await expect(janela(page).getByText("protegida por senha")).toBeVisible();
  },
  "t11-09-conferir": ateConferir(null),
  "t11-10-conferir-aviso": ateConferir(AUTOASSINADO),
  "t11-11-trocar": ateConferir(null, true),
  "t11-12-enviado-vencendo": async (page, api) => {
    comEnviados(api);
    await abrir(page, "/certificados", /meu\.exemplo/);
  },
  "t11-13-enviado-sem-site": async (page, api) => {
    comEnviados(api);
    await abrir(page, "/certificados", /intranet/);
  },
  "t11-14-remover": async (page, api) => {
    comEnviados(api);
    await abrir(page, "/certificados", /intranet/);
    await janela(page).getByRole("button", { name: "Remover" }).click();
  },
  "t11-15-conectar": async (page) => abrir(page, "/certificados", "Conectar conta"),
  "t11-16-painel": async (page, api) => {
    api.resumo.geral = { estado: "atencao", em_pausa: 0, problemas: [{ tipo: "certificado", site_id: 0, endereco: "*.meu.exemplo.net", causa: proprio(1, "a", 3).causa, enviar_novo: 41 }] };
    await page.goto("/");
    await expect(page.getByRole("link", { name: "Enviar um novo" })).toBeVisible();
  },
  "15b-painel-lembrete": async (page, api) => {
    api.conta.celular = false;
    await page.goto("/");
    await expect(page.getByText("Proteja sua entrada")).toBeVisible();
  },
  "50-certificados-1": comCertificados(1),
  "51-certificados-3": comCertificados(3),
  "52-certificados-12": comCertificados(12),
  "53-certificados-vazio": async (page, api) => {
    api.tokens = [];
    await comCertificados(0)(page, api);
  },
  "54-certificados-situacoes": async (page, api) => {
    api.certificados = [
      certificado(2, "velho.exemplo.org", -2, { estado: "falhou", causa: PERMISSAO, resta: 0 }), certificado(3, "hoje.exemplo.org", 0, { estado: "falhou", causa: PERMISSAO, resta: 1 }),
      certificado(4, "gira.exemplo.org", 20, { estado: "renovando" }), certificado(5, "novo.exemplo.org", 0, { estado: "esperando", inicio: null, fim: null, resta: 0 }), certificado(6, "solto.exemplo.org", 80, { sites: [] }),
    ];
    await page.goto("/certificados");
    await expect(page.getByText("Vence hoje")).toBeVisible();
  },
  "55-certificado-em-dia": async (page, api) => {
    api.certificados = certificados(12);
    await abrir(page, "/certificados", /familia/);
  },
  "56-certificado-falhou": async (page) => abrir(page, "/certificados", /Não renovou/),
  "57-certificado-confirmar": async (page) => {
    await abrir(page, "/certificados", /wiki/);
    await janela(page).getByRole("button", { name: "Renovar agora" }).click();
  },
  "58-certificados-erro": async (page, api) => {
    api.rotas["GET /api/certificados"] = () => [500, { erro: "algo deu errado aqui", acao: "Tente de novo." }];
    await page.goto("/certificados");
    await expect(page.getByText("Algo deu errado aqui.")).toBeVisible();
  },
  "60-usuarios": async (page) => {
    await page.goto("/usuarios");
    await expect(page.getByText("Bia Exemplo", { exact: true })).toBeVisible();
    await expect(page.locator(".visitas li").first()).toBeVisible();
  },
  "61-usuarios-convites": async (page, api) => {
    api.usuarios = [...tresPessoas(), conta(4, "Edu Exemplo", { ultimo_acesso: null, celular: false })];
    api.convites = [umConvite({ vence: daqui(-1) }), umConvite({ id: 6, usuario_id: 4, nome: "Edu Exemplo" })];
    await page.goto("/usuarios");
    await expect(page.getByText("Convite vencido")).toBeVisible();
    await expect(page.locator(".visitas li").first()).toBeVisible();
  },
  "62-convidar": async (page) => abrir(page, "/usuarios", "Convidar pessoa"),
  "63-convite-link": async (page) => {
    await abrir(page, "/usuarios", "Convidar pessoa");
    await page.getByLabel("Nome").fill("Edu Exemplo");
    await page.keyboard.press("Enter");
    await expect(janela(page)).toHaveAccessibleName("Link para Edu Exemplo");
  },
  "64-pessoa": pessoa("Bia Exemplo"),
  "65-pessoa-unica-administradora": pessoa("Ana Exemplo"),
  "66-pessoa-desativar": pessoa("Bia Exemplo", "Desativar"),
  "67-pessoa-redefinir": pessoa("Bia Exemplo", "Redefinir acesso"),
  "68-pessoa-remover": pessoa("Bia Exemplo", "Remover pessoa"),
  "69-convite-pendente": pessoa("Caio Exemplo"),
  "70-configuracoes": async (page) => {
    await page.goto("/configuracoes");
    await expect(page.getByText("7 cópias diárias")).toBeVisible();
  },
  "71-configuracoes-atencao": async (page, api) => {
    Object.assign(api.conta, { celular: false, recuperacao: 0 });
    api.copia = { ultima: daqui(-3), guardadas: 4, bytes: 48_234_496, falha: { quando: daqui(-0.2), causa: { erro: "falta espaço em disco", acao: "Libere espaço no servidor.", detalhe: "" } } };
    await page.goto("/configuracoes");
    await expect(page.getByText("Falta espaço em disco.")).toBeVisible();
  },
  "72-configuracoes-gestor": async (page, api) => {
    api.papel = "gestor";
    Object.assign(api.conta, { celular_obrigatorio: true, recuperacao: 1 });
    await page.goto("/configuracoes");
    await expect(page.getByText("resta 1 código")).toBeVisible();
  },
  "72b-configuracoes-qualquer-rede": async (page, api) => {
    api.redes = redes();
    await page.goto("/configuracoes");
    await expect(page.getByText("Qualquer rede privada", { exact: true })).toBeVisible();
  },
  "72c-configuracoes-lista-ilegivel": async (page, api) => {
    api.rotas["GET /api/redes"] = () => [500, ILEGIVEL];
    await page.goto("/configuracoes");
    await expect(page.getByText("ugleproxy acesso liberar")).toBeVisible();
  },
  "73-nome-e-usuario": async (page) => abrir(page, "/configuracoes", "Editar nome e usuário"),
  "74-trocar-senha": async (page) => abrir(page, "/configuracoes", "Trocar senha"),
  "75-celular-opcoes": async (page) => abrir(page, "/configuracoes", "Mudar código no celular"),
  "76-celular-senha": celularAte("senha"),
  "77-celular-qr": celularAte("qr"),
  "78-celular-codigos": celularAte("codigos"),
  "79-copiar-agora": async (page) => abrir(page, "/configuracoes", "Copiar agora"),
  "80-fechar-mesmo-assim": async (page) => {
    await abrir(page, "/configuracoes", "Copiar agora");
    await page.getByLabel("Sua senha do painel").fill(SENHA);
    await page.keyboard.press("Escape");
    await expect(janela(page)).toHaveAccessibleName("Fechar mesmo assim?");
  },
  "82-redes": async (page) => abrir(page, "/configuracoes", MUDAR),
  "83-redes-vazia": async (page, api) => {
    api.redes = redes();
    await abrir(page, "/configuracoes", MUDAR);
  },
  "84-redes-primeira": async (page, api) => {
    api.redes = redes();
    await abrir(page, "/configuracoes", MUDAR);
    await page.getByRole("button", { name: "Incluir a rede 192.168.1.0/24" }).click();
  },
  "85-redes-ultima": async (page, api) => {
    api.redes = redes(["192.168.1.0/24", "Casa"]);
    await abrir(page, "/configuracoes", MUDAR);
    await page.getByRole("button", { name: "Remover 192.168.1.0/24" }).click();
  },
  "86-redes-erro-no-item": async (page, api) => {
    api.rotas["PUT /api/redes"] = () => [422, { ...PUBLICO, item: 2 }];
    await abrir(page, "/configuracoes", MUDAR);
    await page.getByLabel("IP ou rede").fill("8.8.8.8");
    await page.getByRole("button", { name: "Salvar" }).click();
    await expect(page.getByText("Esse endereço é público")).toBeVisible();
  },
  "87-redes-cheia": async (page, api) => {
    api.redes = redes(...Array.from({ length: 50 }, (_, i): [string, string] => [`fd00:1234:5678:${(i + 0x1000).toString(16)}::/64`, i % 3 ? "" : "Escritório do segundo andar, com um nome comprido para caber em uma linha só"]));
    await abrir(page, "/configuracoes", MUDAR);
  },
  "88-redes-vai-trancar": async (page, api) => {
    api.rotas["PUT /api/redes"] = () => TRANCA;
    await abrir(page, "/configuracoes", MUDAR);
    await page.getByRole("button", { name: "Remover 192.168.1.0/24" }).click();
    await page.getByRole("button", { name: "Salvar" }).click();
    await expect(janela(page)).toHaveAccessibleName("Você vai perder o acesso");
  },
  "89-sem-acesso": async (page, api) => {
    await trancar(page, api);
    await expect(titulo(page)).toHaveText("Este aparelho não abre mais o painel");
  },
  "90-redes-mudou": async (page, api) => {
    api.rotas["PUT /api/redes"] = () => [409, { erro: "a lista mudou enquanto você a editava", acao: "Abra de novo." }];
    await abrir(page, "/configuracoes", MUDAR);
    await page.getByRole("button", { name: "Remover 10.8.0.5" }).click();
    await page.getByRole("button", { name: "Salvar" }).click();
    await expect(page.getByText("A lista mudou enquanto")).toBeVisible();
  },
  "91-sem-resposta": async (page, api) => {
    await trancar(page, api, false);
    await expect(titulo(page)).toHaveText("O painel parou de responder");
  },
  "81-trocar-certificado": async (page, api) => {
    api.certificados = [certificado(2, "hello.exemplo.com.br", 60), certificado(9, "*.exemplo.com.br", 40)];
    await abrir(page, "/sites", "Editar hello.exemplo.com.br");
    await page.getByRole("button", { name: "Trocar certificado" }).click();
    await expect(janela(page).getByRole("radio")).toBeChecked();
  },
});
