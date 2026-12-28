import type { Page } from "@playwright/test";
import { type Api, capturar, expect, foraDoAr, type Resposta, semRolagemLateral, semVisitas, test } from "./simulada";

const cartao = (page: Page) => page.getByRole("region", { name: "De onde acessam" });
const trilha = (page: Page) => cartao(page).getByRole("list", { name: "Lugar aberto no mapa" });
const barras = (page: Page) => cartao(page).locator(".lugares li");
const barra = (page: Page, nome: string) => cartao(page).getByRole("button", { name: nome });
const etiqueta = (page: Page) => cartao(page).locator(".etiqueta");
/** Quantos caminhos do mapa são da cor. */
const daCor = (page: Page, cor: number) => cartao(page).locator(`svg path.cor-${cor}`);
const sem: Resposta = [200, { lugares: [], fora: 0, local: 0, desconhecido: 0 }];
const falha: Resposta = [500, { erro: "o banco de dados não respondeu", acao: "Tente de novo em instantes." }];

/** O caminho de um lugar, pelo desenho que está no arquivo. */
async function forma(page: Page, arquivo: string, nome: string) {
  const indice = await page.evaluate(async ([a, n]) => (await (await fetch(`/mapa/${a}.json`)).json()).formas.findIndex((f: { n: string }) => f.n === n), [arquivo, nome] as const);
  return cartao(page).locator("svg path").nth(indice);
}
/** Um ponto que é mesmo do lugar: o meio do quadro dele pode cair no vizinho. */
async function ponto(page: Page, arquivo: string, nome: string) {
  const f = await forma(page, arquivo, nome);
  await f.scrollIntoViewIfNeeded();
  return f.evaluate((e) => {
    const { left, top, width, height } = e.getBoundingClientRect();
    for (let passo = 2; passo < 40; passo++) for (let i = 1; i < passo; i++) for (let j = 1; j < passo; j++) {
      const p = { x: left + (width * i) / passo, y: top + (height * j) / passo };
      if (document.elementFromPoint(p.x, p.y) === e) return p;
    }
    throw new Error("o lugar não aparece");
  });
}
async function clicar(page: Page, arquivo: string, nome: string) {
  const { x, y } = await ponto(page, arquivo, nome);
  await page.mouse.click(x, y);
}
const abrir = async (page: Page) => {
  await page.goto("/");
  await expect(barras(page).first()).toBeVisible();
  await expect(cartao(page).locator("svg path").first()).toBeAttached();
};

test.describe("mapa", () => {
  test("do mundo à cidade, clicando no mapa, e volta pela trilha", async ({ page, api }) => {
    await abrir(page);
    await expect(barras(page)).toHaveCount(18);
    await expect(barras(page).first()).toHaveText(/Brasil18\.420/);
    await clicar(page, "mundo", "BR");
    await expect(trilha(page)).toHaveText(/Mundo\s*Brasil/);
    await expect(cartao(page).getByRole("heading", { name: "Estados", exact: true })).toBeVisible();
    await expect(barras(page).first()).toHaveText(/São Paulo8\.210/);
    await clicar(page, "BR", "Santa Catarina");
    await expect(trilha(page).locator("[aria-current]")).toHaveText("Santa Catarina");
    await expect(cartao(page).getByRole("heading", { name: "Cidades" })).toBeVisible();
    await expect(barras(page).first()).toHaveText(/Florianópolis1\.240/);
    // O contorno marca o aberto, e as cores continuam as da legenda.
    await expect(cartao(page).locator("svg path.contorno")).not.toHaveCount(0);
    expect(await cartao(page).locator("svg path").evaluateAll((l) => l.filter((e) => getComputedStyle(e).opacity !== "1").length)).toBe(0);
    await expect(cartao(page).locator("svg[role=img]")).toHaveAccessibleName(/A lista abaixo é das cidades de Santa Catarina\.$/);
    expect(api.pedidos.filter((p) => p.rota === "GET /api/mapa").at(-1)!.busca).toBe("?dias=30&pais=BR&estado=Santa+Catarina");
    // Com um estado aberto, outro do mapa troca a lista.
    await clicar(page, "BR", "Bahia");
    await expect(trilha(page).locator("[aria-current]")).toHaveText("Bahia");
    await trilha(page).getByRole("button", { name: "Brasil" }).click();
    await expect(barras(page).first()).toHaveText(/São Paulo/);
    await trilha(page).getByRole("button", { name: "Mundo" }).click();
    await expect(barras(page).first()).toHaveText(/Brasil/);
  });

  test("os três níveis só pelo teclado, sem perder o foco", async ({ page, api: _ }) => {
    await abrir(page);
    await barra(page, "Estados Unidos").focus();
    await expect(etiqueta(page)).toHaveText("2.310 visitantesEstados Unidos");
    await page.keyboard.press("Enter");
    await expect(trilha(page).locator("[aria-current]")).toBeFocused();
    await expect(trilha(page).locator("[aria-current]")).toHaveText("Estados Unidos");
    await expect(barras(page)).toHaveCount(7);
    await page.keyboard.press("Tab");
    await expect(barra(page, "California")).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(trilha(page).locator("[aria-current]")).toHaveText("California");
    await expect(trilha(page).locator("[aria-current]")).toBeFocused();
    await page.keyboard.press("Shift+Tab");
    await page.keyboard.press("Shift+Tab");
    await page.keyboard.press("Enter");
    await expect(trilha(page).locator("[aria-current]")).toHaveText("Mundo");
    await expect(trilha(page).locator("[aria-current]")).toBeFocused();
  });

  test("a cor vai do claro ao escuro, a legenda diz os números e quem não tem visitante fica cinza", async ({ page, api: _ }) => {
    await abrir(page);
    const cor = async (nome: string) => (await forma(page, "mundo", nome)).evaluate((e) => getComputedStyle(e).fill.match(/[\d.]+/g)!.map(Number).slice(0, 3));
    const [brasil, eua, india, nenhum] = [await cor("BR"), await cor("US"), await cor("IN"), await cor("RU")];
    const luz = (c: number[]) => c.reduce((a, b) => a + b, 0);
    expect(luz(brasil!)).toBeLessThan(luz(eua!));
    expect(luz(eua!)).toBeLessThan(luz(india!));
    // Cinza: os três canais quase iguais. No verde, longe disso.
    const cinza = (c: number[]) => Math.max(...c) - Math.min(...c) < 15;
    expect([brasil, eua, india, nenhum].map((c) => cinza(c!))).toEqual([false, false, false, true]);
    await expect(cartao(page).locator(".legenda li")).toHaveText([/^Nenhum$/, /^1 a \d/, / a /, / a /, / a /, /ou mais$/]);
    await expect(daCor(page, 4)).toHaveCount(1);
  });

  test("o mouse mostra o nome e a quantidade, também de quem não tem visitante", async ({ page, api: _ }, info) => {
    test.skip(info.project.name.startsWith("celular"), "no toque não há mouse");
    await abrir(page);
    let p = await ponto(page, "mundo", "BR");
    await page.mouse.move(p.x, p.y);
    await expect(etiqueta(page)).toHaveText("18.420 visitantesBrasil");
    p = await ponto(page, "mundo", "RU");
    await page.mouse.move(p.x, p.y);
    await expect(etiqueta(page)).toHaveText("Nenhum visitanteRússia");
    await page.mouse.click(p.x, p.y);
    await expect(trilha(page)).toHaveText("Mundo");
    await cartao(page).getByRole("heading", { name: "De onde acessam" }).hover();
    await expect(etiqueta(page)).toHaveCount(0);
  });

  test("trocar o período mantém o nível aberto", async ({ page, api }) => {
    await abrir(page);
    await barra(page, "Brasil").click();
    await barra(page, "Santa Catarina").click();
    await expect(barras(page).first()).toHaveText(/Florianópolis/);
    const periodo = cartao(page).getByRole("combobox", { name: "Período do mapa" });
    await expect(periodo.locator("option")).toHaveText(["30 dias", "60 dias", "90 dias", "120 dias", "6 meses", "1 ano"]);
    api.pedidos = [];
    await periodo.selectOption("1 ano");
    await expect(cartao(page)).toContainText("Visitantes únicos por dia no último ano. Cada endereço conta uma vez por dia em cada site.");
    await expect.poll(() => api.pedidos.filter((p) => p.rota === "GET /api/mapa").map((p) => p.busca)).toEqual(expect.arrayContaining(["?dias=365&pais=BR", "?dias=365&pais=BR&estado=Santa+Catarina"]));
    await expect(trilha(page).locator("[aria-current]")).toHaveText("Santa Catarina");
    await expect(periodo).toHaveValue("365");
  });

  test("falha depois de trocar o período não mostra os números do anterior", async ({ page, api }) => {
    await abrir(page);
    api.rotas["GET /api/mapa"] = () => falha;
    await cartao(page).getByRole("combobox").selectOption("60 dias");
    await expect(cartao(page).getByRole("alert")).toContainText("O banco de dados não respondeu.");
    await expect(barras(page)).toHaveCount(0);
    delete api.rotas["GET /api/mapa"];
    await cartao(page).getByRole("button", { name: "Tentar de novo" }).click();
    await expect(barras(page)).toHaveCount(18);
  });

  test("trocar o período com o estado aberto segue a forma, mesmo que a base passe a usar outro nome", async ({ page, api }) => {
    const uma = (nome: string, total: number) => ({ lugares: [{ nome, total }], fora: 0, local: 0, desconhecido: 0 });
    api.mapa["FR/"] = uma("New Aquitaine", 30);
    api.mapa["FR/New Aquitaine"] = uma("Limoges", 30);
    await abrir(page);
    await barra(page, "França").click();
    await barra(page, "New Aquitaine").click();
    await expect(barras(page)).toHaveText([/Limoges30/]);
    api.mapa["FR/"] = uma("Nouvelle-Aquitaine", 12);
    api.mapa["FR/Nouvelle-Aquitaine"] = uma("Bordeaux", 12);
    delete api.mapa["FR/New Aquitaine"];
    await cartao(page).getByRole("combobox").selectOption("60 dias");
    await expect(barras(page)).toHaveText([/Bordeaux12/]);
    // Sem ninguém no estado, a frase é do estado e do período, não do painel inteiro.
    api.mapa["FR/"] = uma("Île-de-France", 9);
    api.mapa["FR/Nouvelle-Aquitaine"] = { lugares: [], fora: 0, local: 0, desconhecido: 0 };
    await cartao(page).getByRole("combobox").selectOption("90 dias");
    await expect(cartao(page)).toContainText("Nenhum visitante deste estado neste período.");
    await expect(cartao(page)).not.toContainText("Ainda não há visitantes");
  });

  test("o período tem a seta de lista, e o nome não passa por cima dela", async ({ page, api: _ }) => {
    await abrir(page);
    const seta = (l: Element) => ({ imagem: getComputedStyle(l).backgroundImage.includes("gradient"), espaco: parseFloat(getComputedStyle(l).paddingRight) });
    expect(await cartao(page).getByRole("combobox").evaluate(seta)).toEqual({ imagem: true, espaco: 36 });
    await page.goto("/trafego");
    expect(await page.getByRole("combobox", { name: "Site" }).evaluate(seta)).toEqual({ imagem: true, espaco: 36 });
  });

  test("a falha de um período some ao trocar ou tentar de novo, enquanto a resposta não chega", async ({ page, api }) => {
    await abrir(page);
    const alerta = cartao(page).getByRole("alert");
    const ocupado = cartao(page).locator('.nivel[aria-busy="true"]');
    api.rotas["GET /api/mapa"] = () => falha;
    await cartao(page).getByRole("combobox").selectOption("60 dias");
    await expect(alerta).toBeVisible();
    let soltar = api.segurar("GET /api/mapa", falha);
    await cartao(page).getByRole("combobox").selectOption("90 dias");
    await expect(ocupado).toBeVisible();
    await expect(alerta).toHaveCount(0);
    soltar();
    await expect(alerta).toBeVisible();
    soltar = api.segurar("GET /api/mapa", falha);
    await cartao(page).getByRole("button", { name: "Tentar de novo" }).click();
    await expect(ocupado).toBeVisible();
    await expect(alerta).toHaveCount(0);
    soltar();
    await expect(alerta).toBeVisible();
  });

  test("quando a maior parte do país não está no mapa, a frase diz quantos", async ({ page, api }) => {
    const nomes = Array.from({ length: 7 }, (_, i) => ({ nome: `Região Nova ${i + 1}`, total: 10 }));
    api.mapa["FR/"] = { lugares: [{ nome: "Île-de-France", total: 20 }, ...nomes], fora: 0, local: 0, desconhecido: 5 };
    await abrir(page);
    await expect(cartao(page)).not.toContainText("A maior parte");
    await barra(page, "França").click();
    await expect(cartao(page)).toContainText("A maior parte não aparece no mapa: 75 de 95 visitantes. Fora do mapa: 5 visitantes sem estado conhecido, Região Nova 1 (10)");
    await expect(cartao(page)).toContainText("e 2 outros lugares da lista abaixo (20).");
  });

  test("o que está fora do mapa continua nas barras e no texto", async ({ page, api }) => {
    await abrir(page);
    await expect(cartao(page)).toContainText("Fora do mapa: 12 visitantes da rede local, 7 visitantes sem localização e Gibraltar (2).");
    await expect(barra(page, "Gibraltar")).toBeAttached();
    await barra(page, "França").click();
    // Os dois nomes da mesma região viram uma barra só e as cidades dos dois se somam.
    await expect(barras(page)).toHaveText([/Île-de-France120/, /Nouvelle-Aquitaine70/, /Fort-de-france11/]);
    await expect(cartao(page)).toContainText("Fora do mapa: Fort-de-france (11).");
    api.mapa["FR/Nouvelle-Aquitaine"] = { lugares: [{ nome: "Bordeaux", total: 30 }, { nome: "Pau", total: 10 }], fora: 0, local: 0, desconhecido: 0 };
    api.mapa["FR/New Aquitaine"] = { lugares: [{ nome: "Bordeaux", total: 25 }, { nome: "Limoges", total: 5 }], fora: 4, local: 0, desconhecido: 0 };
    await barra(page, "Nouvelle-Aquitaine").click();
    await expect(barras(page)).toHaveText([/Bordeaux55/, /Pau10/, /Limoges5/]);
    await expect(cartao(page)).toContainText("E mais 4 visitantes em cidades menores.");
  });

  test("país sem estados no mapa vai direto às barras", async ({ page, api: _ }) => {
    await abrir(page);
    await barra(page, "Singapura").click();
    await expect(barras(page)).toHaveText([/Singapore14/]);
    await expect(cartao(page)).toContainText("Este país não tem mapa por estado.");
    await expect(cartao(page).locator("svg[role=img]")).toHaveCount(0);
  });

  test("sem visitantes, com só a rede local e carregando", async ({ page, api }) => {
    const soltar = api.segurar("GET /api/mapa", sem);
    await page.goto("/");
    await expect(cartao(page).getByRole("status").filter({ hasText: "Carregando o mapa." })).toBeAttached();
    soltar();
    await expect(cartao(page)).toContainText("Ainda não há visitantes");
    await expect(cartao(page).locator(".legenda")).toHaveCount(0);
    api.rotas["GET /api/mapa"] = () => [200, { lugares: [], fora: 0, local: 1, desconhecido: 0 }];
    await page.reload();
    await expect(cartao(page)).toContainText("Fora do mapa: 1 visitante da rede local.");
    await expect(cartao(page)).toContainText("Nenhum visitante com lugar conhecido neste período.");
  });

  test("o mapa que não carrega não esconde as barras e deixa repetir", async ({ page, api: _ }) => {
    await page.route("**/mapa/BR.json", (r) => r.abort());
    await abrir(page);
    await barra(page, "Brasil").click();
    await expect(cartao(page).getByRole("alert")).toContainText("O mapa não carregou.");
    await expect(barras(page)).toHaveCount(15);
    await page.unroute("**/mapa/BR.json");
    await cartao(page).getByRole("button", { name: "Tentar de novo" }).click();
    await expect(await forma(page, "BR", "São Paulo")).toHaveClass(/cor-4/);
    await expect(cartao(page).getByRole("alert")).toHaveCount(0);
  });

  test("atualiza sozinho e, sem resposta, diz de quando são os números", async ({ page, api }) => {
    await page.clock.install();
    await abrir(page);
    api.mapa[""]!.lugares[0]!.total = 18_500;
    await page.clock.runFor(16_000);
    await expect(barras(page).first()).toHaveText(/18\.500/);
    api.rotas["GET /api/mapa"] = () => falha;
    await page.clock.runFor(16_000);
    await expect(cartao(page)).toContainText(/estes números são das \d\d:\d\d/);
    await expect(barras(page).first()).toHaveText(/18\.500/);
  });

  test("nome hostil aparece como texto e não muda o pedido", async ({ page, api }) => {
    const ruim = `<img src=x onerror=alert(1)>&dias=1#\u202eabc${"M".repeat(40)}`;
    api.mapa["BR/"]!.lugares.unshift({ nome: ruim, total: 99_999 });
    api.mapa[`BR/${ruim}`] = { lugares: [{ nome: ruim, total: 3 }], fora: 0, local: 0, desconhecido: 0 };
    await abrir(page);
    await barra(page, "Brasil").click();
    await expect(barras(page).first()).toContainText("<img src=x onerror=alert(1)>&dias=1#[U+202E]abc");
    await barras(page).first().getByRole("button").click();
    await expect(trilha(page).locator("[aria-current]")).toContainText("<img src=x");
    await expect(barras(page)).toHaveCount(1);
    await expect(cartao(page).locator("img")).toHaveCount(0);
    expect(new URLSearchParams(api.pedidos.filter((p) => p.rota === "GET /api/mapa").at(-1)!.busca).get("estado")).toBe(ruim);
    await page.setViewportSize({ width: 320, height: 640 });
    await semRolagemLateral(page);
  });

  test("a 320 px o mapa inteiro cabe na tela, nos três níveis", async ({ page, api: _ }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await abrir(page);
    const cabe = async () => {
      const { x, width, height } = (await cartao(page).locator("svg[role=img]").boundingBox())!;
      expect(x).toBeGreaterThanOrEqual(0);
      expect(x + width).toBeLessThanOrEqual(320);
      expect(height).toBeLessThanOrEqual(640 * 0.75 + 1);
      await semRolagemLateral(page);
    };
    await cabe();
    for (const nome of ["Brasil", "Santa Catarina"]) {
      await barra(page, nome).click();
      await expect(trilha(page).locator("[aria-current]")).toHaveText(nome);
      await expect(trilha(page).locator("[aria-current]")).toBeInViewport();
      await cabe();
    }
  });

  test("nenhum pedido sai do painel e cada mapa é baixado uma vez", async ({ page, api: _, baseURL }) => {
    const urls: string[] = [];
    page.on("request", (r) => urls.push(r.url()));
    await abrir(page);
    await barra(page, "Brasil").click();
    await barra(page, "Santa Catarina").click();
    await expect(barras(page).first()).toHaveText(/Florianópolis/);
    await trilha(page).getByRole("button", { name: "Mundo" }).click();
    await expect(barras(page).first()).toHaveText(/Brasil/);
    await barra(page, "Brasil").click();
    await expect(barras(page).first()).toHaveText(/São Paulo/);
    expect(urls.filter((u) => new URL(u).origin !== new URL(baseURL!).origin)).toEqual([]);
    expect(urls.map((u) => new URL(u).pathname).filter((u) => u.startsWith("/mapa/"))).toEqual(["/mapa/mundo.json", "/mapa/BR.json"]);
  });

  test("cabem no máximo dez barras, e as outras aparecem rolando, sem esticar a página", async ({ page, api: _ }) => {
    await abrir(page);
    const { cabem, rola, sobra } = await cartao(page).locator(".lugares").evaluate((ul) => ({
      cabem: ul.clientHeight / ul.querySelector("li")!.getBoundingClientRect().height,
      rola: ul.scrollHeight > ul.clientHeight,
      sobra: document.documentElement.scrollHeight - scrollY - ul.closest("section")!.getBoundingClientRect().bottom,
    }));
    expect(cabem).toBeGreaterThan(8.5);
    expect(cabem).toBeLessThanOrEqual(10.05);
    expect(rola).toBe(true);
    expect(sobra).toBeLessThan(120);
  });

  test("com movimento reduzido nada desliza", async ({ page, api: _ }) => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    await abrir(page);
    expect(await cartao(page).locator(".lugar i, .nivel").evaluateAll((l) => l.every((e) => getComputedStyle(e).transitionDuration === "0s"))).toBe(true);
  });
});

const nivel = (...nomes: string[]) => async (page: Page) => {
  await abrir(page);
  for (const nome of nomes) {
    await barra(page, nome).click();
    await expect(trilha(page).locator("[aria-current]")).toHaveText(nome);
  }
  await expect(barras(page).first()).toBeVisible();
  await expect(cartao(page).locator("svg path").first().or(cartao(page).getByText("não tem mapa"))).toBeAttached();
};
const com = (resposta: Resposta) => async (page: Page, api: Api) => {
  api.rotas["GET /api/mapa"] = () => resposta;
  await page.goto("/");
};
capturar({
  "t27-01-mundo": nivel(),
  "t27-02-brasil": nivel("Brasil"),
  "t27-03-santa-catarina": nivel("Brasil", "Santa Catarina"),
  "t27-04-estados-unidos": nivel("Estados Unidos"),
  "t27-05-sem-mapa": nivel("Singapura"),
  "t27-06-vazio": async (page, api) => {
    api.resumo = semVisitas();
    await com(sem)(page, api);
    await expect(cartao(page)).toContainText("Ainda não há visitantes");
  },
  "t27-07-falha": async (page, api) => {
    await com([500, foraDoAr])(page, api);
    await expect(cartao(page).getByRole("alert")).toBeVisible();
  },
});
