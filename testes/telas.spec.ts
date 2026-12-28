import { execFileSync } from "node:child_process";
import { createHmac } from "node:crypto";
import { appendFileSync, readFileSync } from "node:fs";
import type { Page } from "@playwright/test";
import { type Api, andamentos, capturar, conectada, CODIGO_CONVITE as CODIGO, conta, emPausa, expect, foraDoAr, muitasVisitas, PERMISSAO, RECUPERACAO, resumo, semNada, semRolagemLateral, semSegredo, SENHA, semVisitas, site, test, titulo, janela, tresSites, visita } from "./simulada";

const TOKEN = "token-de-mentira-para-o-teste-0123456789";

test.describe("fluxos", () => {
  test("do primeiro acesso ao Painel e ao primeiro site", async ({ page, api }) => {
    api.inicio = { falta_senha: true, entrada: false, sessao: false };
    api.sites = [];
    api.resumo = semNada();
    await page.goto(`/#codigo=${CODIGO}`);
    await expect(titulo(page)).toHaveText("Crie sua conta");
    expect(page.url()).toBe("https://127.0.0.1:9443/");
    await semSegredo(page, CODIGO);

    await page.getByRole("button", { name: "Criar conta" }).click();
    await expect(page.getByText("Digite seu nome.")).toBeVisible();
    await expect(page.getByLabel("Seu nome")).toBeFocused();
    await page.getByLabel("Seu nome").fill("Dona");
    await page.getByLabel("Usuário").fill("do");
    await page.keyboard.press("Enter");
    await expect(page.getByText("Escolha um usuário com 3 caracteres ou mais.")).toBeVisible();
    await page.getByLabel("Usuário").fill("dona");
    await page.getByLabel("Crie uma senha").fill("curta");
    await page.getByRole("button", { name: "Criar conta" }).click();
    await expect(page.getByText("Faltam 7 para chegar a 12 caracteres.")).toBeVisible();
    await page.getByLabel("Crie uma senha").fill(SENHA);
    await page.getByLabel("Repita a senha").fill(SENHA + "x");
    await page.keyboard.press("Enter");
    await expect(page.getByText("As duas senhas estão diferentes.")).toBeVisible();
    await page.getByLabel("Repita a senha").fill(SENHA);
    await page.keyboard.press("Enter");

    // Ninguém é obrigado a publicar nada: o Painel abre vazio.
    await expect(titulo(page)).toHaveText("Pronto para começar");
    expect(new URL(page.url()).pathname).toBe("/");
    expect(api.pedidos.find((p) => p.rota === "POST /api/senha")!.corpo).toEqual({ codigo: CODIGO, nome: "Dona", usuario: "dona", senha: SENHA });
    await semSegredo(page, CODIGO, SENHA);
    api.resumo = resumo();
    await page.getByRole("button", { name: "Adicionar site" }).first().click();
    const janela = page.getByRole("dialog", { name: "Adicionar site" });
    await expect(janela.getByRole("heading")).toBeFocused();

    await page.getByLabel("Endereço do site").fill("https://Hello.exemplo.com.br/");
    await page.getByLabel("Onde ele está rodando").fill("https://192.0.2.20:3000");
    await page.getByLabel("Onde ele está rodando").blur();
    await expect(page.getByText("O destino respondeu em 12 ms.")).toBeVisible();
    await expect(page.getByText("Vai ser publicado como hello.exemplo.com.br.")).toBeVisible();
    await expect(page.getByText("O próximo passo é colar um token dela.")).toBeVisible();
    await page.getByRole("button", { name: "Continuar" }).click();

    await expect(page.getByRole("dialog", { name: "Conecte a conta da Cloudflare" })).toBeVisible();
    const campo = page.getByLabel("Token da Cloudflare");
    await expect(campo).toHaveAttribute("type", "password");
    await expect(campo).toHaveAttribute("autocomplete", "one-time-code");
    await expect(page.getByRole("link", { name: /página de tokens/ })).toHaveAttribute("rel", "noreferrer");
    await campo.fill(TOKEN);
    await page.getByRole("button", { name: "Conectar" }).click();

    // O que foi digitado continua lá e agora dá para escolher o certificado.
    await expect(page.getByText("Conta da Cloudflare conectada para exemplo.com.br.")).toBeVisible();
    expect(api.pedidos.find((p) => p.rota === "POST /api/tokens")!.corpo.token).toBe(TOKEN);
    await semSegredo(page, TOKEN);
    await expect(page.getByLabel("Só este site")).toBeChecked();
    await page.getByLabel("Todos os subdomínios").check();
    api.andamento = andamentos.meio;
    await page.getByRole("button", { name: "Publicar site" }).click();

    await expect(page.getByRole("dialog", { name: "Publicando hello.exemplo.com.br" })).toBeVisible();
    expect(api.pedidos.find((p) => p.rota === "POST /api/sites")!.corpo).toEqual({ endereco: "hello.exemplo.com.br", destino: "https://192.0.2.20:3000", certificado: "todos" });
    await expect(page.getByText("Em andamento")).toBeVisible();
    await api.emitir("/api/sites/1/etapas", "etapas", andamentos.noAr);
    await expect(page.getByRole("dialog", { name: "hello.exemplo.com.br está no ar" })).toBeVisible();
    await expect(page.getByRole("link", { name: /Abrir site/ })).toHaveAttribute("href", "https://hello.exemplo.com.br/");
    await page.keyboard.press("Escape");
    await expect(titulo(page)).toHaveText("Sites");
    await expect(titulo(page)).toBeFocused();
    await expect(page.locator(".site")).toHaveCount(1);

    await page.getByRole("link", { name: "Painel" }).click();
    await expect(titulo(page)).toHaveText("Tudo funcionando");
    await api.emitir("/api/visitas", "visita", visita(47, "/acabou-de-chegar"));
    await expect(page.locator(".visitas li").first()).toContainText("/acabou-de-chegar");
  });

  test("sem o código, explica e aceita o link colado", async ({ page, api }) => {
    api.inicio = { falta_senha: true, entrada: false, sessao: false };
    api.rotas["POST /api/senha"] = () => [403, { erro: "o código não vale mais ou está errado", acao: "Abra o link mais recente mostrado pelo servidor." }];
    await page.goto("/");
    await expect(titulo(page)).toHaveText("Abra o link da instalação");
    await page.getByLabel("Link ou código").fill("qualquer coisa");
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(page.getByText("Isso não parece o link")).toBeVisible();
    await page.getByLabel("Link ou código").fill(`https://192.0.2.5:9443/#codigo=${CODIGO}`);
    await page.getByRole("button", { name: "Continuar" }).click();
    await page.getByLabel("Seu nome").fill("Dona");
    await page.getByLabel("Usuário").fill("dona");
    await page.getByLabel("Crie uma senha").fill(SENHA);
    await page.getByLabel("Repita a senha").fill(SENHA);
    await page.getByRole("button", { name: "Criar conta" }).click();
    // Código recusado volta para o passo do código, com o motivo.
    await expect(page.getByText("Abra o link mais recente mostrado pelo servidor.")).toBeVisible();
    await expect(page.getByLabel("Link ou código")).toHaveValue("");
    await semSegredo(page, CODIGO, SENHA);
    // Um link novo aberto na mesma aba só muda o fragmento.
    await page.evaluate((c) => { location.hash = `codigo=${c}`; }, CODIGO);
    await expect(titulo(page)).toHaveText("Crie sua conta");
    expect(page.url()).not.toContain("#");
  });

  test("administrador sem senha não tranca as outras pessoas", async ({ page, api }) => {
    api.inicio = { falta_senha: true, entrada: true, sessao: false };
    await page.goto("/");
    await expect(titulo(page)).toHaveText("Entrar no painel");
    await page.getByRole("button", { name: "Entrar" }).click();
    await expect(page.getByText("Digite o usuário.")).toBeVisible();
    await expect(page.getByLabel("Usuário")).toBeFocused();
    await page.evaluate((c) => { location.hash = `codigo=${c}`; }, CODIGO);
    await expect(titulo(page)).toHaveText("Crie sua conta");
  });

  test("quem esqueceu a senha volta pela mesma aba, com outra pessoa ativa", async ({ page, api }) => {
    api.inicio = { falta_senha: false, entrada: true, sessao: false };
    await page.goto("/");
    await page.getByText("Esqueci a senha").click();
    await expect(page.getByText("#codigo=CODIGO")).toBeVisible();
    // A senha é redefinida no servidor com a entrada já aberta, e o link só muda o fragmento.
    api.inicio = { falta_senha: true, entrada: true, sessao: false };
    await page.evaluate((c) => { location.hash = `codigo=${c}`; }, CODIGO);
    await expect(titulo(page)).toHaveText("Crie sua conta");
    await semSegredo(page, CODIGO);
  });

  test("usuário de outra pessoa no primeiro acesso não perde o código", async ({ page, api }) => {
    api.inicio = { falta_senha: true, entrada: true, sessao: false };
    api.rotas["POST /api/senha"] = () => [409, { erro: "esse usuário já existe", acao: "Escolha outro." }];
    await page.goto(`/#codigo=${CODIGO}`);
    await page.getByLabel("Seu nome").fill("Dona");
    await page.getByLabel("Usuário").fill("maria");
    await page.getByLabel("Crie uma senha").fill(SENHA);
    await page.getByLabel("Repita a senha").fill(SENHA);
    await page.getByRole("button", { name: "Criar conta" }).click();
    await expect(page.getByText("Esse usuário já existe.")).toBeVisible();
    await expect(page.getByLabel("Usuário")).toHaveValue("maria");
  });

  test("quem tem código no celular entra em duas etapas", async ({ page, api }) => {
    api.inicio.sessao = false;
    api.rotas["POST /api/entrar"] = () => [200, { sessao: false, falta_codigo: true }];
    const senha = async () => {
      await page.getByLabel("Usuário").fill("dona");
      await page.getByLabel("Senha").fill(SENHA);
      await page.keyboard.press("Enter");
      await expect(titulo(page)).toHaveText("Digite o código do celular");
    };
    await page.goto("/");
    await senha();
    await expect(titulo(page)).toBeFocused();
    await semSegredo(page, SENHA);
    await page.getByRole("button", { name: "Entrar" }).click();
    await expect(page.getByText("Digite o código.")).toBeVisible();
    api.rotas["POST /api/entrar/codigo"] = () => [403, { erro: "o código está errado ou já foi usado", acao: "Espere o próximo código no aplicativo e tente de novo." }];
    await page.getByLabel("Código").fill("000000");
    await page.keyboard.press("Enter");
    await expect(page.getByText("O código está errado ou já foi usado.")).toBeVisible();
    // Passaram os 5 minutos: volta para a senha, com o motivo.
    api.rotas["POST /api/entrar/codigo"] = () => [401, { erro: "o tempo para digitar o código acabou", acao: "Entre de novo com o usuário e a senha." }];
    await page.keyboard.press("Enter");
    await expect(page.getByText("O tempo para digitar o código acabou.")).toBeVisible();
    await senha();
    delete api.rotas["POST /api/entrar/codigo"];
    await page.getByLabel("Código").fill("492 039");
    await page.keyboard.press("Enter");
    await expect(titulo(page)).toHaveText("Tudo funcionando");
    expect(api.pedidos.findLast((p) => p.rota === "POST /api/entrar/codigo")!.corpo).toEqual({ codigo: "492 039" });
  });

  test("token recusado mostra a causa, esvazia o campo e aceita outro", async ({ page, api }) => {
    api.rotas["POST /api/tokens"] = () => [422, { erro: "falta permissão no token", acao: "Na Cloudflare, dê a ele Zona > Zona > Ler e Zona > DNS > Editar." }];
    await preencherNovo(page);
    await page.getByRole("button", { name: "Continuar" }).click();
    await page.getByLabel("Token da Cloudflare").fill(TOKEN);
    await page.getByRole("button", { name: "Conectar" }).click();
    await expect(page.getByRole("alert").filter({ hasText: "Falta permissão no token." })).toContainText("Zona > DNS > Editar");
    await expect(page.getByLabel("Token da Cloudflare")).toHaveValue("");
    await expect(page.getByLabel("Token da Cloudflare")).toBeFocused();
    await semSegredo(page, TOKEN);
    expect(api.pedidos.some((p) => p.rota === "POST /api/sites")).toBe(false);

    // Token aceito e publicação recusada: não pede o token de novo.
    delete api.rotas["POST /api/tokens"];
    api.rotas["POST /api/sites"] = () => [409, { erro: "esse endereço já está cadastrado", acao: "Edite o site que já existe." }];
    await page.getByLabel("Token da Cloudflare").fill(TOKEN);
    await page.keyboard.press("Enter");
    await expect(page.getByText("Conta da Cloudflare conectada para exemplo.com.br.")).toBeVisible();
    await page.getByRole("button", { name: "Publicar site" }).click();
    await expect(page.getByText("Esse endereço já está cadastrado.")).toBeVisible();
    await expect(page.getByLabel("Token da Cloudflare")).toHaveCount(0);
    await semSegredo(page, TOKEN);
  });

  test("destino fora do ar avisa e deixa continuar", async ({ page, api }) => {
    api.rotas["POST /api/destino/testar"] = () => [200, { endereco: "hello.exemplo.com.br", destino: "http://192.0.2.20:3000", ok: false, ms: 2, motivo: "conexão recusada", cert_proprio: false, sem_criptografia: true }];
    api.zona = conectada();
    api.andamento = andamentos.dns;
    await preencherNovo(page, "192.0.2.20:3000");
    // Direto do campo, sem ter visto o aviso: o primeiro envio só mostra.
    await page.keyboard.press("Enter");
    await expect(page.getByText("O destino não respondeu. Conexão recusada.")).toBeVisible();
    await expect(page.getByText("Sem criptografia até o destino.")).toBeVisible();
    await expect(page.getByRole("link", { name: /termos da Let's Encrypt/ })).toBeVisible();
    expect(api.pedidos.some((p) => p.rota === "POST /api/sites")).toBe(false);
    api.rotas["POST /api/sites"] = () => {
      api.sites = [site(1, "hello.exemplo.com.br", { destino: { url: "http://192.0.2.20:3000", situacao: "fora_do_ar", causa: foraDoAr, sem_criptografia: true } })];
      return [202, { id: 1, aviso: null }];
    };
    await page.getByRole("button", { name: "Publicar mesmo assim" }).click();
    await expect(janela(page)).toHaveAccessibleName("Publicado, destino fora do ar");
    await expect(janela(page).getByText("O destino não respondeu: conexão recusada.")).toBeVisible();
    await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
    await page.getByRole("button", { name: "Copiar valor" }).click();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("203.0.113.9");
  });

  test("campo inválido mostra o erro no campo certo", async ({ page, api }) => {
    const erro = { erro: "falta o domínio", acao: "Digite o nome completo, como app.exemplo.com.br." };
    api.rotas["GET /api/zona"] = () => [422, erro];
    api.rotas["POST /api/destino/testar"] = () => [422, erro];
    await preencherNovo(page);
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(page.getByLabel("Endereço do site")).toHaveAttribute("aria-invalid", "true");
    await expect(page.getByLabel("Endereço do site")).toBeFocused();
    await expect(page.getByLabel("Onde ele está rodando")).not.toHaveAttribute("aria-invalid");
    delete api.rotas["GET /api/zona"];
    api.zona = { ...api.zona, endereco: "app.exemplo.com.br" };
    api.rotas["POST /api/destino/testar"] = () => [422, { erro: "a porta 0 não existe", acao: "Use uma porta de 1 a 65535." }];
    await page.getByLabel("Endereço do site").fill("app.exemplo.com.br");
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(page.getByLabel("Onde ele está rodando")).toHaveAttribute("aria-invalid", "true");
    await expect(page.getByLabel("Onde ele está rodando")).toHaveAccessibleDescription(/A porta 0 não existe/);
    await expect(page.getByLabel("Endereço do site")).not.toHaveAttribute("aria-invalid");
  });

  test("remover pede confirmação com o nome do site", async ({ page, api }) => {
    api.rotas["DELETE /api/sites/2"] = () => {
      api.sites = api.sites.map((s) => (s.id === 2 ? { ...s, operacao: "remover" } : s));
      setTimeout(() => { api.sites = api.sites.filter((s) => s.id !== 2); }, 1500);
      return [202, { id: 2 }];
    };
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar blog.exemplo.com.br" }).click();
    await page.getByRole("button", { name: "Remover site" }).click();
    const pergunta = page.getByRole("dialog", { name: "Remover blog.exemplo.com.br?" });
    await expect(pergunta).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(pergunta).toBeHidden();
    await expect(page.getByRole("button", { name: "Editar blog.exemplo.com.br" })).toBeFocused();
    expect(api.pedidos.some((p) => p.rota.startsWith("DELETE"))).toBe(false);
    await page.keyboard.press("Enter");
    await page.getByRole("button", { name: "Remover site" }).click();
    await pergunta.getByRole("button", { name: "Remover site" }).click();
    await expect(page.locator(".site").getByText("Removendo")).toBeVisible();
    await expect(page.locator(".site")).toHaveCount(2);
    await expect(page.getByText("blog.exemplo.com.br")).toHaveCount(0);
  });

  test("pausar pergunta antes e continuar não", async ({ page, api }) => {
    api.papel = "gestor";
    const mudar = (mais: Partial<typeof api.sites[0]>, depois: typeof api.sites[0]) => {
      api.sites[0] = { ...api.sites[0]!, ...mais };
      setTimeout(() => { api.sites[0] = depois; }, 1200);
      return [202, { id: 1 }] as [number, unknown];
    };
    api.rotas["POST /api/sites/1/pausar"] = () => mudar({ operacao: "pausar" }, emPausa(1, "hello.exemplo.com.br"));
    api.rotas["POST /api/sites/1/continuar"] = () => mudar({ operacao: "continuar" }, site(1, "hello.exemplo.com.br"));
    api.sites[1] = site(2, "blog.exemplo.com.br", { estado: "nao_publicado", causa: andamentos.falhou.causa });
    await page.goto("/sites");
    const linha = page.locator(".site").first();
    const [pausar, continuar] = [linha.getByRole("button", { name: "Pausar hello.exemplo.com.br", exact: true }), linha.getByRole("button", { name: "Continuar hello.exemplo.com.br", exact: true })];
    await expect(linha.getByRole("button", { name: "Editar hello.exemplo.com.br", exact: true })).toHaveAttribute("title", "Editar hello.exemplo.com.br");
    await expect(linha.getByRole("button", { name: "Editar hello.exemplo.com.br", exact: true })).toHaveText("");
    await expect(pausar).toHaveAttribute("title", "Pausar hello.exemplo.com.br");
    await expect(page.locator(".site").nth(1).getByRole("button", { name: /Pausar|Continuar/ })).toHaveCount(0);

    await pausar.click();
    const pergunta = page.getByRole("dialog", { name: "Pausar hello.exemplo.com.br?" });
    await expect(pergunta).toContainText("As configurações ficam guardadas");
    await pergunta.getByRole("button", { name: "Cancelar" }).click();
    await expect(pergunta).toBeHidden();
    await expect(pausar).toBeFocused();
    expect(api.quantos("POST /api/sites/1/pausar")).toBe(0);

    await page.keyboard.press("Enter");
    await pergunta.getByRole("button", { name: "Pausar site" }).click();
    await expect(linha.getByText("Pausando")).toBeVisible();
    await expect(linha.getByRole("button", { name: "Acompanhar hello.exemplo.com.br" })).toHaveText("Acompanhar");
    await expect(linha.getByText("Em pausa")).toBeVisible();
    await expect(linha.getByText("ninguém consegue abrir")).toBeVisible();
    // O botão é o mesmo o tempo todo: o foco não se perde.
    await expect(continuar).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(linha.getByText("Continuando")).toBeVisible();
    await expect(linha.getByText("destino respondeu em 12 ms")).toBeVisible();
    await expect(pausar).toBeFocused();
    expect([api.quantos("POST /api/sites/1/pausar"), api.quantos("POST /api/sites/1/continuar")]).toEqual([1, 1]);
  });

  test("falha ao pausar e ao continuar aparece junto do site", async ({ page, api }) => {
    const ocupado = { erro: "esse site já tem uma mudança em andamento", acao: "Espere ela terminar e tente de novo." };
    api.rotas["POST /api/sites/1/pausar"] = () => [409, ocupado];
    await page.goto("/sites");
    await page.getByRole("button", { name: "Pausar hello.exemplo.com.br" }).click();
    await janela(page).getByRole("button", { name: "Pausar site" }).click();
    await expect(janela(page).getByRole("alert")).toContainText("Esse site já tem uma mudança em andamento.");
    await janela(page).getByRole("button", { name: "Cancelar" }).click();
    // A pausa que o nginx recusou deixa o site no ar, com o motivo.
    api.sites = [emPausa(1, "hello.exemplo.com.br"), site(2, "blog.exemplo.com.br", { causa: andamentos.falhou.causa })];
    const soltar = api.segurar("POST /api/sites/1/continuar", [409, ocupado]);
    await page.reload();
    await expect(page.locator(".site").nth(1).getByRole("button", { name: "Pausar blog.exemplo.com.br" })).toBeVisible();
    const continuar = page.getByRole("button", { name: "Continuar hello.exemplo.com.br" });
    await continuar.dblclick();
    soltar();
    await expect(page.locator(".site").first().getByRole("alert")).toContainText("Esse site já tem uma mudança em andamento.");
    expect(api.quantos("POST /api/sites/1/continuar")).toBe(1);
  });

  test("site em pausa não mostra os avisos do destino", async ({ page, api }) => {
    api.sites = [emPausa(1, "hello.exemplo.com.br", { destino: { sem_criptografia: true } })];
    for (const [andamento, nome, texto] of [
      [andamentos.pausando, "Pausando hello.exemplo.com.br", "O site atende até a mudança terminar."],
      [andamentos.pausou, "hello.exemplo.com.br está em pausa", "Quem abrir vê um aviso. As configurações ficam guardadas."],
      [andamentos.mudouDestino, "hello.exemplo.com.br mudou de destino", "O destino novo vale quando o site sair da pausa."],
      [andamentos.noAr, "hello.exemplo.com.br está em pausa", "Quem abrir vê um aviso."],
    ] as const) {
      api.andamento = andamento;
      await page.goto("/sites");
      await expect(page.locator(".site")).not.toContainText("criptografia");
      await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
      await page.getByRole("button", { name: "Ver etapas e DNS" }).click();
      await expect(janela(page)).toHaveAccessibleName(nome);
      await expect(janela(page)).toContainText(texto);
    }
    api.sites = [site(1, "hello.exemplo.com.br")];
    api.andamento = andamentos.continuou;
    await page.goto("/sites");
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName("hello.exemplo.com.br está no ar");
  });

  test("gestor muda o destino e não vê remover nem certificado", async ({ page, api }) => {
    api.papel = "gestor";
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar blog.exemplo.com.br" }).click();
    await expect(janela(page).getByRole("button", { name: "Ver etapas e DNS" })).toBeVisible();
    await expect(janela(page).getByRole("button", { name: /Remover|token|certificado/ })).toHaveCount(0);
  });

  test("leitura só vê Painel, Tráfego e Configurações e não pede a lista de sites", async ({ page, api }) => {
    api.papel = "leitura";
    api.resumo = semVisitas();
    await page.goto("/sites");
    await expect(titulo(page)).toHaveText("Tudo funcionando");
    await expect(page.getByText("Nenhum hit nas últimas 24 horas.")).toBeVisible();
    await expect(page.getByRole("main").or(page.getByRole("navigation")).getByText(/^(Sites|Adicionar site|Usuários|Certificados)$/)).toHaveCount(0);
    api.resumo = semNada();
    await page.goto("/certificados");
    await expect(titulo(page)).toHaveText("Pronto para começar");
    await expect(page.getByText("Quando um administrador liberar um site para você")).toBeVisible();
    await expect(page.getByRole("main").or(page.getByRole("navigation")).getByText(/^(Sites|Adicionar site|Usuários|Certificados)$/)).toHaveCount(0);
    await page.getByRole("link", { name: "Tráfego" }).click();
    await expect(titulo(page)).toHaveText("Tráfego");
    expect(api.pedidos.some((p) => p.rota.includes("/api/sites"))).toBe(false);
  });

  test("editar muda o destino e trocar token não guarda nada", async ({ page, api }) => {
    api.sites[0] = site(1, "hello.exemplo.com.br", { estado: "nao_publicado", causa: andamentos.falhou.causa, trocar_token: true, certificado: null });
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar arquivos.exemplo.com.br" }).click();
    await page.getByLabel("Onde ele está rodando").fill("https://192.0.2.20:3000");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("dialog")).toBeHidden();
    expect(api.pedidos.find((p) => p.rota === "PUT /api/sites/3")!.corpo).toEqual({ destino: "https://192.0.2.20:3000" });

    await page.getByRole("button", { name: "Trocar token" }).click();
    await page.getByLabel("Token da Cloudflare").fill(TOKEN);
    await page.keyboard.press("Enter");
    await expect(page.getByRole("dialog", { name: "Token trocado" })).toBeVisible();
    expect(api.pedidos.find((p) => p.rota === "PUT /api/tokens/3")!.corpo).toEqual({ token: TOKEN });
    await semSegredo(page, TOKEN);
    await page.getByRole("button", { name: "Publicar agora" }).click();
    // Publicação que falha oferece outra, e o acompanhamento recomeça.
    api.andamento = andamentos.falhou;
    await acompanhar(page);
    await expect(page.getByText("Falhou")).toBeVisible();
    api.andamento = andamentos.meio;
    await janela(page).getByRole("button", { name: "Tentar de novo" }).click();
    await expect(janela(page)).toHaveAccessibleName("Publicando hello.exemplo.com.br");
    expect(api.pedidos.some((p) => p.rota === "POST /api/sites/1/publicar")).toBe(true);
  });

  test("sessão vencida volta para a mesma janela com o que foi digitado", async ({ page, api }) => {
    await preencherNovo(page);
    await page.keyboard.press("Tab");
    await expect(page.getByText("O destino respondeu")).toBeVisible();
    api.inicio.sessao = false;
    await page.getByLabel("Endereço do site").fill("outro.exemplo.com.br");
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(titulo(page)).toHaveText("Entre de novo para continuar");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await page.getByLabel("Usuário").fill("admin");
    await page.getByLabel("Senha").fill(SENHA);
    await page.keyboard.press("Enter");
    expect(api.pedidos.find((p) => p.rota === "POST /api/entrar")!.corpo).toEqual({ usuario: "admin", senha: SENHA });
    await expect(janela(page)).toHaveAccessibleName("Adicionar site");
    await expect(page.getByLabel("Endereço do site")).toHaveValue("outro.exemplo.com.br");
    // Fechar guarda o que foi digitado, sem perguntar.
    await page.keyboard.press("Escape");
    await expect(janela(page)).toHaveCount(0);
    await page.getByRole("button", { name: "Adicionar site" }).click();
    await expect(page.getByLabel("Endereço do site")).toHaveValue("outro.exemplo.com.br");
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Sair" }).click();
    await expect(titulo(page)).toHaveText("Entrar no painel");
  });

  test("sessão vencida com o andamento aberto volta para a lista, sem janela vazia", async ({ page, api }) => {
    api.zona = conectada();
    api.andamento = andamentos.meio;
    await preencherNovo(page);
    await page.keyboard.press("Tab");
    await page.getByRole("button", { name: "Publicar site" }).click();
    await expect(page.getByText("Em andamento")).toBeVisible();
    api.inicio.sessao = false;
    await page.evaluate(() => (window as any).fluxos["/api/sites/1/etapas"].emitir("sessao", {}));
    await page.getByLabel("Usuário").fill("admin");
    await page.getByLabel("Senha").fill(SENHA);
    await page.keyboard.press("Enter");
    await expect(titulo(page)).toHaveText("Sites");
    await expect(page.locator(".site")).toHaveCount(1);
    await expect(janela(page)).toHaveCount(0);
  });

  for (const papel of ["administrador", "gestor"] as const) {
    test(`${papel} sabe que o certificado aproveitado foi enviado e o navegador avisa`, async ({ page, api }) => {
      api.papel = papel;
      const preencher = async (mais: object) => {
        api.zona = { ...conectada(papel), coberto: true, escolhas: [], ...mais };
        await preencherNovo(page);
        await page.keyboard.press("Tab");
        await expect(janela(page).getByText("Um certificado que já existe atende este endereço.")).toBeVisible();
      };
      const naoRenova = janela(page).getByText("Ele foi enviado à mão e não renova sozinho.");
      const avisa = janela(page).getByText("o navegador vai mostrar um aviso de segurança");
      await preencher({ nao_renova: true, navegador_avisa: true });
      await expect(naoRenova).toBeVisible();
      await expect(avisa).toBeVisible();
      await page.reload();
      await preencher({ nao_renova: true });
      await expect(naoRenova).toBeVisible();
      await expect(avisa).toHaveCount(0);
      await page.reload();
      await preencher({});
      await expect(naoRenova).toHaveCount(0);
    });
  }

  test("token aceito depois de trocar o endereço não vale para o novo", async ({ page, api }) => {
    const soltar = api.segurar("POST /api/tokens", [200, { id: 3, nome: "", zonas: ["exemplo.com.br"], criado: new Date().toISOString() }]);
    await preencherNovo(page);
    await page.getByRole("button", { name: "Continuar" }).click();
    await page.getByLabel("Token da Cloudflare").fill(TOKEN);
    await page.keyboard.press("Enter");
    await expect.poll(() => api.quantos("POST /api/tokens")).toBe(1);
    await page.getByRole("button", { name: "Voltar" }).click();
    await page.getByLabel("Endereço do site").fill("app.exemplo.net");
    const perguntas = api.quantos("GET /api/zona");
    soltar();
    await page.waitForTimeout(300);
    expect(api.quantos("GET /api/zona")).toBe(perguntas);
    await expect(page.getByText("Conta da Cloudflare conectada")).toHaveCount(0);
  });

  test("convite: Voltar durante a confirmação não esconde os códigos de recuperação", async ({ page, api }) => {
    await aceitarConvite(page);
    const soltar = api.segurar("POST /api/convite/confirmar", [200, { sessao: true, recuperacao: RECUPERACAO }]);
    await page.getByLabel("Código").fill("492039");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("button", { name: "Conferindo" })).toBeVisible();
    await page.getByRole("button", { name: "Voltar" }).click({ force: true });
    soltar();
    await expect(titulo(page)).toHaveText("Guarde estes códigos");
    await expect(page.getByText(RECUPERACAO[0]!)).toBeVisible();
  });

  test("rascunho de site some quando entra outra pessoa", async ({ page, api }) => {
    await preencherNovo(page);
    api.inicio.sessao = false;
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(titulo(page)).toHaveText("Entre de novo para continuar");
    api.conta = conta(2, "Bia Exemplo");
    await page.getByLabel("Usuário").fill("bia");
    await page.getByLabel("Senha").fill(SENHA);
    await page.keyboard.press("Enter");
    await expect(titulo(page)).toHaveText("Sites");
    await expect(janela(page)).toHaveCount(0);
    await page.getByRole("button", { name: "Adicionar site" }).click();
    await expect(page.getByLabel("Endereço do site")).toHaveValue("");
    await expect(page.getByLabel("Onde ele está rodando")).toHaveValue("");
  });

  test("fluxo que recusa por sessão vencida abre a entrada", async ({ page, api }) => {
    await page.goto("/");
    await expect(page.locator(".visitas li")).toHaveCount(5);
    api.inicio.sessao = false;
    await page.evaluate(() => (window as any).fluxos["/api/visitas"].recusar());
    await expect(titulo(page)).toHaveText("Entre de novo para continuar");
    expect(new URL(page.url()).pathname).toBe("/");
  });

  test("painel fora do ar mantém os últimos dados e avisa", async ({ page, api }) => {
    await page.clock.install();
    await page.goto("/");
    await expect(titulo(page)).toHaveText("Tudo funcionando");
    await expect(page.locator(".visitas li")).toHaveCount(5);
    api.fora = true;
    await api.derrubar("/api/visitas");
    await page.clock.runFor(16_000);
    await expect(page.getByText("O painel não está respondendo.")).toBeVisible();
    await expect(titulo(page)).toHaveText("Sem notícias do painel");
    await expect(page.getByText(/Os dados abaixo são das \d\d:\d\d/)).toBeVisible();
    await expect(page.getByText("Sem contato com o painel. Reconectando.")).toBeVisible();
    await expect(page.locator(".visitas li")).toHaveCount(5);
    await expect(page.getByText("12.480").first()).toBeVisible();
    api.fora = false;
    await page.clock.runFor(16_000);
    await expect(page.getByText("O painel não está respondendo.")).toBeHidden();
    await api.voltar("/api/visitas");
    await expect(page.getByText("Reconectando")).toHaveCount(0);
    await expect(titulo(page)).toHaveText("Tudo funcionando");
  });

  test("pausar congela a lista e continuar mostra as novas", async ({ page, api }) => {
    await page.goto("/");
    await page.getByRole("button", { name: "Pausar" }).click();
    await api.emitir("/api/visitas", "visita", visita(47, "/durante-a-pausa"));
    await expect(page.getByText("/durante-a-pausa")).toHaveCount(0);
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(page.locator(".visitas li").first()).toContainText("/durante-a-pausa");
    // Reconectar manda a lista de novo: ela troca, não soma.
    await api.emitir("/api/visitas", "recentes", [visita(47, "/durante-a-pausa")]);
    await expect(page.locator(".visitas li")).toHaveCount(1);
  });

  test("barras por hora andam com as setas e têm tabela", async ({ page, api: _ }) => {
    await page.goto("/");
    const barras = page.locator(".barras button");
    await expect(page.getByText(/Pico de 980 às/)).toBeVisible();
    await barras.last().focus();
    await expect(page.locator(".horas .topo-painel")).toContainText("390 às");
    await page.keyboard.press("ArrowLeft");
    await expect(barras.nth(22)).toBeFocused();
    await expect(page.locator(".horas .topo-painel")).toContainText("520 às");
    await page.getByText("Ver em tabela").click();
    await expect(page.locator(".horas tbody tr")).toHaveCount(24);
  });

  test("tema segue o sistema até a pessoa escolher, sem piscar o errado", async ({ page, api: _, colorScheme }) => {
    const fundo = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
    const cores = { light: "rgb(238, 242, 241)", dark: "rgb(14, 19, 21)" };
    const outro = colorScheme === "dark" ? "light" : "dark";
    const botao = (nome: string) => page.getByRole("group", { name: "Tema" }).getByRole("button", { name: nome });
    await page.goto("/");
    await expect(botao("Igual ao computador")).toHaveAttribute("aria-pressed", "true");
    expect(await fundo()).toBe(cores[colorScheme as "light"]);
    await page.emulateMedia({ colorScheme: outro });
    expect(await fundo()).toBe(cores[outro]);
    await page.emulateMedia({ colorScheme });
    await botao(outro === "dark" ? "Tema escuro" : "Tema claro").click();
    await expect(botao("Igual ao computador")).toHaveAttribute("aria-pressed", "false");
    expect(await fundo()).toBe(cores[outro]);
    // O tema certo já vale antes de o programa das telas chegar.
    await page.route("**/assets/*.js", (r) => r.abort());
    await page.reload();
    expect(await fundo()).toBe(cores[outro]);
    expect(await page.evaluate(() => ({ ...localStorage }))).toEqual({ tema: outro });
    // O computador volta a mandar.
    await page.unroute("**/assets/*.js");
    await page.reload();
    await botao("Igual ao computador").click();
    expect(await fundo()).toBe(cores[colorScheme as "light"]);
    expect(await page.evaluate(() => ({ ...localStorage }))).toEqual({});
  });

  test("redução de movimento tira os pontos", async ({ page, api }) => {
    await page.goto("/");
    await expect(page.locator(".destino")).toHaveCount(3);
    await api.emitir("/api/visitas", "visita", visita(47, "/"));
    await expect(page.locator(".ponto")).toBeVisible();
    await page.emulateMedia({ reducedMotion: "reduce" });
    await expect(page.locator(".ponto")).toBeHidden();
  });
});

test.describe("ataques", () => {
  test("caminho e nome hostis aparecem como texto", async ({ page, api }) => {
    const mau = `<script>window.invadido=1</script><img src=x onerror="window.invadido=1">`;
    api.visitas = [visita(46, `/${mau}`, { site: mau }), visita(45, "/\u202Egpj.exe\u2066\u200B"), visita(44, "/" + "a".repeat(600)), visita(43, "/" + "مرحبا".repeat(80))];
    api.sites = [site(1, mau, { url: "javascript:window.invadido=1", causa: { erro: mau, acao: mau, detalhe: mau + "x".repeat(900) } }), site(2, "a".repeat(63) + "." + "b".repeat(63) + ".com.br")];
    api.resumo = resumo({ sites: [{ site: mau, total: 5 }, { site: "c".repeat(200), total: 1 }], geral: { estado: "atencao", em_pausa: 0, problemas: [{ tipo: "destino", site_id: 1, endereco: mau, causa: { erro: mau, acao: mau, detalhe: mau }, enviar_novo: 0 }] } });
    await page.goto("/");
    await expect(page.locator(".visitas li").first()).toContainText("/<script>window.invadido=1</script><img src=x");
    await expect(page.locator(".visitas li").nth(1)).toContainText("/[U+202E]gpj.exe[U+2066][U+200B]");
    await semRolagemLateral(page);
    await page.goto("/sites");
    await expect(page.locator(".site").first()).toContainText("<script>window.invadido=1</script>");
    await semRolagemLateral(page);
    await page.locator(".site").first().getByRole("button").first().click();
    await semRolagemLateral(page);
    await page.getByRole("button", { name: "Ver etapas e DNS" }).click();
    await expect(janela(page)).toHaveAccessibleName(/está no ar/);
    // Endereço que não é https no próprio site não vira link.
    await expect(page.getByRole("link", { name: /Abrir site/ })).toHaveCount(0);
    await semRolagemLateral(page);
    expect(await page.evaluate(() => (window as any).invadido)).toBeUndefined();
    expect(await page.locator("main script, main img").count()).toBe(0);
  });

  test("a política recusa script na página e data:", async ({ page, api: _, erros }) => {
    await page.goto("/");
    await expect(titulo(page)).toBeVisible();
    const violou = await page.evaluate(async () => {
      const s = document.createElement("script");
      s.textContent = "window.invadido = 1";
      document.body.append(s);
      const i = document.createElement("img");
      i.src = "data:image/gif;base64,R0lGODlhAQABAAAAACw=";
      document.body.append(i);
      await new Promise((r) => setTimeout(r, 200));
      const w = window as any;
      return { invadido: w.invadido, quantas: w.violacoes.splice(0).length };
    });
    expect(violou.invadido).toBeUndefined();
    expect(violou.quantas).toBeGreaterThanOrEqual(2);
    // Prova que a guarda dos outros testes vê uma violação.
    expect(erros.splice(0).join()).toContain("Content Security Policy");
  });
});

test.describe("revisão", () => {
  const ERRO: [number, unknown] = [500, { erro: "o painel não conseguiu atender o pedido", acao: "Tente de novo. Se continuar, veja o log do painel no servidor." }];

  test("andamento sem dados mostra a causa e tenta de novo", async ({ page, api }) => {
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
    api.rotas["GET /api/sites"] = () => ERRO;
    api.rotas["GET /api/sites/1/etapas"] = () => ERRO;
    await page.getByRole("button", { name: "Ver etapas e DNS" }).click();
    await expect(janela(page)).toHaveAccessibleName("Não deu para abrir o andamento");
    await expect(janela(page).getByText("veja o log do painel no servidor")).toBeVisible();
    await expect(janela(page).locator(".osso")).toHaveCount(0);
    // Só o canal falhando: sem esqueleto e com saída.
    delete api.rotas["GET /api/sites"];
    await page.getByRole("button", { name: "Tentar de novo" }).click();
    await expect(page.getByText("O acompanhamento não respondeu.")).toBeVisible();
    await expect(janela(page).locator(".osso")).toHaveCount(0);
    delete api.rotas["GET /api/sites/1/etapas"];
    await page.getByRole("button", { name: "Tentar de novo" }).click();
    await expect(janela(page)).toHaveAccessibleName("hello.exemplo.com.br está no ar");
  });

  test("fechar durante a espera não publica nem navega", async ({ page, api }) => {
    const respostas = () => page.waitForTimeout(300);
    const abrir = page.getByRole("button", { name: "Adicionar site" }).first();
    const fechar = () => page.keyboard.press("Escape");
    // Voltar com o token ainda em conferência: a conta fica conectada, mas nada é publicado.
    let soltar = api.segurar("POST /api/tokens", [200, { id: 3, nome: "", zonas: ["exemplo.com.br"], criado: new Date().toISOString() }]);
    await preencherNovo(page);
    await page.getByRole("button", { name: "Continuar" }).click();
    await page.getByLabel("Token da Cloudflare").fill(TOKEN);
    await page.keyboard.press("Enter");
    await expect.poll(() => api.quantos("POST /api/tokens")).toBe(1);
    await page.getByRole("button", { name: "Voltar" }).click();
    soltar();
    await respostas();
    await expect(janela(page)).toHaveAccessibleName("Adicionar site");
    // Com a zona ainda sem resposta.
    await fechar();
    await abrir.click();
    soltar = api.segurar("GET /api/zona", [200, conectada()]);
    await page.getByRole("button", { name: "Continuar" }).click();
    await fechar();
    soltar();
    await respostas();
    await expect(janela(page)).toHaveCount(0);
    expect(api.quantos("POST /api/sites")).toBe(0);
    // Depois de pedir a publicação, a partir do Painel: fica no Painel.
    api.zona = conectada();
    delete api.rotas["GET /api/zona"];
    await page.getByRole("link", { name: "Painel" }).click();
    await abrir.click();
    await page.getByLabel("Endereço do site").focus();
    await page.keyboard.press("Tab");
    await expect(page.getByLabel("Só este site")).toBeVisible();
    soltar = api.segurar("POST /api/sites", [202, { id: 1, aviso: null }]);
    await page.getByRole("button", { name: "Publicar site" }).click();
    await expect.poll(() => api.quantos("POST /api/sites")).toBe(1);
    await fechar();
    soltar();
    await respostas();
    await expect(page).toHaveURL("/");
    await expect(janela(page)).toHaveCount(0);
    // Editar: Cancelar e Escape com o destino ainda em teste. O campo mudado pede confirmação.
    for (const sair of [() => page.getByRole("button", { name: "Cancelar" }).click(), fechar]) {
      await page.goto("/sites");
      await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
      soltar = api.segurar("POST /api/destino/testar", [200, { endereco: "hello.exemplo.com.br", destino: "https://192.0.2.99:3000", ok: true, ms: 1, motivo: "", cert_proprio: false, sem_criptografia: false }]);
      await page.getByLabel("Onde ele está rodando").fill("https://192.0.2.99:3000");
      await page.keyboard.press("Enter");
      await sair();
      await page.getByRole("button", { name: "Fechar e perder" }).click();
      await expect(page.getByRole("dialog")).toBeHidden();
      soltar();
      await respostas();
    }
    expect(api.quantos("PUT /api/sites/1")).toBe(0);
  });

  test("site aceito depois de fechar limpa o rascunho, mas não um novo", async ({ page, api }) => {
    const endereco = page.getByLabel("Endereço do site");
    const adicionar = page.getByRole("button", { name: "Adicionar site" }).first();
    api.zona = conectada();
    for (const novo of ["", "outro.exemplo.com.br"]) {
      const soltar = api.segurar("POST /api/sites", [202, { id: 1, aviso: null }]);
      const antes = api.quantos("POST /api/sites");
      await preencherNovo(page);
      await page.keyboard.press("Tab");
      await page.getByRole("button", { name: "Publicar site" }).click();
      await expect.poll(() => api.quantos("POST /api/sites")).toBe(antes + 1);
      await page.keyboard.press("Escape");
      await adicionar.click();
      await expect(endereco).toHaveValue("hello.exemplo.com.br");
      if (novo) await endereco.fill(novo);
      const listas = api.quantos("GET /api/sites");
      soltar();
      // A lista atrás busca o site novo na hora.
      await expect.poll(() => api.quantos("GET /api/sites")).toBeGreaterThan(listas);
      await expect(endereco).toHaveValue(novo);
      await expect(janela(page)).toHaveAccessibleName("Adicionar site");
    }
  });

  test("resposta atrasada de uma janela não fecha a seguinte", async ({ page, api }) => {
    await page.goto("/sites");
    const editar = page.getByRole("button", { name: "Editar hello.exemplo.com.br" });
    for (const rota of ["PUT /api/sites/1", "DELETE /api/sites/1"]) {
      const soltar = api.segurar(rota, [202, { id: 1 }]);
      await editar.click();
      if (rota.startsWith("PUT")) {
        await page.getByLabel("Onde ele está rodando").fill("https://192.0.2.21:3001");
        await page.keyboard.press("Enter");
      } else {
        await page.getByRole("button", { name: "Remover site" }).click();
        await page.getByRole("button", { name: "Remover site" }).click();
      }
      await expect.poll(() => api.quantos(rota)).toBe(1);
      await page.getByRole("button", { name: "Cancelar" }).click();
      if (rota.startsWith("PUT")) await page.getByRole("button", { name: "Fechar e perder" }).click();
      await editar.click();
      const campo = page.getByLabel("Onde ele está rodando");
      await campo.focus();
      soltar();
      await page.waitForTimeout(300);
      await expect(campo).toBeFocused();
      await page.keyboard.press("Escape");
      await expect(page.getByRole("dialog")).toBeHidden();
    }
  });

  test("dois cliques em Tentar de novo fazem um pedido só", async ({ page, api }) => {
    api.sites = [site(1, "hello.exemplo.com.br", { estado: "nao_publicado", certificado: null, causa: andamentos.falhou.causa })];
    api.andamento = andamentos.falhou;
    await page.goto("/sites");
    for (const [onde, vezes] of [[page.locator(".site"), 1], [janela(page), 2]] as const) {
      if (vezes === 2) await acompanhar(page);
      const soltar = api.segurar("POST /api/sites/1/publicar", [409, { erro: "esse site já tem uma mudança em andamento", acao: "Espere ela terminar e tente de novo." }]);
      const botao = onde.getByRole("button", { name: "Tentar de novo" });
      await botao.dblclick();
      await expect(onde.getByRole("button", { name: "Pedindo" })).toHaveAttribute("aria-disabled", "true");
      await onde.getByRole("button", { name: "Pedindo" }).click({ force: true });
      soltar();
      // Em Sites, o erro fica junto do site.
      await expect(onde.getByText("Esse site já tem uma mudança em andamento.")).toBeVisible();
      await expect(botao).toHaveAttribute("aria-disabled", "false");
      expect(api.quantos("POST /api/sites/1/publicar")).toBe(vezes);
    }
  });

  test("andamento: título e texto seguem a operação e o destino", async ({ page, api }) => {
    const fora = site(1, "hello.exemplo.com.br", { destino: { situacao: "fora_do_ar", causa: foraDoAr } });
    api.sites = [fora];
    api.andamento = andamentos.dns;
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName("Publicado, destino fora do ar");
    await expect(janela(page).locator(".abertura")).toHaveText("hello.exemplo.com.br só abre quando o destino responder e o DNS estiver criado.");
    await expect(page.getByText("Falta só o DNS")).toHaveCount(0);
    await expect(page.getByRole("link", { name: /Abrir site/ })).not.toHaveClass(/forte/);
    // O destino voltou depois da publicação: vale a medida de agora, não a etapa antiga.
    api.sites = [site(1, "hello.exemplo.com.br")];
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName("hello.exemplo.com.br está no ar");
    await expect(janela(page).locator(".abertura")).toHaveText("Falta só o DNS, para as pessoas chegarem até ele.");
    await expect(page.locator(".etapas li").first()).toContainText("Destino respondendo");

    api.andamento = andamentos.mudouDestino;
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName("hello.exemplo.com.br mudou de destino");
    await expect(janela(page).locator(".abertura")).toHaveText("Os hits agora vão para https://192.0.2.21:3000.");
    api.sites = [fora];
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName("Publicado, destino fora do ar");
    api.sites = [site(1, "hello.exemplo.com.br", { estado: "nao_publicado", certificado: null, causa: foraDoAr })];
    await acompanhar(page);
    await expect(janela(page).locator(".abertura")).toHaveText("O destino novo vale na próxima publicação.");
    api.sites = [site(1, "hello.exemplo.com.br")];
    api.andamento = { ...andamentos.mudouDestino, situacao: "andamento" };
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName("Mudando o destino de hello.exemplo.com.br");
    await expect(janela(page).locator(".abertura")).toHaveText("O destino atual atende até a mudança terminar.");
    api.andamento = { ...andamentos.mudouDestino, situacao: "falhou", causa: foraDoAr };
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName("O destino de hello.exemplo.com.br não mudou");
    // O destino antigo responde, mas a etapa é o teste do novo.
    const [destino, publicacao] = andamentos.mudouDestino.etapas;
    api.andamento = { ...api.andamento, etapas: [{ ...destino!, estado: "aviso", causa: foraDoAr }, { ...publicacao!, estado: "erro", causa: foraDoAr }] };
    await acompanhar(page);
    await expect(page.getByRole("status").filter({ hasText: "não mudou" })).toHaveCount(1);
    await expect(page.locator(".etapas li").first()).toContainText("Atenção");

    api.andamento = andamentos.removendo;
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName("Removendo hello.exemplo.com.br");
    await expect(janela(page)).not.toContainText(/certificado pode levar/i);
    api.andamento = { ...andamentos.removendo, situacao: "falhou", causa: foraDoAr };
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName("hello.exemplo.com.br não foi removido");
  });

  test("a falha não vira sucesso, nem com um evento que já vinha a caminho", async ({ page, api }) => {
    api.andamento = andamentos.meio;
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName("Publicando hello.exemplo.com.br");
    await api.emitir("/api/sites/1/etapas", "etapas", andamentos.falhou);
    await expect(janela(page)).toHaveAccessibleName("hello.exemplo.com.br não foi publicado");
    // O resultado é anunciado uma vez, em uma região só.
    await expect(page.getByRole("status").filter({ hasText: "não foi publicado" })).toHaveCount(1);
    await expect(page.getByRole("alert").filter({ hasText: "não aceitou o token" })).toHaveCount(0);
    // No mesmo instante, antes de a tela fechar o canal.
    await acompanhar(page);
    await expect(page.getByText("Em andamento")).toBeVisible();
    await page.evaluate(([falhou, meio]) => {
      const fluxo = (window as any).fluxos["/api/sites/1/etapas"];
      fluxo.emitir("etapas", falhou);
      fluxo.emitir("etapas", meio);
    }, [andamentos.falhou, andamentos.meio] as const);
    await expect(janela(page)).toHaveAccessibleName("hello.exemplo.com.br não foi publicado");
    await expect(page.getByText("está no ar")).toHaveCount(0);
  });

  test("conferir o DNS de novo", async ({ page, api }) => {
    const falta = andamentos.dns.etapas[3]!;
    api.andamento = andamentos.dns;
    api.rotas["POST /api/sites/1/dns"] = () => [200, falta];
    await acompanhar(page);
    const botao = page.getByRole("button", { name: "Conferir de novo" });
    await botao.click();
    await expect(page.getByRole("status").filter({ hasText: "ainda não aponta" })).toHaveCount(1);
    await expect(page.getByText("Crie este registro no DNS do domínio")).toBeVisible();
    api.rotas["POST /api/sites/1/dns"] = () => [502, { erro: "falhou", acao: "Tente de novo." }];
    await botao.click();
    await expect(page.getByRole("alert").filter({ hasText: "Falhou." })).toBeVisible();
    // O registro fica até chegar o resultado novo, e o foco continua no botão quando ele some.
    api.andamento = andamentos.semEtapas;
    api.rotas["POST /api/sites/1/dns"] = () => [200, falta];
    await acompanhar(page);
    await botao.click();
    await expect(page.getByText("203.0.113.9")).toBeVisible();
    const soltar = api.segurar("POST /api/sites/1/dns", [200, { ...falta, estado: "concluida", causa: null, registro: null }]);
    await botao.focus();
    await page.keyboard.press("Enter");
    await expect(page.getByRole("button", { name: "Conferindo" })).toBeFocused();
    await expect(page.getByText("203.0.113.9")).toBeVisible();
    soltar();
    await expect(page.getByText("Crie este registro no DNS do domínio")).toHaveCount(0);
    await expect(botao).toBeFocused();
    delete api.rotas["POST /api/sites/1/dns"];
    api.andamento = andamentos.dns;
    await acompanhar(page);
    await botao.click();
    await expect(page.getByText("Crie este registro no DNS do domínio")).toHaveCount(0);
    await expect(page.getByText("DNS apontando para o lugar certo")).toBeVisible();

    // Depois de reiniciar, o painel não lembra as etapas.
    api.andamento = andamentos.semEtapas;
    api.rotas["POST /api/sites/1/dns"] = () => [200, falta];
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName("hello.exemplo.com.br está no ar");
    await botao.click();
    await expect(page.getByText("203.0.113.9")).toBeVisible();
    await expect(janela(page).locator(".abertura")).toHaveText("Falta só o DNS, para as pessoas chegarem até ele.");
    // Fora do ar não há o que conferir.
    api.sites = [site(1, "hello.exemplo.com.br", { estado: "nao_publicado", certificado: null, causa: foraDoAr })];
    api.andamento = andamentos.falhou;
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName(/não foi publicado/);
    await expect(botao).toHaveCount(0);
  });


  test("site removido com o andamento aberto para de tentar o canal", async ({ page, api }) => {
    api.andamento = andamentos.meio;
    await page.clock.install();
    await acompanhar(page);
    await expect(page.getByText("Em andamento")).toBeVisible();
    api.sites = api.sites.slice(1);
    api.rotas["GET /api/sites/1/etapas"] = () => [404, { erro: "o registro não existe mais", acao: "Atualize a página." }];
    await page.evaluate(() => (window as any).fluxos["/api/sites/1/etapas"].recusar());
    await page.clock.runFor(11_000);
    await expect(janela(page)).toHaveAccessibleName("Este site não está mais aqui");
    await page.waitForTimeout(100); // a pergunta pelo motivo da recusa ainda pode estar saindo
    const antes = api.quantos("GET /api/sites/1/etapas");
    for (let i = 0; i < 4; i++) {
      await page.waitForTimeout(100); // as respostas chegam fora do relógio simulado
      await page.clock.runFor(6000);
    }
    expect(api.quantos("GET /api/sites/1/etapas")).toBe(antes);
  });

  test("a janela do token espera o resultado", async ({ page, api }) => {
    const soltar = api.segurar("PUT /api/tokens/3", [200, { id: 3, nome: "", zonas: ["exemplo.com.br"], criado: new Date().toISOString() }]);
    await page.goto("/certificados");
    await page.getByRole("button", { name: "Trocar token de exemplo.com.br" }).click();
    await page.getByLabel("Token da Cloudflare").fill(TOKEN);
    await page.keyboard.press("Enter");
    await expect(page.getByText("O pedido já foi feito")).toBeVisible();
    // O navegador fecha à força no segundo Escape seguido, mesmo com o primeiro recusado.
    for (let i = 0; i < 3; i++) await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Cancelar" }).click({ force: true });
    await expect(page.getByRole("dialog")).toBeVisible();
    soltar();
    await expect(page.getByRole("dialog", { name: "Token trocado" })).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toBeHidden();
  });

  for (const de of ["/", "/sites"]) {
    test(`Voltar na troca do token fecha também o andamento, de ${de}`, async ({ page, api }) => {
      api.zona = conectada();
      api.andamento = andamentos.falhou;
      api.rotas["POST /api/sites"] = () => {
        api.sites = [site(1, "hello.exemplo.com.br", { estado: "nao_publicado", certificado: null, trocar_token: true, causa: andamentos.falhou.causa })];
        return [202, { id: 1, aviso: null }];
      };
      await page.goto(de);
      await page.getByRole("button", { name: "Adicionar site" }).click();
      await page.getByLabel("Endereço do site").fill("hello.exemplo.com.br");
      await page.getByLabel("Onde ele está rodando").fill("192.0.2.20:3000");
      await page.keyboard.press("Tab");
      await page.getByRole("button", { name: "Publicar site" }).click();
      await janela(page).getByRole("button", { name: "Trocar token" }).click();
      await expect(janela(page)).toHaveAccessibleName(/Trocar o token/);
      await page.goBack();
      await expect(page).toHaveURL(de);
      await expect(titulo(page)).toBeVisible();
      await expect(janela(page)).toHaveCount(0);
    });
  }

  test("sair da tela cancela a pergunta pelo motivo do canal recusado", async ({ page, api }) => {
    let vezes = 0;
    api.rotas["GET /api/visitas"] = () => (++vezes === 1 ? [503, { erro: "abas demais", acao: "Feche uma." }] : new Promise(() => {}));
    await page.goto("/");
    await expect.poll(() => vezes).toBe(2);
    const cancelada = page.waitForEvent("requestfailed", { predicate: (r) => r.url().endsWith("/api/visitas"), timeout: 1500 });
    await page.getByRole("link", { name: "Configurações", exact: true }).click();
    await cancelada;
  });

  test("pausar antes da primeira carga para a lista nela", async ({ page, api }) => {
    const soltar = api.segurar("GET /api/visitas", [200, [["recentes", [visita(46, "/primeira")]]]]);
    await page.goto("/");
    await page.getByRole("button", { name: "Pausar" }).click();
    await expect(page.getByText("Nenhum hit ainda")).toHaveCount(0);
    soltar();
    await expect(page.getByText("/primeira")).toBeVisible();
    await api.emitir("/api/visitas", "visita", visita(47, "/segunda"));
    await expect(page.getByText("/segunda")).toHaveCount(0);
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(page.getByText("/segunda")).toBeVisible();
  });

  test("sem visitas, o Painel leva até o site", async ({ page, api }) => {
    api.resumo = semVisitas();
    api.visitas = [];
    await page.goto("/");
    await expect(page.getByRole("link", { name: /Abrir hello.exemplo.com.br/ })).toHaveAttribute("href", "https://hello.exemplo.com.br/");
  });

  test("no celular, nomes e caminhos longos aparecem inteiros", async ({ page, api }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    const nome = "um-nome-bem-comprido-de-verdade-para-ocupar-duas-ou-tres-linhas.exemplo.com.br";
    api.resumo = resumo({ sites: [{ site: nome, total: 9 }, { site: "blog.exemplo.com.br", total: 1 }] });
    api.visitas = [visita(46, "/uma/pasta/dentro/de/outra/com/um-arquivo-de-nome-comprido.html")];
    await page.goto("/");
    await expect(page.locator(".visitas li")).toHaveCount(1);
    const cortados = () => page.evaluate(() => [...document.querySelectorAll(".no strong, .visitas b")].filter((e) => e.scrollWidth > e.clientWidth || e.scrollHeight > e.parentElement!.clientHeight).map((e) => e.textContent));
    await expect.poll(cortados).toEqual([]);
    const [a, b] = await page.locator(".destino").evaluateAll((l) => l.map((e) => e.getBoundingClientRect().toJSON()));
    expect(b.top).toBeGreaterThan(a.bottom);
  });

  test("no computador, nomes longos aparecem inteiros no caminho das visitas", async ({ page, api }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    const nome = "um-nome-bem-comprido-de-verdade-para-ocupar-duas-ou-tres-linhas-e-mais-um-pouco.exemplo.com.br";
    api.resumo = resumo({ sites: [{ site: nome, total: 9 }, { site: "blog.exemplo.com.br", total: 5 }, { site: `outro-${nome}`, total: 1 }] });
    await page.goto("/");
    await expect(page.locator(".destino")).toHaveCount(3);
    await expect.poll(() => page.evaluate(() => {
      const nos = [...document.querySelectorAll(".destino")].map((e) => e.getBoundingClientRect());
      const area = document.querySelector(".fluxo")!.getBoundingClientRect();
      return {
        cortados: [...document.querySelectorAll(".no strong")].filter((e) => e.scrollWidth > e.clientWidth || e.scrollHeight > e.parentElement!.clientHeight).length,
        sobrepostos: nos.filter((n, i) => i && n.top < nos[i - 1]!.bottom + 8).length,
        fora: nos.filter((n) => n.top < area.top - 1 || n.bottom > area.bottom + 1).length,
      };
    })).toEqual({ cortados: 0, sobrepostos: 0, fora: 0 });
  });
});

async function abrirNovo(page: Page) {
  await page.goto("/sites");
  await page.getByRole("button", { name: "Adicionar site" }).click();
}
async function preencherNovo(page: Page, destino = "https://192.0.2.20:3000") {
  await abrirNovo(page);
  await page.getByLabel("Endereço do site").fill("hello.exemplo.com.br");
  await page.getByLabel("Onde ele está rodando").fill(destino);
}
/** O andamento do primeiro site, do começo. */
async function acompanhar(page: Page) {
  await page.goto("/sites");
  await page.locator(".site").first().getByRole("button", { name: /^(Editar|Acompanhar)/ }).click();
  const etapas = page.getByRole("button", { name: "Ver etapas e DNS" });
  if (await etapas.isVisible()) await etapas.click();
}

async function aceitarConvite(page: Page) {
  await page.goto(`/#convite=${CODIGO}`);
  await page.getByLabel("Usuário").fill("maria");
  await page.getByLabel("Crie uma senha").fill(SENHA);
  await page.getByLabel("Repita a senha").fill(SENHA);
  await page.keyboard.press("Enter");
  await expect(titulo(page)).toHaveText("Ligue o código no celular");
}

// Todas as telas e estados: acessibilidade, rolagem lateral, alvos de toque e fotos.
const estados: Record<string, (page: Page, api: Api) => Promise<void>> = {
  "01-primeiro-acesso": async (page, api) => {
    api.inicio = { falta_senha: true, entrada: false, sessao: false };
    await page.goto(`/#codigo=${CODIGO}`);
    await expect(titulo(page)).toHaveText("Crie sua conta");
  },
  "02-primeiro-acesso-sem-codigo": async (page, api) => {
    api.inicio = { falta_senha: true, entrada: false, sessao: false };
    await page.goto("/");
    await expect(titulo(page)).toHaveText("Abra o link da instalação");
  },
  "03-entrar": async (page, api) => {
    api.inicio.sessao = false;
    await page.goto("/");
    await expect(titulo(page)).toHaveText("Entrar no painel");
  },
  "04-entrar-senha-errada": async (page, api) => {
    api.inicio.sessao = false;
    api.rotas["POST /api/entrar"] = () => [403, { erro: "não foi possível entrar", acao: "Confira a senha e tente de novo." }];
    await page.goto("/");
    await page.getByLabel("Usuário").fill("admin");
    await page.getByLabel("Senha").fill("errada");
    await page.keyboard.press("Enter");
    await expect(page.getByText("Confira a senha e tente de novo.")).toBeVisible();
  },
  "04b-entrar-codigo-errado": async (page, api) => {
    api.inicio.sessao = false;
    api.rotas["POST /api/entrar"] = () => [200, { sessao: false, falta_codigo: true }];
    api.rotas["POST /api/entrar/codigo"] = () => [403, { erro: "o código está errado ou já foi usado", acao: "Espere o próximo código no aplicativo e tente de novo." }];
    await page.goto("/");
    await page.getByLabel("Usuário").fill("dona");
    await page.getByLabel("Senha").fill(SENHA);
    await page.keyboard.press("Enter");
    await page.getByLabel("Código").fill("000000");
    await page.keyboard.press("Enter");
    await expect(page.getByText("O código está errado ou já foi usado.")).toBeVisible();
  },
  "04c-sessao-terminou": async (page, api) => {
    await page.goto("/sites");
    await expect(page.locator(".site")).toHaveCount(3);
    api.inicio.sessao = false;
    await page.getByRole("link", { name: "Tráfego" }).click();
    await expect(titulo(page)).toHaveText("Entre de novo para continuar");
  },
  "05-adicionar": async (page) => {
    await abrirNovo(page);
    await expect(janela(page)).toBeVisible();
  },
  "06-adicionar-certificado": async (page, api) => {
    api.zona = conectada();
    await preencherNovo(page);
    await page.getByLabel("Onde ele está rodando").blur();
    await expect(page.getByText("O destino respondeu")).toBeVisible();
    await expect(page.getByLabel("Todos os subdomínios")).toBeVisible();
  },
  "06b-adicionar-coberto": async (page, api) => {
    api.zona = { ...conectada(), coberto: true, escolhas: [] };
    await preencherNovo(page);
    await page.getByLabel("Onde ele está rodando").blur();
    await expect(page.getByText("Um certificado que já existe atende este endereço.")).toBeVisible();
    await expect(page.getByText("O destino respondeu")).toBeVisible();
  },
  "t11-20-adicionar-com-enviado": async (page, api) => {
    api.papel = "gestor";
    api.zona = { ...conectada("gestor"), coberto: true, nao_renova: true, navegador_avisa: true, escolhas: [] };
    await preencherNovo(page);
    await page.getByLabel("Onde ele está rodando").blur();
    await expect(page.getByText("não renova sozinho")).toBeVisible();
    await expect(page.getByText("O destino respondeu")).toBeVisible();
  },
  "06c-adicionar-gestor": async (page, api) => {
    api.papel = "gestor";
    api.zona = conectada("gestor");
    await preencherNovo(page);
    await page.getByLabel("Onde ele está rodando").blur();
    await expect(page.getByText("O certificado sai sozinho, só para este site.")).toBeVisible();
    await expect(page.getByText("O destino respondeu")).toBeVisible();
  },
  "07-adicionar-destino-fora-do-ar": async (page, api) => {
    api.rotas["POST /api/destino/testar"] = () => [200, { endereco: "hello.exemplo.com.br", destino: "http://192.0.2.20:3000", ok: false, ms: 2, motivo: "conexão recusada", cert_proprio: false, sem_criptografia: true }];
    api.zona = conectada();
    await preencherNovo(page, "192.0.2.20:3000");
    await page.getByLabel("Onde ele está rodando").blur();
    await expect(page.getByRole("button", { name: "Publicar mesmo assim" })).toBeVisible();
  },
  "08-adicionar-campo-invalido": async (page, api) => {
    api.rotas["POST /api/destino/testar"] = () => [422, { erro: "use o IP do servidor, não o nome", acao: "Por exemplo 192.168.0.10:3000 ou [2001:db8::1]:3000." }];
    await preencherNovo(page, "servidor:3000");
    await page.getByLabel("Onde ele está rodando").blur();
    await expect(page.getByText("Use o IP do servidor, não o nome.")).toBeVisible();
  },
  "09-adicionar-token": async (page) => {
    await preencherNovo(page);
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(page.getByLabel("Token da Cloudflare")).toBeVisible();
  },
  "09b-adicionar-gestor-sem-token": async (page, api) => {
    api.papel = "gestor";
    await preencherNovo(page);
    await page.getByLabel("Onde ele está rodando").blur();
    await expect(page.getByText("Peça a um administrador.")).toBeVisible();
    await expect(page.getByText("O destino respondeu")).toBeVisible();
  },
  "10-adicionar-token-recusado": async (page, api) => {
    api.rotas["POST /api/tokens"] = () => [422, PERMISSAO];
    await preencherNovo(page);
    await page.getByRole("button", { name: "Continuar" }).click();
    await page.getByLabel("Token da Cloudflare").fill(TOKEN);
    await page.keyboard.press("Enter");
    await expect(page.getByText("Falta permissão no token.")).toBeVisible();
  },
  "11-andamento-publicando": async (page, api) => {
    api.andamento = andamentos.meio;
    await acompanhar(page);
    await expect(page.getByText("Em andamento")).toBeVisible();
  },
  "11b-andamento-com-aviso": async (page, api) => {
    api.andamento = andamentos.meio;
    api.zona = { ...conectada(), coberto: true, escolhas: [] };
    api.rotas["POST /api/sites"] = () => [202, { id: 1, aviso: { ...PERMISSAO, erro: "a renovação do certificado está falhando: falta permissão no token" } }];
    await preencherNovo(page);
    await page.keyboard.press("Tab");
    await page.getByRole("button", { name: "Publicar site" }).click();
    await expect(page.getByText("A renovação do certificado está falhando")).toBeVisible();
    await expect(page.getByText("Em andamento")).toBeVisible();
  },
  "12-andamento-no-ar": async (page) => {
    await acompanhar(page);
    await expect(janela(page)).toHaveAccessibleName("hello.exemplo.com.br está no ar");
  },
  "13-andamento-falta-dns": async (page, api) => {
    api.sites[0] = site(1, "hello.exemplo.com.br", { destino: { url: "http://192.0.2.20:3000", sem_criptografia: true, situacao: "fora_do_ar", causa: foraDoAr } });
    api.andamento = andamentos.dns;
    await acompanhar(page);
    await expect(page.getByText("Crie este registro no DNS do domínio")).toBeVisible();
    await expect(page.getByText("Sem criptografia até o destino.")).toBeVisible();
  },
  "14-andamento-falhou": async (page, api) => {
    api.sites[0] = site(1, "hello.exemplo.com.br", { estado: "nao_publicado", trocar_token: true, certificado: null, causa: andamentos.falhou.causa });
    api.andamento = andamentos.falhou;
    await acompanhar(page);
    await expect(janela(page).getByRole("button", { name: "Trocar token" })).toBeVisible();
  },
  "15-painel": async (page, api) => {
    await page.goto("/");
    await expect(page.locator(".visitas li")).toHaveCount(5);
    await page.locator("canvas").scrollIntoViewIfNeeded();
    // Arcos em alturas diferentes, um deles de visita com erro.
    for (const [i, [pais, lat, lon, status, cidade, estado]] of ([["US", 40, -74, 200, "New York", "New York"], ["PT", 39, -9, 200, "Lisbon", "Lisbon"], ["AR", -34, -58, 502, "", ""], ["BR", -23, -46, 200, "São José dos Campos", "São Paulo"]] as const).entries()) {
      await api.emitir("/api/visitas", "visita", visita(47 + i, "/posts/primeiro", { pais, cidade, estado, status, posicao: { lat, lon } }));
      await page.waitForTimeout(350);
    }
  },
  "16-painel-atencao-muitos-sites": async (page, api) => {
    api.resumo = resumo({
      geral: { estado: "atencao", em_pausa: 0, problemas: [{ tipo: "destino", site_id: 1, endereco: "hello.exemplo.com.br", causa: foraDoAr, enviar_novo: 0 }] },
      sites: [{ site: "hello.exemplo.com.br", total: 7310 }, { site: "blog.exemplo.com.br", total: 3000 }, { site: "arquivos.exemplo.com.br", total: 1250 }, { site: "loja.exemplo.com.br", total: 620 }, { site: "um-nome-bem-comprido-de-verdade.exemplo.com.br", total: 260 }, { site: "Outros", total: 40 }],
    });
    await page.goto("/");
    await expect(titulo(page)).toHaveText("hello.exemplo.com.br precisa de atenção");
    await expect(page.locator(".visitas li")).toHaveCount(5);
  },
  "16b-painel-outros-sites": async (page, api) => {
    const nomes = ["um-nome-bem-comprido-de-verdade-para-ocupar-duas-ou-tres-linhas.exemplo.com.br", "a".repeat(63) + ".exemplo.com.br"];
    api.resumo = resumo({ sites: [...resumo().sites, ...["loja.exemplo.com.br", "fotos.exemplo.com.br", ...nomes, ...Array.from({ length: 36 }, (_, i) => `site-${i + 1}.exemplo.com.br`)].map((s, i) => ({ site: s, total: 100 - i }))] });
    await page.goto("/");
    await page.getByRole("button", { name: /Outros sites/ }).click();
    await expect(janela(page).getByRole("listitem")).toHaveCount(38);
  },
  "t21-painel-muitos-paises": async (page, api) => {
    api.resumo = resumo({ paises: ["BR", "US", "PT", "FM", "AR", "JP", "local", "FR", "AE", "ES", "BA", ""].map((pais, i) => ({ pais, total: 2000 - i * 150 })) });
    await page.goto("/");
    await expect(page.locator(".paises li")).toHaveCount(12);
    await expect(page.locator(".visitas li")).toHaveCount(5);
  },
  "t21-painel-tres-paises": async (page, api) => {
    api.resumo = resumo({ paises: resumo().paises.slice(0, 3) });
    await page.goto("/");
    await expect(page.locator(".paises li")).toHaveCount(3);
    await expect(page.locator(".visitas li")).toHaveCount(5);
  },
  "17-painel-sem-sites": async (page, api) => {
    api.resumo = semNada();
    await page.goto("/");
    await expect(page.getByText("Nenhum site por aqui ainda")).toBeVisible();
  },
  "17b-painel-sem-sites-leitura": async (page, api) => {
    api.papel = "leitura";
    api.resumo = semNada();
    await page.goto("/");
    await expect(page.getByText("Quando um administrador liberar")).toBeVisible();
  },
  "18-painel-sem-visitas": async (page, api) => {
    api.resumo = semVisitas();
    api.visitas = [];
    await page.goto("/");
    await expect(page.getByText("Nenhum hit ainda.")).toBeVisible();
    await expect(page.getByRole("link", { name: /^Abrir/ }).first()).toBeVisible();
  },
  "18b-painel-sem-localizacao": async (page, api) => {
    api.resumo = resumo({ servidor: null, paises: [{ pais: "", total: 12_390 }, { pais: "local", total: 90 }] });
    await page.goto("/");
    await expect(page.getByText("Sem a base de localização, o globo não mostra os hits.")).toBeVisible();
    await expect(page.locator(".visitas li")).toHaveCount(5);
  },
  "19-painel-carregando": async (page, api) => {
    api.rotas["GET /api/resumo"] = () => new Promise(() => {});
    await page.goto("/");
    await expect(page.getByText("Carregando os números.")).toBeVisible();
  },
  "20-painel-sem-contato": async (page, api) => {
    await page.clock.install();
    await page.goto("/");
    await expect(page.locator(".visitas li")).toHaveCount(5);
    api.fora = true;
    await api.derrubar("/api/visitas");
    await page.clock.runFor(16_000);
    await expect(page.getByText("O painel não está respondendo.")).toBeVisible();
  },
  "21-sites": async (page) => {
    await page.goto("/sites");
    await expect(page.locator(".site")).toHaveCount(3);
  },
  "22-sites-com-problemas": async (page, api) => {
    const [a, b, c] = tresSites() as [ReturnType<typeof site>, ReturnType<typeof site>, ReturnType<typeof site>];
    api.sites = [
      { ...a, destino: { ...a.destino, situacao: "fora_do_ar", causa: foraDoAr } },
      { ...b, trocar_token: true, certificado: { ...b.certificado!, fim: new Date(Date.now() + 9.5 * 86_400_000).toISOString(), causa: PERMISSAO } },
      { ...c, operacao: "mudar_destino" },
      site(4, "loja.exemplo.com.br", { estado: "nao_publicado", certificado: null, causa: { erro: "a publicação foi interrompida porque o painel parou", acao: "Tente de novo.", detalhe: "" } }),
      site(5, "novo.exemplo.com.br", { estado: "publicando", operacao: "publicar", certificado: null }),
    ];
    await page.goto("/sites");
    await expect(page.locator(".site")).toHaveCount(5);
  },
  "28-sites-em-pausa": async (page, api) => {
    api.sites = [emPausa(1, "hello.exemplo.com.br"), site(2, "blog.exemplo.com.br", { operacao: "pausar" }), site(3, "arquivos.exemplo.com.br"), site(4, "loja.exemplo.com.br", { estado: "nao_publicado", causa: andamentos.falhou.causa })];
    await page.goto("/sites");
    await expect(page.getByText("ninguém consegue abrir")).toBeVisible();
  },
  "29-pausar": async (page) => {
    await page.goto("/sites");
    await page.getByRole("button", { name: "Pausar hello.exemplo.com.br" }).click();
    await expect(janela(page)).toHaveAccessibleName("Pausar hello.exemplo.com.br?");
  },
  "23-sites-vazio": async (page, api) => {
    api.sites = [];
    await page.goto("/sites");
    await expect(page.getByText("Nenhum site ainda")).toBeVisible();
  },
  "24-sites-erro": async (page, api) => {
    api.rotas["GET /api/sites"] = () => [500, { erro: "o painel não conseguiu atender o pedido", acao: "Tente de novo. Se continuar, veja o log do painel no servidor." }];
    await page.goto("/sites");
    await expect(page.getByRole("button", { name: "Tentar de novo" })).toBeVisible();
  },
  "25-editar": async (page) => {
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
    await expect(page.getByRole("dialog")).toBeVisible();
  },
  "26-remover": async (page) => {
    await page.goto("/sites");
    await page.getByRole("button", { name: "Editar hello.exemplo.com.br" }).click();
    await page.getByRole("button", { name: "Remover site" }).click();
    await expect(page.getByRole("dialog", { name: "Remover hello.exemplo.com.br?" })).toBeVisible();
  },
  "27-trocar-token": async (page) => {
    await page.goto("/certificados");
    await page.getByRole("button", { name: "Trocar token de" }).click();
    await expect(page.getByLabel("Token da Cloudflare")).toBeVisible();
  },
  "30-trafego": async (page, api) => {
    api.visitas = muitasVisitas();
    await page.goto("/trafego");
    await expect(page.locator(".visitas li")).toHaveCount(50);
  },
  "31-trafego-com-erro": async (page, api) => {
    api.visitas = muitasVisitas();
    await page.goto("/trafego");
    await page.getByRole("button", { name: "Com erro" }).click();
    await expect(page.locator(".visitas li")).toHaveCount(13);
  },
  "32-trafego-novas-esperando": async (page, api) => {
    api.visitas = muitasVisitas();
    await page.goto("/trafego");
    await expect(page.locator(".visitas li")).toHaveCount(50);
    await page.mouse.wheel(0, 700);
    await expect.poll(() => page.evaluate(() => scrollY)).toBeGreaterThan(300);
    for (let id = 200; id < 203; id++) await api.emitir("/api/visitas", "visita", visita(id, "/nova", { hora: new Date().toISOString() }));
    await expect(page.getByRole("button", { name: "Ver 3 hits novos" })).toBeInViewport();
  },
  "33-trafego-site-em-pausa": async (page, api) => {
    api.visitas = [visita(47, "/", { status: 503, pausa: true, ms: 0 }), ...api.visitas];
    await page.goto("/trafego");
    await expect(page.locator(".visitas").getByText("Em pausa", { exact: true })).toBeVisible();
  },
  "33-trafego-pausado": async (page, api) => {
    await page.goto("/trafego");
    await page.getByRole("button", { name: "Pausar" }).click();
    await api.emitir("/api/visitas", "visita", visita(47, "/nova"));
    await expect(page.getByText("Lista pausada. 1 hit novo.")).toBeVisible();
  },
  "34-trafego-vazio": async (page, api) => {
    api.visitas = [];
    await page.goto("/trafego");
    await expect(page.getByText("Nenhum hit ainda")).toBeVisible();
  },
  "35-trafego-filtro-vazio": async (page, api) => {
    api.visitas = [visita(1, "/")];
    await page.goto("/trafego");
    await page.getByRole("button", { name: "De fora do Brasil" }).click();
    await expect(page.getByText("Nenhum hit com esse filtro")).toBeVisible();
  },
  "36-trafego-servidor-desconhecido": async (page, api) => {
    api.resumo = resumo({ servidor: null });
    await page.goto("/trafego");
    await page.getByRole("button", { name: "De outros países" }).click();
    await expect(page.getByText("Ainda não dá para separar os hits de fora")).toBeVisible();
  },
  "36b-trafego-sem-filtros": async (page, api) => {
    api.rotas["GET /api/resumo"] = () => [500, { erro: "o painel não conseguiu atender o pedido", acao: "Tente de novo." }];
    await page.goto("/trafego");
    await expect(page.getByText("Não deu para carregar os países e os sites.")).toBeVisible();
    await expect(page.locator(".visitas li")).toHaveCount(6);
  },
  "37-trafego-carregando": async (page, api) => {
    api.rotas["GET /api/trafego"] = () => new Promise(() => {});
    await page.goto("/trafego");
    await expect(page.locator(".osso")).toHaveCount(8);
  },
  "38-trafego-reconectando": async (page, api) => {
    await page.goto("/trafego");
    await expect(page.locator(".visitas li")).toHaveCount(6);
    await api.derrubar("/api/visitas");
    await expect(page.getByText("Sem contato com o painel. Reconectando.")).toBeVisible();
  },
  "39-trafego-erro": async (page, api) => {
    api.rotas["GET /api/trafego"] = () => [500, { erro: "o painel não conseguiu atender o pedido", acao: "Tente de novo. Se continuar, veja o log do painel no servidor." }];
    await page.goto("/trafego");
    await expect(page.getByRole("button", { name: "Tentar de novo" })).toBeVisible();
  },
  "40-convite": async (page) => {
    await page.goto(`/#convite=${CODIGO}`);
    await expect(titulo(page)).toHaveText("Olá, Maria");
  },
  "41-convite-celular": async (page) => {
    await aceitarConvite(page);
  },
  "42-convite-codigo-errado": async (page, api) => {
    api.rotas["POST /api/convite/confirmar"] = () => [403, { erro: "o código está errado ou já foi usado", acao: "Espere o próximo código no aplicativo e tente de novo." }];
    await aceitarConvite(page);
    await page.getByLabel("Código").fill("000000");
    await page.keyboard.press("Enter");
    await expect(page.getByText("O código está errado ou já foi usado.")).toBeVisible();
  },
  "43-convite-recuperacao": async (page) => {
    await aceitarConvite(page);
    await page.getByLabel("Código").fill("492039");
    await page.keyboard.press("Enter");
    await expect(titulo(page)).toHaveText("Guarde estes códigos");
  },
  "44-convite-vencido": async (page, api) => {
    api.rotas["POST /api/convite"] = () => [404, { erro: "o convite não vale mais ou o link está incompleto", acao: "Peça outro a um administrador do painel." }];
    await page.goto(`/#convite=${CODIGO}`);
    await expect(titulo(page)).toHaveText("Este convite não vale mais");
  },
  "45-convite-incompleto": async (page) => {
    await page.goto(`/#convite=${CODIGO.slice(0, -5)}`);
    await expect(titulo(page)).toHaveText("O link do convite está incompleto");
  },
};

capturar(estados);

// Sem simulação: o painel de verdade desta máquina, com sessão, política e EventSource reais.
test("painel de verdade: acesso, visita ao vivo, celular, convite e cópia", async ({ page, browser }, info) => {
  test.skip(info.project.name !== "mesa-claro", "o painel guarda uma senha só");
  // Aqui não há nginx: depois de 15 segundos o painel de verdade passa a avisar isso no Painel.
  const semSites = /Pronto para começar|O proxy precisa de atenção/;
  const pasta = process.env.UGLEPROXY_PASTA_TESTE!;
  const comando = (nome: string) => execFileSync(`${pasta}/ugleproxy`, [nome], { env: { ARQUIVO_CHAVE: `${pasta}/chave`, PASTA_DADOS: `${pasta}/dados` }, encoding: "utf8" }).trim();
  const registrar = (caminho: string) =>
    appendFileSync(`${pasta}/logs/acesso.json`, JSON.stringify({ t: Date.now() / 1000, h: "hello.exemplo.com.br", m: "GET", p: caminho, s: 200, d: 0.018, ip: "203.0.113.77" }) + "\n");
  await page.addInitScript(() => {
    const w = window as any;
    w.violacoes = [];
    addEventListener("securitypolicyviolation", (e) => w.violacoes.push(`${e.violatedDirective} ${e.blockedURI}`));
  });
  const codigo = comando("redefinir-senha");
  const resposta = await page.goto(`/#codigo=${codigo}`);
  expect(resposta!.headers()["content-security-policy"]).toBe("default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; object-src 'none'");
  await page.getByLabel("Seu nome").fill("Dona");
  await page.getByLabel("Usuário").fill("admin");
  await page.getByLabel("Crie uma senha").fill(SENHA);
  await page.getByLabel("Repita a senha").fill(SENHA);
  await page.getByRole("button", { name: "Criar conta" }).click();
  await expect(titulo(page)).toHaveText(semSites);
  await expect(page.getByText("Nenhum site por aqui ainda")).toBeVisible();
  await semSegredo(page, codigo, SENHA);
  await expect(page.locator("body")).toHaveCSS("font-family", /Figtree/);
  await page.waitForFunction(() => [...document.fonts].some((f) => f.family.includes("Figtree") && f.status === "loaded"));

  await page.getByRole("button", { name: "Adicionar site" }).first().click();
  await page.getByLabel("Endereço do site").fill("localhost");
  await page.getByLabel("Onde ele está rodando").fill("127.0.0.1:9");
  await page.getByRole("button", { name: "Continuar" }).click();
  await expect(page.getByLabel("Endereço do site")).toHaveAccessibleDescription(/Falta o domínio/);
  await page.getByLabel("Endereço do site").fill("https://Olá.exemplo.com.br/");
  await page.getByLabel("Onde ele está rodando").fill("127.0.0.1:9");
  await page.getByLabel("Onde ele está rodando").blur();
  await expect(page.getByText("xn--ol-nia.exemplo.com.br")).toBeVisible();
  await expect(page.getByText("O destino não respondeu. Conexão recusada.")).toBeVisible();
  await page.getByRole("button", { name: "Continuar mesmo assim" }).click();
  await expect(janela(page)).toHaveAccessibleName("Conecte a conta da Cloudflare");

  await page.goto("/");
  await expect(titulo(page)).toHaveText(semSites);
  // Sem site publicado, o Painel só convida. Só os números são simulados: as visitas vêm do
  // painel de verdade, pelo mesmo canal da tela. A primeira conexão cai para provar a volta.
  // A tela aberta sai antes, para ela não gastar a queda.
  await page.goto("about:blank");
  await page.route("**/api/resumo", (r) => r.fulfill({ json: resumo() }));
  let quedas = 1;
  await page.route("**/api/visitas", (r) => (quedas-- > 0 ? r.fulfill({ contentType: "text/event-stream", body: "retry: 1500\nevent: recentes\ndata: []\n\n" }) : r.continue()));
  await page.goto("/");
  await expect(page.getByText("Sem contato com o painel. Reconectando.")).toBeVisible();
  await expect(page.getByText("Reconectando")).toHaveCount(0);
  registrar("/<script>alert(1)</script>?senha=1");
  await expect(page.locator(".visitas li").first()).toContainText("hello.exemplo.com.br/<script>alert(1)</script>");
  await expect(page.locator(".visitas")).not.toContainText("senha=1");
  await page.unroute("**/api/resumo");

  await page.getByRole("button", { name: "Sair" }).click();
  await expect(titulo(page)).toHaveText("Entrar no painel");
  await page.getByLabel("Usuário").fill("Admin");
  await page.getByLabel("Senha").fill("senha errada mesmo");
  await page.keyboard.press("Enter");
  await expect(page.getByText("Não foi possível entrar.")).toBeVisible();
  await page.getByLabel("Senha").fill(SENHA);
  await page.keyboard.press("Enter");
  await expect(titulo(page)).toHaveText(semSites);

  // Código no celular: com o QR de verdade e o mesmo cálculo do aplicativo.
  await page.getByRole("link", { name: "Ligar em Configurações" }).click();
  await page.getByRole("button", { name: "Ligar código no celular" }).click();
  await page.getByLabel("Sua senha").fill("senha errada mesmo");
  await page.keyboard.press("Enter");
  await expect(janela(page).getByRole("alert")).toContainText(/senha/i);
  await page.getByLabel("Sua senha").fill(SENHA);
  await page.keyboard.press("Enter");
  const segredo = await chaveNaTela(page);
  await page.getByRole("textbox", { name: "Código" }).fill(codigoDoCelular(segredo));
  await page.keyboard.press("Enter");
  await expect(janela(page)).toHaveAccessibleName("Guarde estes códigos");
  await page.getByRole("button", { name: "Guardei" }).click();
  await expect(page.getByText("restam 8 códigos de recuperação")).toBeVisible();
  await semSegredo(page, segredo, SENHA);

  // Convite: outra pessoa abre o link em outro navegador, cria o acesso e só vê o que pode.
  await page.getByRole("link", { name: "Usuários" }).click();
  await page.getByRole("button", { name: "Convidar pessoa" }).click();
  await page.getByLabel("Nome").fill("Bia Exemplo");
  await page.keyboard.press("Enter");
  await expect(janela(page)).toHaveAccessibleName("Link para Bia Exemplo");
  const convite = new URL((await janela(page).locator("code").textContent())!).hash;
  await page.getByRole("button", { name: "Já copiei" }).click();
  await expect(page.getByText("Convite enviado")).toBeVisible();
  const outro = await browser.newContext({ ignoreHTTPSErrors: true, baseURL: info.project.use.baseURL, locale: "pt-BR" });
  const bia = await outro.newPage();
  await bia.goto(`/${convite}`);
  await bia.getByLabel("Usuário").fill("bia");
  await bia.getByLabel("Crie uma senha").fill(SENHA);
  await bia.getByLabel("Repita a senha").fill(SENHA);
  await bia.keyboard.press("Enter");
  await bia.getByRole("textbox", { name: "Código" }).fill(codigoDoCelular(await chaveNaTela(bia)));
  await bia.keyboard.press("Enter");
  await expect(titulo(bia)).toHaveText("Guarde estes códigos");
  await bia.getByRole("button", { name: "Guardei" }).click();
  await expect(bia.getByRole("navigation").getByRole("link")).toHaveText(["Painel", "Sites", "Tráfego", "Configurações"]);
  // Desativar tira a pessoa do painel no meio do uso.
  await page.reload();
  await page.getByRole("button", { name: "Editar Bia Exemplo" }).click();
  await page.getByRole("button", { name: "Desativar" }).click();
  await page.getByRole("button", { name: "Desativar" }).click();
  await expect(page.getByText("Desativada", { exact: true })).toBeVisible();
  await expect(page.getByText("Dona mudou o acesso de bia")).toBeVisible();
  await bia.getByRole("link", { name: "Sites" }).click();
  await expect(titulo(bia)).toHaveText("Entre de novo para continuar");
  await outro.close();

  // Cópia: o arquivo que chega é o cifrado, inteiro.
  await page.addInitScript(() => { delete (window as any).showSaveFilePicker; });
  await page.goto("/configuracoes");
  await page.getByRole("button", { name: "Copiar agora" }).click();
  await page.getByLabel("Sua senha do painel").fill(SENHA);
  await page.getByLabel("Senha para a cópia").fill("outra frase, só da cópia");
  await page.getByLabel("Repita a senha da cópia").fill("outra frase, só da cópia");
  const [baixado] = await Promise.all([page.waitForEvent("download"), page.keyboard.press("Enter")]);
  expect(baixado.suggestedFilename()).toMatch(/^ugleproxy-\d{8}-\d{4}\.copia$/);
  await expect(page.getByText("A cópia chegou inteira.")).toBeVisible();
  const arquivo = `${pasta}/baixada.copia`;
  await baixado.saveAs(arquivo);
  const conteudo = readFileSync(arquivo);
  expect(conteudo.subarray(0, 16).toString()).toBe("ugleproxy copia\n");
  expect(conteudo.length).toBeGreaterThan(1000);
  expect(conteudo.includes("SQLite format 3")).toBe(false);

  // Quem pode abrir o painel: daqui, o próprio servidor, a lista nunca tranca.
  await page.getByRole("button", { name: "Fechar" }).click();
  await page.getByRole("button", { name: "Mudar quem pode abrir o painel" }).click();
  await expect(janela(page).getByText("Você abriu o painel por 127.0.0.1")).toBeVisible();
  await page.getByLabel("IP ou rede").fill("8.8.8.8");
  await page.getByRole("button", { name: "Salvar" }).click();
  await expect(janela(page).getByRole("listitem")).toContainText("Esse endereço é público");
  await page.getByRole("button", { name: "Remover 8.8.8.8" }).click();
  await page.getByLabel("IP ou rede").fill("10.1.2.3/24");
  await page.getByRole("button", { name: "Salvar" }).click();
  await expect(page.getByText("Só estas redes abrem o painel: 10.1.2.0/24.")).toBeVisible();
  await expect(page.getByText("Só 1 rede", { exact: true })).toBeVisible();
  // Em https://127.0.0.1:9443 o painel abre mesmo fora da lista.
  await page.reload();
  await expect(page.getByText("Só 1 rede", { exact: true })).toBeVisible();
  expect(await page.evaluate(() => (window as any).violacoes)).toEqual([]);
});

const chaveNaTela = async (page: Page) => (await page.locator(".celular dd code, .celular code").last().textContent())!.replace(/\s/g, "");

/** RFC 6238, como o aplicativo do celular. */
function codigoDoCelular(segredo: string): string {
  const bits = [...segredo].map((c) => "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567".indexOf(c).toString(2).padStart(5, "0")).join("");
  const passo = Buffer.alloc(8);
  passo.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000)));
  const h = createHmac("sha1", Buffer.from(bits.match(/.{8}/g)!.map((b) => parseInt(b, 2)))).update(passo).digest();
  return String((h.readUInt32BE(h[19]! & 15) & 0x7fffffff) % 1_000_000).padStart(6, "0");
}
