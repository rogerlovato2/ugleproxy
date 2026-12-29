import type { Page } from "@playwright/test";
import { Api, expect, janela, LISBOA, muitasVisitas, RECUPERACAO, resumo, SEGREDO, semNada, semRolagemLateral, semVisitas, test, visita } from "./simulada";

const CONVITE = "q3v0nTzL2xY8bWm4KcR1Dg";
const SENHA = "uma frase bem comprida";
const titulo = (page: Page) => page.getByRole("heading", { level: 1 });
const linhas = (page: Page) => page.locator(".visitas li");
const agora = (id: number, caminho: string, mais = {}) => visita(id, caminho, { hora: new Date().toISOString(), ...mais });

/** O desenho do globo agora. */
const foto = (page: Page) => page.evaluate(() => document.querySelector("canvas")!.toDataURL());
async function anda(page: Page) {
  const antes = await foto(page);
  await expect.poll(() => foto(page)).not.toBe(antes);
}
async function parado(page: Page) {
  // Um quadro já pedido ainda pode sair logo depois da parada.
  await page.waitForTimeout(100);
  const antes = await foto(page);
  await page.waitForTimeout(250);
  expect(await foto(page) === antes).toBe(true);
}
/** Quantos pontos do canvas têm uma cor do CSS. */
const pontosDaCor = (page: Page, nome: string) => page.evaluate((n) => {
  const tela = document.querySelector("canvas")!;
  const [r, g, b] = getComputedStyle(tela).getPropertyValue(n).match(/\d+/g)!.map(Number);
  const { data } = tela.getContext("2d")!.getImageData(0, 0, tela.width, tela.height);
  let total = 0;
  for (let i = 0; i < data.length; i += 4) if (data[i] === r && data[i + 1] === g && data[i + 2] === b) total++;
  return total;
}, nome);
/** Onde está a marca do servidor, a partir do centro do globo e em raios. Fora da vista, é null. */
const servidor = (page: Page) => page.evaluate(() => {
  const tela = document.querySelector("canvas")!;
  const [r, g, b] = getComputedStyle(tela).getPropertyValue("--verde").match(/\d+/g)!.map(Number);
  const { data, width, height } = tela.getContext("2d")!.getImageData(0, 0, tela.width, tela.height);
  let [total, x, y] = [0, 0, 0];
  for (let i = 0; i < data.length; i += 4) {
    if (data[i] !== r || data[i + 1] !== g || data[i + 2] !== b) continue;
    total++;
    x += (i / 4) % width;
    y += Math.floor(i / 4 / width);
  }
  const raio = Math.min(width, height) * 0.44;
  return total ? { x: (x / total - width / 2) / raio, y: (y / total - height / 2) / raio } : null;
});
const xDoServidor = async (page: Page) => (await servidor(page))?.x ?? NaN;
/** Arrasta o globo a partir do meio e solta. */
async function arrastar(page: Page, dx: number, dy: number) {
  const { x, y, width, height } = (await page.locator("canvas").boundingBox())!;
  const [a, b] = [x + width / 2, y + height / 2];
  await page.mouse.move(a, b);
  await page.mouse.down();
  await page.mouse.move(a + dx, b + dy, { steps: 4 });
  await page.waitForTimeout(100);
  await page.mouse.up();
}
const pontos = (page: Page) => page.locator(".ponto");
const estadoDosPontos = (page: Page) => pontos(page).evaluateAll((l) => l.map((e) => getComputedStyle(e).animationPlayState));
/** Leva cada ponto quase ao fim do caminho e diz a que destino ele chegou. Fora de todos, é -1. */
const ondeChegam = (page: Page) => pontos(page).evaluateAll((l) => l.map((e) => {
  const a = e.getAnimations()[0]!;
  a.pause();
  a.currentTime = 3599;
  const p = e.getBoundingClientRect();
  return [...document.querySelectorAll(".destino")].map((d) => d.getBoundingClientRect())
    .findIndex((d) => Math.abs(p.x + p.width / 2 - d.x) < 3 && Math.abs(p.y + p.height / 2 - (d.y + d.height / 2)) < 3);
}));
const soltar = (page: Page) => pontos(page).evaluateAll((l) => l.forEach((e) => e.getAnimations()[0]!.play()));
/** Várias visitas de uma vez, sem uma ida ao navegador para cada. */
const enxurrada = (page: Page, quantas: number) => page.evaluate((lista) => lista.forEach((v) => (window as any).fluxos["/api/visitas"].emitir("visita", v)), Array.from({ length: quantas }, (_, i) => visita(100 + i, "/")));
const SETE = [900, 800, 700, 600, 500, 40, 3].map((total, i) => ({ site: `s${i + 1}.exemplo.com.br`, total }));

test.describe("globo", () => {
  const abrir = async (page: Page) => {
    await page.goto("/");
    await expect(linhas(page)).toHaveCount(5);
    await page.locator("canvas").scrollIntoViewIfNeeded();
  };
  const pararGiro = (page: Page) => page.getByRole("button", { name: "Parar giro", exact: true });
  const girar = (page: Page) => page.getByRole("button", { name: "Girar", exact: true });

  test("gira de oeste para leste, como a Terra", async ({ page, api: _ }) => {
    await abrir(page);
    const antes = await xDoServidor(page);
    await page.waitForTimeout(1000);
    // Com o norte para cima, o lado que se vê anda da esquerda para a direita.
    expect(await xDoServidor(page)).toBeGreaterThan(antes + 0.03);
  });

  test("com o giro parado, a visita nova ainda ganha arco e o resto segue", async ({ page, api }) => {
    await abrir(page);
    await pararGiro(page).click();
    await parado(page);
    await api.emitir("/api/visitas", "visita", visita(48, "/com-giro-parado", { status: 502, posicao: LISBOA }));
    await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBeGreaterThan(20);
    await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBe(0);
    await expect(linhas(page).first()).toContainText("/com-giro-parado");
    await expect(page.getByText("Lista pausada.")).toHaveCount(0);
    await expect.poll(() => estadoDosPontos(page)).toEqual([]);
  });

  test("com o giro parado, o arraste vale em qualquer direção e voltar a girar não dá salto", async ({ page, api: _ }) => {
    await abrir(page);
    await pararGiro(page).focus();
    await page.keyboard.press("Enter");
    await expect(girar(page)).toBeFocused();
    await parado(page);
    const antes = (await servidor(page))!;
    await arrastar(page, -60, -40);
    const solto = (await servidor(page))!;
    expect(solto.x).toBeLessThan(antes.x - 0.1);
    expect(solto.y).toBeLessThan(antes.y - 0.1);
    await parado(page);
    await girar(page).press("Enter");
    await expect(pararGiro(page)).toBeFocused();
    const voltou = await xDoServidor(page);
    expect(Math.abs(voltou - solto.x)).toBeLessThan(0.08);
    await expect.poll(() => xDoServidor(page)).toBeGreaterThan(voltou + 0.03);
    // Girando, o arraste também funciona.
    await arrastar(page, -60, 0);
    expect(await xDoServidor(page)).toBeLessThan(voltou);
  });

  test("o arraste chega ao polo", async ({ page, api: _ }) => {
    await abrir(page);
    await pararGiro(page).click();
    await arrastar(page, 0, -160);
    await arrastar(page, 0, -160);
    // Com o polo sul no centro, o servidor, a 24 graus sul, fica a cos(24°) dele.
    const { x, y } = (await servidor(page))!;
    expect(Math.hypot(x, y)).toBeCloseTo(Math.cos((24 * Math.PI) / 180), 1);
  });

  test("parar o giro não perde arco nem a visita que chega na mesma hora", async ({ page, api }) => {
    await abrir(page);
    for (const [i, botao] of [pararGiro(page), girar(page)].entries()) {
      await api.emitir("/api/visitas", "visita", visita(50 + 2 * i, "/antes", { status: 502, posicao: LISBOA }));
      await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBeGreaterThan(20);
      const nova = visita(51 + 2 * i, "/na-hora", { posicao: { lat: 41, lon: -74 } });
      await botao.evaluate(async (b, dados) => {
        (b as HTMLElement).click();
        await Promise.resolve();
        (window as any).fluxos["/api/visitas"].dispatchEvent(new MessageEvent("visita", { data: dados }));
      }, JSON.stringify(nova));
      expect(await pontosDaCor(page, "--texto-ruim")).toBeGreaterThan(0);
      await expect.poll(() => pontosDaCor(page, "--texto-verde")).toBeGreaterThan(20);
      await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBe(0);
      await expect.poll(() => pontosDaCor(page, "--texto-verde")).toBe(0);
    }
  });

  test("gira e para com o botão, ao esconder a aba e ao sair da vista", async ({ page, api: _ }) => {
    await abrir(page);
    await anda(page);
    await pararGiro(page).click();
    await parado(page);
    await girar(page).click();
    await anda(page);

    const esconder = (sim: boolean) => page.evaluate((s) => {
      Object.defineProperty(document, "hidden", { value: s, configurable: true });
      document.dispatchEvent(new Event("visibilitychange"));
    }, sim);
    await esconder(true);
    await parado(page);
    await esconder(false);
    await anda(page);

    await page.evaluate(() => scrollTo(0, document.body.scrollHeight));
    await expect(page.locator("canvas")).not.toBeInViewport();
    await parado(page);
    await page.evaluate(() => scrollTo(0, 0));
    await anda(page);
  });

  test("com redução de movimento fica parado, mas aceita o arraste e o tema novo", async ({ page, api, colorScheme }) => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.goto("/");
    await expect(linhas(page)).toHaveCount(5);
    await page.locator("canvas").scrollIntoViewIfNeeded();
    expect(await pontosDaCor(page, "--mar")).toBeGreaterThan(1000);
    await parado(page);
    // Sem giro sozinho, o botão dele não teria efeito. O da lista continua.
    await expect(page.locator(".globo button:visible")).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Pausar" })).toBeVisible();
    const antes = await foto(page);
    await api.emitir("/api/visitas", "visita", visita(47, "/", { posicao: LISBOA }));
    await parado(page);
    expect(await foto(page) === antes).toBe(true);
    const { x, y, width, height } = (await page.locator("canvas").boundingBox())!;
    await page.mouse.move(x + width / 2, y + height / 2);
    await page.mouse.down();
    await page.mouse.move(x + width / 2 + 80, y + height / 2 + 20, { steps: 3 });
    await page.mouse.up();
    const arrastado = await foto(page);
    expect(arrastado === antes).toBe(false);
    await page.mouse.move(x + 20, y + 20);
    expect(await foto(page) === arrastado).toBe(true);
    await page.getByRole("button", { name: colorScheme === "dark" ? "Tema claro" : "Tema escuro" }).click();
    await expect.poll(async () => await foto(page) === arrastado).toBe(false);
    expect(await pontosDaCor(page, "--mar")).toBeGreaterThan(1000);
  });

  /** Conta os desenhos do globo a partir de agora. */
  const contar = (page: Page) => page.evaluate(() => {
    const w = window as any;
    w.desenhos = 0;
    const limpar = CanvasRenderingContext2D.prototype.clearRect;
    CanvasRenderingContext2D.prototype.clearRect = function (...a) { w.desenhos++; limpar.apply(this, a); };
  });
  const desenhos = (page: Page) => page.evaluate(() => (window as any).desenhos as number);

  test("parado e sem visita nova, o globo não é redesenhado", async ({ page, api }) => {
    await abrir(page);
    await pararGiro(page).click();
    await page.waitForTimeout(100);
    await contar(page);
    await page.waitForTimeout(300);
    expect(await desenhos(page)).toBe(0);
    await api.emitir("/api/visitas", "visita", visita(48, "/", { status: 502, posicao: LISBOA }));
    await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBeGreaterThan(20);
    await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBe(0);
    // O fim do arco é quase transparente e já não tem a cor exata.
    await page.waitForTimeout(1300);
    const fim = await desenhos(page);
    await page.waitForTimeout(300);
    expect(await desenhos(page)).toBe(fim);
    // Outro tema ainda redesenha.
    const antes = await foto(page);
    const { colorScheme } = test.info().project.use;
    await page.getByRole("button", { name: colorScheme === "dark" ? "Tema claro" : "Tema escuro" }).click();
    await expect.poll(async () => await foto(page) === antes).toBe(false);
  });

  test("rolar a página com o dedo no globo devolve a posição de antes", async ({ page, api: _ }) => {
    await abrir(page);
    await pararGiro(page).click();
    await parado(page);
    const antes = await foto(page);
    const tocar = (tipo: string, x: number, y: number, botao = 0) => page.evaluate(([t, x, y, b]) => {
      const tela = document.querySelector("canvas")!;
      tela.setPointerCapture = () => {};
      tela.dispatchEvent(new PointerEvent(t as string, { clientX: x as number, clientY: y as number, button: b as number, pointerType: "touch" }));
    }, [tipo, x, y, botao] as const);
    await tocar("pointerdown", 100, 100);
    await tocar("pointermove", 90, 60);
    await expect.poll(async () => await foto(page) === antes).toBe(false);
    await tocar("pointercancel", 0, 0);
    await expect.poll(async () => await foto(page) === antes).toBe(true);
    // O botão da direita não segura o globo.
    await tocar("pointerdown", 100, 100, 2);
    await tocar("pointermove", 40, 60);
    await page.waitForTimeout(100);
    expect(await foto(page) === antes).toBe(true);
  });

  test("ligar o movimento reduzido apaga os arcos no meio do caminho", async ({ page, api }) => {
    await abrir(page);
    await pararGiro(page).click();
    await api.emitir("/api/visitas", "visita", visita(48, "/", { status: 502, posicao: LISBOA }));
    await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBeGreaterThan(20);
    await page.emulateMedia({ reducedMotion: "reduce" });
    await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBe(0);
  });

  test("só visita com posição ganha arco e a com erro é vermelha", async ({ page, api }) => {
    await page.goto("/");
    await expect(linhas(page)).toHaveCount(5);
    await page.locator("canvas").scrollIntoViewIfNeeded();
    await api.emitir("/api/visitas", "visita", visita(47, "/sem-posicao", { status: 502 }));
    await api.emitir("/api/visitas", "visita", visita(49, "/nao-existe", { status: 404, posicao: LISBOA }));
    await page.waitForTimeout(400);
    expect(await pontosDaCor(page, "--texto-ruim")).toBe(0);
    await api.emitir("/api/visitas", "visita", visita(48, "/com-posicao", { status: 502, posicao: LISBOA }));
    await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBeGreaterThan(20);
    // O arco termina sozinho.
    await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBe(0);
  });

  /** Guarda os nomes de cada quadro, com a borda do texto em pixels do CSS. */
  const lerNomes = (page: Page) => page.evaluate(() => {
    const w = window as any;
    w.quadros = [];
    const { clearRect, fillText } = CanvasRenderingContext2D.prototype;
    CanvasRenderingContext2D.prototype.clearRect = function (...a) { w.quadros.push([]); clearRect.apply(this, a); };
    CanvasRenderingContext2D.prototype.fillText = function (texto, x, y) {
      const css = getComputedStyle(this.canvas).getPropertyValue("--tinta").match(/\d+/g)!.map((n) => Number(n).toString(16).padStart(2, "0")).join("");
      w.quadros.at(-1).push({ texto, x, y, quando: performance.now(), forca: this.globalAlpha, tinta: this.fillStyle === `#${css}`, fonte: this.font, cabe: x >= 0 && x + this.measureText(texto).width <= this.canvas.clientWidth });
      fillText.call(this, texto, x, y);
    };
  });
  type NoGlobo = { texto: string; x: number; y: number; quando: number; forca: number; tinta: boolean; fonte: string; cabe: boolean };
  const noGlobo = (page: Page) => page.evaluate(() => ((window as any).quadros.at(-1) ?? []) as NoGlobo[]);
  const textos = async (page: Page) => (await noGlobo(page)).map((n) => n.texto);

  test("o nome da cidade aparece com a visita, e sem cidade é o país", async ({ page, api }) => {
    await abrir(page);
    await pararGiro(page).click();
    await lerNomes(page);
    await api.emitir("/api/visitas", "visita", visita(48, "/", { pais: "PT", cidade: "Lisbon", posicao: LISBOA }));
    await api.emitir("/api/visitas", "visita", visita(49, "/", { pais: "PT", cidade: "Lisbon", posicao: LISBOA }));
    await expect.poll(() => textos(page)).toEqual(["Lisbon"]);
    expect((await noGlobo(page))[0]).toMatchObject({ tinta: true, cabe: true, fonte: expect.stringMatching(/13px.*Figtree/) });
    // O texto da base não muda a ordem do desenho.
    await api.emitir("/api/visitas", "visita", visita(50, "/", { pais: "PT", posicao: LISBOA }));
    await expect.poll(() => textos(page)).toEqual(["🇵🇹\u00a0Portugal"]);
    await api.emitir("/api/visitas", "visita", visita(51, "/", { pais: "PT", cidade: "<b>\u202ex", posicao: LISBOA }));
    await expect.poll(() => textos(page)).toEqual(["<b>[U+202E]x"]);
    // Com estado, sem o país. Só com o estado, continua o país.
    await api.emitir("/api/visitas", "visita", visita(52, "/", { pais: "US", cidade: "Mountain View", estado: "Calif\u202e", posicao: LISBOA }));
    await expect.poll(() => textos(page)).toEqual(["Mountain View, Calif[U+202E]"]);
    await api.emitir("/api/visitas", "visita", visita(53, "/", { cidade: "Porto Alegre", estado: "Rio Grande do Sul", posicao: LISBOA }));
    await expect.poll(() => textos(page)).toEqual(["Porto Alegre, RS"]);
    await api.emitir("/api/visitas", "visita", visita(54, "/", { pais: "PT", estado: "Lisbon", posicao: LISBOA }));
    await expect.poll(() => textos(page)).toEqual(["🇵🇹\u00a0Portugal"]);
  });

  /** Onde está, na página, o ponto de um nome escrito à direita dele. */
  const pontoDe = async (page: Page, texto: string) => {
    const nome = (await noGlobo(page)).find((n) => n.texto === texto)!;
    const { x, y } = (await page.locator("canvas").boundingBox())!;
    return { x: x + nome.x - 12, y: y + nome.y };
  };
  const cursor = (page: Page) => page.locator("canvas").evaluate((e) => getComputedStyle(e).cursor);
  const semNome = (page: Page) => expect.poll(() => textos(page), { timeout: 15_000 }).toEqual([]);
  /** Dois lugares quase em cima do servidor. O nome de Santos, que chegou depois, tira o do outro. */
  const vizinhos = async (page: Page, api: Api) => {
    await abrir(page);
    await pararGiro(page).click();
    await lerNomes(page);
    await api.emitir("/api/visitas", "visita", visita(48, "/", { cidade: "São José dos Campos", posicao: { lat: -23, lon: -46 } }));
    await expect.poll(() => textos(page)).toEqual(["São José dos Campos"]);
    const ponto = await pontoDe(page, "São José dos Campos");
    await api.emitir("/api/visitas", "visita", visita(49, "/", { cidade: "Santos", posicao: { lat: -24, lon: -46 } }));
    await expect.poll(() => textos(page)).toEqual(["Santos"]);
    return ponto;
  };

  test("o nome fica depois do arco, some em 8 segundos e volta com o mouse", async ({ page, api }) => {
    test.slow();
    await abrir(page);
    await pararGiro(page).click();
    await lerNomes(page);
    await api.emitir("/api/visitas", "visita", visita(48, "/", { status: 502, pais: "PT", cidade: "Lisbon", posicao: LISBOA }));
    await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBeGreaterThan(20);
    const { x, y } = await pontoDe(page, "Lisbon");
    await page.waitForTimeout(4200);
    expect(await pontosDaCor(page, "--texto-ruim")).toBe(0);
    expect(await textos(page)).toEqual(["Lisbon"]);
    await semNome(page);
    const vistos = await page.evaluate(() => (window as any).quadros.flat() as NoGlobo[]);
    expect(vistos.at(-1)!.quando - vistos[0]!.quando).toBeGreaterThan(7500);
    expect(vistos.at(-1)!.forca).toBeLessThan(0.3);
    expect(vistos.filter((n) => n.quando - vistos[0]!.quando < 6500).every((n) => n.forca === 1)).toBe(true);

    await page.mouse.move(x + 8, y + 8);
    await expect.poll(() => textos(page)).toEqual(["Lisbon"]);
    expect((await noGlobo(page))[0]!.forca).toBe(1);
    expect(await cursor(page)).toBe("pointer");
    // No mesmo lugar, mexer o mouse não muda o desenho.
    const quadros = () => page.evaluate(() => (window as any).quadros.length as number);
    const antes = await quadros();
    await page.mouse.move(x + 2, y + 2, { steps: 5 });
    await page.waitForTimeout(200);
    expect(await quadros()).toBe(antes);
    await page.mouse.move(x - 40, y + 40);
    await expect.poll(() => textos(page)).toEqual([]);
    expect(await cursor(page)).toBe("grab");
    // Com o globo girando, o lugar sai de baixo do mouse parado.
    await page.mouse.move(x, y);
    await expect.poll(() => textos(page)).toEqual(["Lisbon"]);
    await girar(page).focus();
    await page.keyboard.press("Enter");
    await semNome(page);
    expect(await cursor(page)).toBe("grab");
  });

  test("o lugar apontado perto do servidor ganha do vizinho, e arrastar não mostra nome", async ({ page, api }) => {
    const { x, y } = await vizinhos(page, api);
    await page.mouse.move(x, y);
    await expect.poll(() => textos(page)).toEqual(["São José dos Campos"]);
    await page.mouse.down();
    await page.mouse.move(x + 20, y, { steps: 4 });
    await expect.poll(() => textos(page)).toEqual(["Santos"]);
    expect(await cursor(page)).toBe("grabbing");
    await page.mouse.move(x, y, { steps: 4 });
    await page.waitForTimeout(100);
    expect(await textos(page)).toEqual(["Santos"]);
    await page.mouse.up();
    await expect.poll(() => textos(page)).toEqual(["São José dos Campos"]);
    // Fora do globo não há lugar apontado.
    await titulo(page).hover();
    await expect.poll(() => textos(page)).toEqual(["Santos"]);
  });

  test("um toque curto mostra o nome por 8 segundos, e arrastar ou rolar não", async ({ page, api }, info) => {
    test.skip(!info.project.use.hasTouch, "só em tela de toque");
    test.slow();
    const { x, y } = await vizinhos(page, api);
    const dedo = (tipo: string, dx: number) => page.locator("canvas").evaluate((tela, [tipo, x, y]) => {
      tela.setPointerCapture = () => {};
      tela.dispatchEvent(new PointerEvent(tipo as string, { clientX: x as number, clientY: y as number, button: 0, pointerType: "touch" }));
    }, [tipo, x + dx, y] as const);
    for (const fim of ["pointerup", "pointercancel"]) {
      await dedo("pointerdown", 0);
      await dedo("pointermove", 20);
      await dedo("pointermove", 0);
      await dedo(fim, 0);
      await page.waitForTimeout(100);
      expect(await textos(page)).toEqual(["Santos"]);
    }
    await semNome(page);
    await page.touchscreen.tap(x, y);
    await expect.poll(() => textos(page)).toEqual(["São José dos Campos"]);
    await page.waitForTimeout(5000);
    expect(await textos(page)).toEqual(["São José dos Campos"]);
    await semNome(page);
    await page.touchscreen.tap(x, y);
    await expect.poll(() => textos(page)).toEqual(["São José dos Campos"]);
    await page.touchscreen.tap(x - 80, y);
    await expect.poll(() => textos(page)).toEqual([]);
  });

  test("ligar o movimento reduzido apaga também os nomes", async ({ page, api }) => {
    await vizinhos(page, api);
    await page.emulateMedia({ reducedMotion: "reduce" });
    await expect.poll(() => textos(page)).toEqual([]);
  });

  test("nome comprido é cortado para caber no globo em 320 px", async ({ page, api }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await abrir(page);
    await pararGiro(page).click();
    await lerNomes(page);
    await api.emitir("/api/visitas", "visita", visita(48, "/", { cidade: "Santos", posicao: { lat: -24, lon: -46 } }));
    await api.emitir("/api/visitas", "visita", visita(49, "/", { cidade: "Vila ".repeat(16).trim(), posicao: { lat: -24, lon: -48 } }));
    await expect.poll(async () => (await textos(page)).join("|")).toMatch(/^(Vila )+Vil?a?…\|Santos$/);
    expect((await noGlobo(page)).every((n) => n.cabe)).toBe(true);
  });

  test("desenha na densidade da tela", async ({ browser, baseURL }, info) => {
    test.skip(!info.project.name.endsWith("claro"), "o tema não muda a densidade");
    const contexto = await browser.newContext({ deviceScaleFactor: 2, ignoreHTTPSErrors: true, baseURL });
    const page = await contexto.newPage();
    await new Api(page).ligar();
    await page.goto("/");
    await expect.poll(() => page.evaluate(() => { const c = document.querySelector("canvas"); return c && c.width / c.clientWidth; })).toBeCloseTo(2, 1);
    await contexto.close();
  });

  test("explica quando não sabe onde o servidor está", async ({ page, api }) => {
    const aviso = page.locator(".sem-posicao");
    api.resumo = resumo({ servidor: { pais: "BR", posicao: null } });
    await page.goto("/");
    await expect(aviso).toHaveText("Sem a posição do servidor, o globo não mostra os arcos.");
    api.resumo = resumo({ servidor: null, paises: [{ pais: "", total: 10 }] });
    await page.reload();
    await expect(aviso).toHaveText("Sem a base de localização, o globo não mostra os hits.");
    api.resumo = resumo();
    await page.reload();
    await expect(page.locator("canvas")).toBeVisible();
    await expect(aviso).toHaveCount(0);
  });
});

test.describe("painel", () => {
  test("com site em pausa, a frase do topo não diz que todos respondem", async ({ page, api }) => {
    const topo = page.locator(".topo-tela");
    for (const [em_pausa, texto] of [[1, "1 site em pausa"], [2, "2 sites em pausa"]] as const) {
      api.resumo = resumo({ geral: { estado: "ok", problemas: [], em_pausa } });
      await page.goto("/");
      await expect(titulo(page)).toHaveText(texto);
      await expect(topo).toContainText("Fora isso, tudo funcionando.");
      await expect(topo).not.toContainText("Os sites respondem");
    }
  });

  test("certificado enviado perto do fim pede um novo, com ou sem site", async ({ page, api }) => {
    const causa = { erro: "este certificado não renova sozinho", acao: "Envie um novo em Certificados.", detalhe: "" };
    const solto = { tipo: "certificado" as const, site_id: 0, endereco: "meu.exemplo.net", causa, enviar_novo: 41 };
    api.resumo = resumo({ geral: { estado: "atencao", em_pausa: 0, problemas: [solto] } });
    await page.goto("/");
    await expect(titulo(page)).toHaveText("Um certificado precisa de atenção");
    await expect(page.getByText("cópia de segurança")).toHaveCount(0);
    api.resumo = resumo({ geral: { estado: "atencao", em_pausa: 0, problemas: [solto, { ...solto, endereco: "outro.exemplo.net", enviar_novo: 0 }, { ...solto, site_id: 1, endereco: "hello.exemplo.com.br", enviar_novo: 42 }] } });
    await page.reload();
    await expect(titulo(page)).toHaveText("hello.exemplo.com.br precisa de atenção");
    await expect(page.locator(".aviso.erro")).toHaveCount(3);
    await expect(page.getByRole("link", { name: "Ver em Certificados" })).toHaveCount(1);
    await expect(page.getByRole("link", { name: "Enviar um novo" })).toHaveCount(2);
    await page.getByRole("link", { name: "Enviar um novo" }).first().click();
    await expect(titulo(page)).toHaveText("Certificados");
  });

  test("Tentar de novo na primeira carga mostra que está tentando", async ({ page, api }) => {
    const falha: [number, unknown] = [500, { erro: "o banco de dados não respondeu", acao: "Tente de novo em instantes." }];
    api.rotas["GET /api/resumo"] = () => falha;
    await page.goto("/");
    const alerta = page.getByRole("alert").filter({ hasText: "O banco de dados não respondeu" });
    await expect(alerta).toBeVisible();
    const soltar = api.segurar("GET /api/resumo", falha);
    await page.getByRole("button", { name: "Tentar de novo" }).click();
    await expect(alerta).toHaveCount(0);
    await expect(page.locator(".osso").first()).toBeVisible();
    soltar();
    await expect(alerta).toBeVisible();
  });

  test("números e países vêm do resumo", async ({ page, api: _ }) => {
    await page.goto("/");
    await expect(page.locator(".numeros dd")).toHaveText(["12.480", "99,2%", "6"]);
    await expect(page.locator(".paises li")).toHaveText(["🇧🇷Brasil8.940", "🇺🇸Estados Unidos1.610", "🇵🇹Portugal720", "🇩🇪Alemanha540", "🇦🇷Argentina410", "🇯🇵Japão120", "Rede local90", "Desconhecido50"]);
    await expect(linhas(page).nth(1)).toContainText("Lisbon - 🇵🇹 Portugal");
    await expect(linhas(page).nth(4).locator("small")).toHaveText(/:\d\d,\s+Rede local, 192/);
    // A bandeira não muda onde o nome começa nem chega ao leitor de tela.
    const comecos = await page.locator(".paises li div > span").evaluateAll((l) => l.map((e) => {
      const nome = document.createRange();
      nome.selectNodeContents(e.lastChild!);
      return Math.round(nome.getBoundingClientRect().x);
    }));
    expect(new Set(comecos).size).toBe(1);
    const lido = await page.locator("main").ariaSnapshot();
    expect(lido).toContain("Brasil");
    expect(lido).not.toMatch(/\p{RI}/u);
    await page.getByRole("link", { name: "Ver todos" }).click();
    await expect(titulo(page)).toHaveText("Tráfego");
  });

  test.describe("países", () => {
    const CODIGOS = ["BR", "US", "PT", "DE", "AR", "JP", "FR", "IT", "ES", "MX", "CL", "UY", "PY", "PE", "CO", "CA", "GB", "IE", "NL", "BE", "CH", "SE", "NO"];
    const muitos = () => [...CODIGOS.map((pais, i) => ({ pais, total: 1000 - i * 10 })), { pais: "local", total: 300 }, { pais: "T1", total: 25 }, { pais: "", total: 15 }];
    const area = (page: Page) => page.locator(".paises ul");
    const rolado = (page: Page) => area(page).evaluate((e) => e.scrollTop);
    const altura = (page: Page) => area(page).evaluate((e) => e.getBoundingClientRect().height);
    const comPaises = async (page: Page, api: Api, paises: ReturnType<typeof muitos>) => {
      api.resumo = resumo({ paises });
      await page.goto("/");
      await expect(page.locator(".paises li").first()).toBeVisible();
      await page.evaluate(() => document.fonts.ready);
    };

    test("os 25 aparecem, sem Outros, e o quadro fica do tamanho de seis", async ({ page, api }) => {
      await comPaises(page, api, muitos().slice(0, 6));
      const [seis, quadro] = [await altura(page), await page.locator(".mundo").evaluate((e) => e.getBoundingClientRect().height)];
      expect(await area(page).evaluate((e) => e.scrollHeight - e.clientHeight)).toBe(0);
      await comPaises(page, api, muitos());
      const itens = page.locator(".paises li");
      await expect(itens).toHaveCount(25);
      await expect(itens.filter({ hasText: "Outros" })).toHaveCount(0);
      // Os dois códigos sem nome viram uma linha só.
      await expect(itens.last()).toHaveText("Desconhecido40");
      const totais = await page.locator(".paises li b").allTextContents();
      const numeros = totais.map((t) => Number(t.replace(".", "")));
      expect(numeros).toEqual([...numeros].sort((a, b) => b - a));
      expect(numeros.reduce((a, b) => a + b)).toBe(muitos().reduce((a, p) => a + p.total, 0));
      expect(await altura(page)).toBeCloseTo(seis, 0);
      expect(await page.locator(".mundo").evaluate((e) => e.getBoundingClientRect().height)).toBeCloseTo(quadro, 0);
      await page.setViewportSize({ width: 320, height: 640 });
      await semRolagemLateral(page);
      expect(await area(page).evaluate((e) => e.scrollWidth - e.clientWidth)).toBe(0);
    });

    test("a barra fica à vista sem rolar e nenhum número fica embaixo dela", async ({ playwright, colorScheme, viewport, baseURL }, info) => {
      // O navegador dos testes esconde toda barra de rolagem: este é aberto sem isso.
      const navegador = await playwright.chromium.launch({ ignoreDefaultArgs: ["--hide-scrollbars"] });
      try {
        const page = await navegador.newPage({ baseURL, ignoreHTTPSErrors: true, locale: "pt-BR", colorScheme, viewport });
        const api = new Api(page);
        await api.ligar();
        const medir = () => area(page).evaluate((e: HTMLElement) => ({
          barra: e.offsetWidth - e.clientWidth,
          sobra: e.getBoundingClientRect().left + e.clientWidth - Math.max(...[...e.querySelectorAll("b")].map((b) => b.getBoundingClientRect().right)),
          numeros: e.querySelector("b")!.getBoundingClientRect().right,
        }));
        await comPaises(page, api, muitos().slice(0, 3));
        const tres = await medir();
        expect(tres.barra).toBe(0);
        await comPaises(page, api, muitos());
        const todos = await medir();
        expect(todos.barra).toBe(8);
        expect(todos.sobra).toBeGreaterThanOrEqual(7);
        expect(todos.numeros).toBeCloseTo(tres.numeros, 0);
        if (process.env.CAPTURAS) await page.locator(".mundo").screenshot({ path: `${process.env.CAPTURAS}/t21-barra-${info.project.name}.png` });
      } finally {
        await navegador.close();
      }
    });

    test("rola com o mouse e com o teclado, e um resumo novo não tira do lugar", async ({ page, api }) => {
      await page.clock.install();
      await comPaises(page, api, muitos());
      const lista = page.getByRole("list", { name: "Hits por país" });
      await lista.hover();
      await page.mouse.wheel(0, 120);
      await expect.poll(() => rolado(page)).toBeGreaterThan(50);
      await page.getByRole("button", { name: /^(Parar giro|Girar)$/ }).focus();
      await page.keyboard.press("Tab");
      await expect(lista).toBeFocused();
      expect(await lista.evaluate((e) => getComputedStyle(e).outlineStyle)).toBe("solid");
      await page.keyboard.press("End");
      // O navegador para em um pixel inteiro: o fim pode ficar a menos de 1 px.
      await expect.poll(() => lista.evaluate((e) => Math.abs(e.scrollHeight - e.clientHeight - e.scrollTop))).toBeLessThanOrEqual(1);
      await lista.evaluate((e) => { e.scrollTop = 400; });
      // Quem estava à vista vai para o topo: a rolagem não segue a linha.
      const novos = muitos();
      novos.splice(0, 0, { ...novos.splice(9, 1)[0]!, total: 5000 });
      api.resumo = resumo({ paises: novos });
      await page.clock.runFor(16_000);
      await expect(page.locator(".paises li").first()).toHaveText("🇲🇽México5.000");
      expect(await rolado(page)).toBe(400);
      await expect(lista).toBeFocused();
    });

    test("só a rede local tem o desenho do switch, alinhado e fora do leitor de tela", async ({ page, api }) => {
      await comPaises(page, api, [{ pais: "BR", total: 30 }, { pais: "local", total: 20 }, { pais: "", total: 10 }]);
      const desenho = page.locator(".paises li svg");
      await expect(desenho).toHaveCount(1);
      await expect(page.locator(".paises li").filter({ has: page.locator("svg") })).toHaveText("Rede local20");
      await expect(linhas(page)).toHaveCount(5);
      await expect(linhas(page).locator("svg")).toHaveCount(1);
      await expect(linhas(page).filter({ has: page.locator("svg") }).locator("small")).toHaveText(/:\d\d,\s+Rede local, 192/);
      for (const lista of [".paises", ".visitas"]) {
        const visto = await page.locator(`${lista} svg`).evaluate((e) => {
          const [cor, verde] = [e, document.querySelector(".logo svg")!].map((i) => getComputedStyle(i).color);
          return { verde: cor === verde, fundo: getComputedStyle(e).fill, escondido: !!e.closest("[aria-hidden=true]") };
        });
        expect(visto).toEqual({ verde: true, fundo: "none", escondido: true });
      }
      const comecos = await page.locator(".paises li div > span").evaluateAll((l) => l.map((e) => {
        const nome = document.createRange();
        nome.selectNodeContents(e.lastChild!);
        return Math.round(nome.getBoundingClientRect().x);
      }));
      expect(new Set(comecos).size).toBe(1);
      // No meio da altura do nome, como a bandeira.
      const alturas = await desenho.evaluate((e) => [e, e.closest("div")!].map((x) => { const r = x.getBoundingClientRect(); return r.top + r.height / 2; }));
      expect(Math.abs(alturas[0]! - alturas[1]!)).toBeLessThanOrEqual(2);
      if (process.env.CAPTURAS) await page.locator(".paises").screenshot({ path: `${process.env.CAPTURAS}/t22-${test.info().project.name}.png` });
    });

    test("o desenho do switch não se separa do nome na quebra de linha", async ({ page, api }) => {
      // Cada comprimento põe o desenho em outro ponto da linha.
      api.visitas = Array.from({ length: 40 }, (_, i) => visita(50 - i, `/${i}`, { pais: "local", cidade: "i".repeat(i + 1) }));
      await page.setViewportSize({ width: 320, height: 640 });
      await page.goto("/trafego");
      await expect(linhas(page)).toHaveCount(40);
      const separados = () => page.locator(".visitas .bandeira").evaluateAll((l) => l.filter((e) => {
        const nome = document.createRange();
        nome.setStart(e.nextSibling!, 0);
        nome.setEnd(e.nextSibling!, 1);
        return Math.abs(nome.getBoundingClientRect().bottom - e.firstElementChild!.getBoundingClientRect().bottom) > 6;
      }).length);
      expect(await separados()).toBe(0);
    });

    test("três não rolam, não recebem o foco nem deixam espaço vazio", async ({ page, api }) => {
      await comPaises(page, api, muitos().slice(0, 3));
      await expect(page.getByRole("list", { name: "Hits por país" })).toHaveCount(0);
      expect(await area(page).getAttribute("tabindex")).toBeNull();
      const linha = await page.locator(".paises li").first().evaluate((e) => e.getBoundingClientRect().height);
      expect(await altura(page)).toBeCloseTo(3 * linha, 0);
      await page.getByRole("button", { name: /^(Parar giro|Girar)$/ }).focus();
      await page.keyboard.press("Tab");
      await expect(area(page)).not.toBeFocused();
    });
  });

  test("Pausar para o caminho e a lista, e o globo continua", async ({ page, api }) => {
    await page.goto("/");
    await expect(linhas(page)).toHaveCount(5);
    await api.emitir("/api/visitas", "visita", visita(60, "/antes-da-pausa"));
    await page.getByRole("button", { name: "Pausar" }).click();
    await expect(page.getByText("Lista pausada.")).toBeVisible();
    expect(await estadoDosPontos(page)).toEqual(["paused"]);
    await page.locator("canvas").scrollIntoViewIfNeeded();
    await anda(page);
    await api.emitir("/api/visitas", "visita", visita(47, "/na-pausa", { status: 502, posicao: LISBOA }));
    await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBeGreaterThan(20);
    await expect.poll(() => pontosDaCor(page, "--texto-ruim")).toBe(0);
    await expect(page.getByText("/na-pausa")).toHaveCount(0);
    await page.waitForTimeout(3700);
    expect(await estadoDosPontos(page)).toEqual(["paused"]);
    await page.getByRole("button", { name: "Continuar" }).click();
    expect(await estadoDosPontos(page)).toEqual(["running"]);
    await expect(pontos(page)).toHaveCount(0);
    await expect(linhas(page).first()).toContainText("/na-pausa");
  });

  test("Pausar só aparece quando há o que pausar", async ({ page, api }) => {
    const pausar = page.getByRole("button", { name: "Pausar" });
    api.resumo = semNada();
    await page.goto("/");
    await expect(page.getByText("Nenhum site por aqui ainda")).toBeVisible();
    await expect(pausar).toHaveCount(0);
    api.resumo = semVisitas();
    api.visitas = [];
    await page.reload();
    await expect(page.getByText("Nenhum hit ainda.")).toBeVisible();
    await expect(pausar).toHaveCount(0);
    await api.emitir("/api/visitas", "visita", visita(47, "/primeira"));
    await expect(pausar).toBeVisible();
  });

  test("pausar antes da primeira visita também para o caminho", async ({ page, api }) => {
    api.resumo = semVisitas();
    await page.clock.install();
    await page.goto("/");
    await page.getByRole("button", { name: "Pausar" }).click();
    api.resumo = resumo();
    await page.clock.runFor(16_000);
    await expect(page.locator(".destino")).toHaveCount(3);
    await api.emitir("/api/visitas", "visita", visita(47, "/na-pausa"));
    await expect(pontos(page)).toHaveCount(0);
    await page.getByRole("button", { name: "Continuar" }).click();
    await api.emitir("/api/visitas", "visita", visita(48, "/depois"));
    await expect(pontos(page)).toHaveCount(1);
  });

  test("zerado em outra aba, a lista esvazia mesmo pausada e o número que recomeça aparece", async ({ page, api }) => {
    await page.clock.install();
    await page.goto("/");
    await expect(linhas(page)).toHaveCount(5);
    await page.getByRole("button", { name: /^Pausar/ }).click();
    api.resumo = semVisitas();
    await api.emitir("/api/visitas", "recentes", []);
    await expect(linhas(page)).toHaveCount(0);
    await page.getByRole("button", { name: /^Continuar/ }).click();
    // O mesmo número de uma visita que estava na lista.
    await api.emitir("/api/visitas", "visita", visita(1, "/recomeco"));
    await expect(linhas(page)).toHaveCount(1);
    await expect(linhas(page)).toHaveClass("nova");
    await page.clock.runFor(16_000);
    await expect(page.locator(".numeros dd")).toHaveText(["0", "0", "0"]);
  });

  // O número da primeira visita congelada, 46, pode já ter sido usado de novo.
  for (const ate of [2, 60]) {
    test(`zerado com o canal caído, a lista pausada não guarda o que foi apagado, com ${ate} visitas novas`, async ({ page, api }) => {
      await page.goto("/");
      await expect(linhas(page)).toHaveCount(5);
      await page.getByRole("button", { name: /^Pausar/ }).click();
      // Só reconectar não mexe na lista pausada.
      await api.emitir("/api/visitas", "recentes", [visita(47, "/na-pausa"), ...api.visitas]);
      await expect(linhas(page).filter({ hasText: "/sobre" })).toHaveCount(1);
      await expect(page.getByText("/na-pausa")).toHaveCount(0);
      await api.derrubar("/api/visitas");
      await api.voltar("/api/visitas");
      await api.emitir("/api/visitas", "recentes", Array.from({ length: Math.min(ate, 50) }, (_, i) => visita(ate - i, `/nova-${ate - i}`, { hora: new Date(Date.now() - i).toISOString() })));
      await expect(linhas(page).first()).toContainText(`/nova-${ate}`);
      await expect(page.getByText("/sobre")).toHaveCount(0);
    });
  }

  test("sair do Painel e do Tráfego fecha o canal ao vivo", async ({ page, api: _ }) => {
    for (const caminho of ["/", "/trafego"]) {
      await page.goto(caminho);
      await expect(linhas(page).first()).toBeVisible();
      await page.evaluate(() => { (window as any).canal = (window as any).fluxos["/api/visitas"]; });
      const estado = () => page.evaluate(() => (window as any).canal.readyState);
      expect(await estado()).toBe(1);
      await page.getByRole("link", { name: "Sites", exact: true }).click();
      await expect(titulo(page)).toHaveText("Sites");
      expect(await estado()).toBe(2);
    }
  });

  test("menu por teclado, na ordem que se vê, com nome e foco visível em tudo", async ({ page, api }, info) => {
    await page.goto("/sites");
    await expect(titulo(page)).toBeFocused();
    const nomes: string[] = [];
    for (let i = 0; i < 11; i++) {
      await page.keyboard.press("Shift+Tab");
      const { nome, contorno } = await page.evaluate(() => {
        const e = document.activeElement!;
        return { nome: e.getAttribute("aria-label") ?? e.textContent!, contorno: getComputedStyle(e).outlineStyle };
      });
      expect(contorno).toBe("solid");
      nomes.unshift(nome);
    }
    const temas = ["Idioma", "Tema claro", "Tema escuro", "Igual ao computador"];
    const telas = ["Painel", "Sites", "Tráfego", "Usuários", "Certificados", "Configurações"];
    expect(nomes).toEqual(info.project.name.startsWith("celular") ? [...temas, "Sair", ...telas] : [...telas, "Sair", ...temas]);
    await expect(page.getByRole("link", { name: "Sites" })).toHaveAttribute("aria-current", "page");
    await page.getByRole("button", { name: "Sair" }).focus();
    await page.keyboard.press("Enter");
    await expect(titulo(page)).toHaveText("Entrar no painel");
    expect(api.quantos("POST /api/sair")).toBe(1);
  });

  test("quem entra cai no Painel, seja qual for o endereço aberto", async ({ page, api }) => {
    api.inicio.sessao = false;
    await page.goto("/sites");
    await page.getByLabel("Usuário").fill("ana");
    await page.getByLabel("Senha").fill(SENHA);
    await page.keyboard.press("Enter");
    await expect(titulo(page)).toHaveText("Tudo funcionando");
    expect(new URL(page.url()).pathname).toBe("/");
  });

  test("gestor sem token no domínio é mandado a um administrador", async ({ page, api }) => {
    api.papel = "gestor";
    await page.goto("/sites");
    await page.getByRole("button", { name: "Adicionar site" }).click();
    await page.getByLabel("Endereço do site").fill("hello.exemplo.com.br");
    await page.getByLabel("Onde ele está rodando").fill("https://192.0.2.20:3000");
    await page.keyboard.press("Tab");
    await expect(page.getByText("Peça a um administrador.")).toBeVisible();
    await expect(page.getByLabel("Token da Cloudflare")).toHaveCount(0);
    await expect(page.getByRole("button", { name: /Continuar|Publicar/ })).toHaveCount(0);
    await expect(page.getByLabel("Endereço do site")).toHaveValue("hello.exemplo.com.br");
  });
});

test.describe("caminho das visitas", () => {
  const abrir = async (page: Page, api: Api, sites = SETE) => {
    api.resumo = resumo({ sites });
    await page.goto("/");
    await expect(linhas(page)).toHaveCount(5);
    await expect(page.locator(".destino")).toHaveCount(Math.min(6, sites.length));
  };
  const visitar = (api: Api, id: number, site: string) => api.emitir("/api/visitas", "visita", visita(id, "/", { site }));

  test("sem visita nova fica parado, e as recentes não contam", async ({ page, api }) => {
    await abrir(page, api);
    await page.waitForTimeout(300);
    await expect(pontos(page)).toHaveCount(0);
  });

  test("cada visita leva um ponto ao destino dela, uma vez só", async ({ page, api }) => {
    await abrir(page, api);
    await visitar(api, 60, "s2.exemplo.com.br");
    await expect(pontos(page)).toHaveCount(1);
    await expect(pontos(page)).toBeVisible();
    expect(await ondeChegam(page)).toEqual([1]);
    // Do sexto em diante, a faixa é a de Outros.
    await visitar(api, 61, "s6.exemplo.com.br");
    await visitar(api, 62, "s7.exemplo.com.br");
    await visitar(api, 63, "ainda-fora-do-resumo.exemplo.com.br");
    await expect(linhas(page).first()).toContainText("ainda-fora-do-resumo");
    expect(await ondeChegam(page)).toEqual([1, 5, 5]);
    await soltar(page);
    await expect(pontos(page)).toHaveCount(0);
  });

  test("o ponto sai do começo e some sozinho no fim", async ({ page, api }) => {
    await abrir(page, api);
    await visitar(api, 60, "s1.exemplo.com.br");
    await expect(pontos(page)).toHaveCount(1);
    await expect(pontos(page)).toHaveCount(0);
  });

  test("uma enxurrada de visitas para em 40 pontos, que somem", async ({ page, api }) => {
    await abrir(page, api, resumo().sites);
    await enxurrada(page, 200);
    await expect(pontos(page)).toHaveCount(40);
    await expect(pontos(page)).toHaveCount(0);
  });

  test("com redução de movimento não junta pontos, e ligar no meio esconde os que estão no ar", async ({ page, api }) => {
    await abrir(page, api, resumo().sites);
    await enxurrada(page, 3);
    await expect(pontos(page)).toHaveCount(3);
    await page.emulateMedia({ reducedMotion: "reduce" });
    await expect(pontos(page).first()).toBeHidden();
    await expect(pontos(page)).toHaveCount(0);
    await enxurrada(page, 3);
    await page.waitForTimeout(100);
    await expect(pontos(page)).toHaveCount(0);
  });

  test("com a aba escondida não junta pontos", async ({ page, api }) => {
    await abrir(page, api, resumo().sites);
    await page.evaluate(() => Object.defineProperty(document, "hidden", { value: true, configurable: true }));
    await enxurrada(page, 3);
    await page.waitForTimeout(100);
    await expect(pontos(page)).toHaveCount(0);
  });

  test("mudar a largura ou o resumo não reinicia nem prende o ponto no ar", async ({ page, api }) => {
    await page.clock.install();
    await abrir(page, api);
    await visitar(api, 60, "s2.exemplo.com.br");
    await expect(pontos(page)).toHaveCount(1);
    await pontos(page).evaluate((e) => {
      const a = e.getAnimations()[0]!;
      a.pause();
      a.currentTime = 1000;
      (window as any).animacao = a;
    });
    const mesma = () => pontos(page).evaluateAll((l) => l.map((e) => e.getAnimations()[0] === (window as any).animacao && e.getAnimations()[0]!.currentTime));
    for (const width of [320, 1100]) {
      await page.setViewportSize({ width, height: 800 });
      await expect.poll(() => page.evaluate(() => document.querySelector(".fluxo svg")!.clientWidth === document.querySelector(".fluxo")!.clientWidth)).toBe(true);
      expect(await mesma()).toEqual([1000]);
    }
    // O site cai para fora dos cinco primeiros: o ponto segue para Outros.
    api.resumo = resumo({ sites: [...SETE.filter((s) => s.site !== "s2.exemplo.com.br"), { site: "s2.exemplo.com.br", total: 1 }] });
    await page.clock.runFor(16_000);
    await expect(page.locator(".destino").nth(1)).toContainText("s3.exemplo.com.br");
    expect(await mesma()).toEqual([1000]);
    expect(await ondeChegam(page)).toEqual([5]);
    // O site some do resumo: o ponto se esconde e ainda termina.
    api.resumo = resumo();
    await page.clock.runFor(16_000);
    await expect(page.locator(".destino")).toHaveCount(3);
    await expect(pontos(page)).toBeHidden();
    await soltar(page);
    await expect(pontos(page)).toHaveCount(0);
  });

  const outros = (page: Page) => page.locator(".fluxo").getByRole("button");
  const itens = (page: Page) => janela(page).getByRole("listitem");

  test("Outros sites abre a lista com as visitas de cada um, pelo teclado", async ({ page, api }) => {
    await abrir(page, api);
    await expect(outros(page)).toHaveCount(1);
    await expect(outros(page)).toHaveAccessibleName(/Outros sites\s*43 hits/);
    await page.getByRole("button", { name: /^Pausar/ }).focus();
    await page.keyboard.press("Tab");
    await expect(outros(page)).toBeFocused();
    expect(await outros(page).evaluate((e) => getComputedStyle(e).outlineStyle)).toBe("solid");
    await page.keyboard.press("Enter");
    await expect(janela(page)).toHaveAccessibleName("Outros sites");
    await expect(janela(page).getByText("Últimas 24 horas")).toBeVisible();
    await expect(itens(page)).toHaveText([/^s6\.exemplo\.com\.br\s*40 hits$/, /^s7\.exemplo\.com\.br\s*3 hits$/]);
    await page.keyboard.press("Escape");
    await expect(janela(page)).toHaveCount(0);
    await expect(outros(page)).toBeFocused();
    await page.keyboard.press("Space");
    await janela(page).getByRole("button", { name: "Fechar" }).click();
    await expect(outros(page)).toBeFocused();
  });

  test("a janela acompanha o resumo e continua de pé quando Outros deixa de existir", async ({ page, api }) => {
    await page.clock.install();
    await abrir(page, api);
    await outros(page).click();
    api.resumo = resumo({ sites: [...SETE.slice(0, 5), { site: "s7.exemplo.com.br", total: 50 }, { site: "s6.exemplo.com.br", total: 41 }, { site: "s8.exemplo.com.br", total: 1 }, { site: "s9.exemplo.com.br", total: 0 }] });
    await page.clock.runFor(16_000);
    await expect(itens(page)).toHaveText([/^s7.*50 hits$/, /^s6.*41 hits$/, /^s8.*1 hit$/]);
    await expect(page.locator(".destino").last()).toContainText("92 hits");
    api.resumo = resumo();
    await page.clock.runFor(16_000);
    await expect(janela(page).getByText("Nenhum outro site recebeu hits.")).toBeVisible();
    await expect(itens(page)).toHaveCount(0);
    await janela(page).getByRole("button", { name: "Fechar" }).click();
    await page.clock.runFor(100);
    await expect(titulo(page)).toBeFocused();
  });
});

test.describe("tráfego", () => {
  const abrir = async (page: Page, api: Api) => {
    api.visitas = muitasVisitas();
    await page.goto("/trafego");
    await expect(linhas(page)).toHaveCount(50);
  };
  const alturaDe = (page: Page, caminho: string) => linhas(page).filter({ hasText: caminho }).evaluate((e) => e.getBoundingClientRect().top);

  test("a origem aparece embaixo do hit e o filtro tira os robôs, também ao vivo", async ({ page, api }) => {
    await page.goto("/trafego");
    await expect(linhas(page).filter({ hasText: "/posts/primeiro" }).locator(".veio")).toHaveText("Sem origem informada · Firefox no Windows");
    await expect(linhas(page).first().locator(".veio")).toHaveText("Veio do x.com · Chrome no iPhone");
    await expect(linhas(page).filter({ hasText: "/fotos/praia.jpg" }).locator(".veio")).toHaveText("Robô do Google");
    await expect(linhas(page).filter({ hasText: "/sobre" }).locator(".veio")).toHaveCount(0);
    await page.getByRole("button", { name: "Sem robôs" }).click();
    await expect.poll(() => api.pedidos.findLast((p) => p.rota === "GET /api/trafego")!.busca).toBe("?sem_robos=1");
    await expect(linhas(page).filter({ hasText: "/fotos/praia.jpg" })).toHaveCount(0);
    await page.mouse.move(0, 0);
    await api.emitir("/api/visitas", "visita", agora(201, "/robo", { origem: "", robo: "?" }));
    await api.emitir("/api/visitas", "visita", agora(202, "/pessoa", { origem: "" }));
    await expect(linhas(page).filter({ hasText: "/pessoa" })).toHaveCount(1);
    await expect(linhas(page).filter({ hasText: "/robo" })).toHaveCount(0);
  });

  test("filtros se somam e valem também para o que chega ao vivo", async ({ page, api }) => {
    await abrir(page, api);
    await page.getByRole("button", { name: "Com erro" }).click();
    await expect(linhas(page)).toHaveCount(13);
    await expect(page.getByRole("button", { name: "Todos", exact: true })).toHaveAttribute("aria-pressed", "false");
    await page.getByRole("button", { name: "De fora do Brasil" }).click();
    await page.getByLabel("Site", { exact: true }).selectOption("hello.exemplo.com.br");
    await expect.poll(() => api.pedidos.findLast((p) => p.rota === "GET /api/trafego")!.busca).toBe("?erro=1&fora=1&site=hello.exemplo.com.br");
    await expect(linhas(page).first()).toBeVisible();
    const antes = await linhas(page).count();
    const certa = { status: 502, pais: "PT" };
    await api.emitir("/api/visitas", "visita", agora(201, "/outro-site", { ...certa, site: "blog.exemplo.com.br" }));
    await api.emitir("/api/visitas", "visita", agora(202, "/sem-erro", { ...certa, status: 404 }));
    await api.emitir("/api/visitas", "visita", agora(203, "/daqui", { ...certa, pais: "BR" }));
    await api.emitir("/api/visitas", "visita", agora(204, "/certa", certa));
    await expect(linhas(page).first()).toContainText("/certa");
    await expect(linhas(page)).toHaveCount(antes + 1);
    await page.getByRole("button", { name: "Todos", exact: true }).click();
    await page.getByLabel("Site", { exact: true }).selectOption("");
    // A página simulada não tem as 4 que chegaram ao vivo: a tela junta.
    await expect(linhas(page)).toHaveCount(54);
    // Trocar o filtro não reabre o canal.
    expect(api.quantos("GET /api/visitas")).toBe(1);
  });

  test("só erro do servidor é vermelho, e os outros códigos continuam escritos", async ({ page, api: _ }) => {
    await page.goto("/trafego");
    const marca = (texto: string) => page.locator(".marca", { hasText: texto }).first();
    await expect(marca("Com erro")).toHaveClass("marca ruim");
    await expect(marca("Não encontrado")).toHaveClass("marca neutra");
    await expect(linhas(page).filter({ hasText: "/favicon.ico" })).toContainText("código 404");
  });

  test("a cidade vem antes do país, como texto, e cabe em 320 px", async ({ page, api }) => {
    const comprida = "Llanfairpwllgwyngyllgogerychwyrndrobwllllantysiliogogogoch".padEnd(80, "o");
    api.visitas = [
      visita(5, "/com", { cidade: "Curitiba" }), visita(4, "/sem"), visita(3, "/nada", { pais: "" }),
      visita(2, "/hostil", { cidade: "<b>x</b>\u202e" }), visita(1, "/comprida", { cidade: comprida }),
    ];
    await page.setViewportSize({ width: 320, height: 640 });
    for (const tela of ["/trafego", "/"]) {
      await page.goto(tela);
      const onde = (caminho: string) => linhas(page).filter({ hasText: caminho }).locator("small");
      await expect(onde("/com").first()).toContainText(/:\d\d, Curitiba - 🇧🇷\u00a0Brasil, 203\.0\.113\.77/);
      await expect(onde("/sem")).toContainText(/:\d\d, 🇧🇷\u00a0Brasil, 203\.0\.113\.77/);
      await expect(onde("/nada")).toContainText(/:\d\d, país desconhecido, 203\.0\.113\.77/);
      await expect(onde("/hostil").locator("bdi")).toHaveText("<b>x</b>[U+202E]");
      await expect(onde("/comprida")).toContainText(`${comprida} - 🇧🇷 Brasil`);
      // A bandeira fica na linha em que o nome começa, em qualquer largura.
      for (const width of [320, 335, 350, 365, 380]) {
        await page.setViewportSize({ width, height: 640 });
        expect(await page.locator(".visitas .bandeira").evaluateAll((l) => l.filter((e) => {
          const nome = document.createRange();
          nome.setStart(e.nextSibling!, 0);
          nome.setEnd(e.nextSibling!, 1);
          return Math.abs(nome.getBoundingClientRect().bottom - e.getBoundingClientRect().bottom) > 6;
        }).length)).toBe(0);
      }
      expect(await page.locator(".visitas .bandeira").count()).toBe(4);
      await page.setViewportSize({ width: 320, height: 640 });
      await semRolagemLateral(page);
    }
  });

  test("a sigla ou o nome do estado vem depois da cidade, como texto, sem estourar 320 px", async ({ page, api }) => {
    const comprido = "Provincia".padEnd(80, "o");
    const eua = { pais: "US", cidade: "Mountain View", estado: "California" };
    api.visitas = [
      visita(6, "/com", { cidade: "Porto Alegre", estado: "Rio Grande do Sul" }), visita(5, "/capital", { cidade: "São Paulo", estado: "São Paulo" }), visita(4, "/so-estado", { estado: "Bahia" }),
      visita(3, "/fora", eua), visita(2, "/hostil", { ...eua, estado: "<b>x</b>\u202e" }), visita(1, "/comprido", { pais: "PT", cidade: comprido + "a", estado: comprido }),
    ];
    await page.setViewportSize({ width: 320, height: 640 });
    await page.goto("/trafego");
    const onde = (caminho: string) => linhas(page).filter({ hasText: caminho }).locator("small");
    await expect(onde("/com").first()).toContainText(/:\d\d, Porto Alegre, RS - 🇧🇷\u00a0Brasil, 203\.0\.113\.77/);
    await expect(onde("/capital")).toContainText(/:\d\d, São Paulo, SP - 🇧🇷\u00a0Brasil, 203/);
    await expect(onde("/so-estado")).toContainText(/:\d\d, BA - 🇧🇷\u00a0Brasil, 203/);
    await expect(onde("/fora")).toContainText(/:\d\d, Mountain View, California - 🇺🇸\u00a0Estados Unidos, 203/);
    await expect(onde("/hostil").locator("bdi").last()).toHaveText("<b>x</b>[U+202E]");
    await expect(onde("/comprido")).toContainText(`${comprido}a, ${comprido} - 🇵🇹`);
    await semRolagemLateral(page);
    if (process.env.CAPTURAS) await page.locator(".visitas").screenshot({ path: `${process.env.CAPTURAS}/t23-trafego-${test.info().project.name}.png` });
    await page.goto("/");
    await expect(onde("/com").first()).toContainText(/Porto Alegre, RS - 🇧🇷\u00a0Brasil/);
    await semRolagemLateral(page);
  });

  test("continuar no meio da lista não move nada", async ({ page, api }) => {
    await abrir(page, api);
    await page.getByRole("button", { name: "Ver mais antigos" }).click();
    await expect(linhas(page)).toHaveCount(100);
    await page.evaluate(() => scrollTo(0, 900));
    await page.getByRole("button", { name: "Pausar" }).click();
    api.visitas.unshift(agora(201, "/na-pausa"));
    await api.emitir("/api/visitas", "visita", api.visitas[0]);
    await expect(page.getByText("Lista pausada. 1 hit novo.")).toBeVisible();
    const altura = await alturaDe(page, "/pagina/115");
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(page.getByRole("button", { name: "Ver 1 hit novo" })).toBeInViewport();
    await page.waitForTimeout(150);
    expect(await alturaDe(page, "/pagina/115")).toBe(altura);
    await expect(linhas(page)).toHaveCount(100);
    expect(api.quantos("GET /api/trafego")).toBe(2);
  });

  test("busca de novo quando o país do servidor passa a ser conhecido", async ({ page, api }) => {
    api.resumo = resumo({ servidor: null });
    await page.clock.install();
    await page.goto("/trafego");
    await page.getByRole("button", { name: "De outros países" }).click();
    await expect(page.getByText("Ainda não dá para separar os hits de fora")).toBeVisible();
    api.resumo = resumo();
    await page.clock.runFor(61_000);
    await expect(page.getByRole("button", { name: "De fora do Brasil" })).toHaveAttribute("aria-pressed", "true");
    await expect(linhas(page)).toHaveCount(2);
  });

  test("reconectar enquanto busca as antigas guarda o aviso das novas", async ({ page, api }) => {
    await abrir(page, api);
    const soltar = api.segurar("GET /api/trafego", [200, { estado: "ok", visitas: api.visitas.slice(50, 100), proxima: "" }]);
    // Sem rolar: no topo a lista buscaria as novas sozinha.
    await page.getByRole("button", { name: "Ver mais antigos" }).dispatchEvent("click");
    await expect(page.getByRole("button", { name: "Buscando" })).toBeAttached();
    await api.emitir("/api/visitas", "recentes", [agora(201, "/na-queda"), ...api.visitas.slice(0, 49)]);
    soltar();
    await expect(linhas(page)).toHaveCount(100);
    await expect(page.getByRole("button", { name: "Ver 1 hit novo" })).toBeVisible();
  });

  test("abas demais mostra o motivo que o painel deu e volta sozinho", async ({ page, api }) => {
    api.rotas["GET /api/visitas"] = () => [503, { erro: "há telas demais mostrando hits ao vivo", acao: "Feche as outras abas do painel e atualize a página." }];
    await page.clock.install();
    for (const caminho of ["/", "/trafego"]) {
      await page.goto(caminho);
      await expect(page.getByText("Há telas demais mostrando hits ao vivo. Feche as outras abas do painel e atualize a página.")).toBeVisible();
      await expect(page.getByText("Sem contato")).toHaveCount(0);
    }
    delete api.rotas["GET /api/visitas"];
    await page.clock.runFor(6000);
    await expect(page.getByText("Ao vivo.")).toBeVisible();
  });

  test("sem o resumo, os filtros dizem por que não funcionam", async ({ page, api }) => {
    api.rotas["GET /api/resumo"] = () => [500, { erro: "o painel não conseguiu atender o pedido", acao: "Tente de novo." }];
    await page.clock.install();
    await page.goto("/trafego");
    const motivo = "Não deu para carregar os países e os sites. Estes filtros voltam sozinhos quando o painel responder.";
    await expect(page.getByText(motivo)).toBeVisible();
    for (const filtro of [page.getByRole("button", { name: "De outros países" }), page.getByLabel("Site", { exact: true })]) {
      await expect(filtro).toBeDisabled();
      await expect(filtro).toHaveAccessibleDescription(motivo);
    }
    await expect(linhas(page)).toHaveCount(6);
    delete api.rotas["GET /api/resumo"];
    await page.clock.runFor(61_000);
    await expect(page.getByText(motivo)).toHaveCount(0);
    await expect(page.getByLabel("Site", { exact: true })).toBeEnabled();
  });

  test("lista com 300 visitas volta para uma página quando chega outra", async ({ page, api }) => {
    api.visitas = muitasVisitas(400);
    await page.goto("/trafego");
    for (let total = 50; total < 300; total += 50) {
      await expect(linhas(page)).toHaveCount(total);
      await page.getByRole("button", { name: "Ver mais antigos" }).click();
    }
    await expect(linhas(page)).toHaveCount(300);
    await page.mouse.move(1, 1);
    await page.evaluate(() => scrollTo(0, 0));
    await api.emitir("/api/visitas", "visita", agora(401, "/mais-uma"));
    await expect(linhas(page)).toHaveCount(51);
    await expect(linhas(page).first()).toContainText("/mais-uma");
  });

  test("páginas antigas entram no fim, sem repetir", async ({ page, api }) => {
    await abrir(page, api);
    await page.getByRole("button", { name: "Ver mais antigos" }).click();
    await expect(linhas(page)).toHaveCount(100);
    await page.getByRole("button", { name: "Ver mais antigos" }).click();
    await expect(linhas(page)).toHaveCount(130);
    await expect(page.getByText("Estes são os hits das últimas 24 horas.")).toBeVisible();
    const textos = await linhas(page).locator("b").allTextContents();
    expect(new Set(textos).size).toBe(130);
  });

  test("falha ao buscar mais antigas mantém a lista e deixa repetir", async ({ page, api }) => {
    await abrir(page, api);
    api.rotas["GET /api/trafego"] = () => [500, { erro: "o painel não conseguiu atender o pedido", acao: "Tente de novo." }];
    await page.getByRole("button", { name: "Ver mais antigos" }).click();
    await expect(page.getByText("O painel não conseguiu atender o pedido.")).toBeVisible();
    await expect(linhas(page)).toHaveCount(50);
    delete api.rotas["GET /api/trafego"];
    await page.getByRole("button", { name: "Ver mais antigos" }).click();
    await expect(linhas(page)).toHaveCount(100);
  });

  test("visita nova entra no topo, mas não move quem está lendo", async ({ page, api }) => {
    await abrir(page, api);
    const chega = async (v: ReturnType<typeof visita>) => {
      api.visitas.unshift(v);
      await api.emitir("/api/visitas", "visita", v);
    };
    await chega(agora(201, "/ao-vivo"));
    await expect(linhas(page).first()).toContainText("/ao-vivo");

    await page.evaluate(() => scrollTo(0, 900));
    const altura = await alturaDe(page, "/pagina/115");
    await chega(agora(202, "/rolando-a"));
    await chega(agora(203, "/rolando-b"));
    const botao = page.getByRole("button", { name: "Ver 2 hits novos" });
    await expect(botao).toBeInViewport();
    expect(await alturaDe(page, "/pagina/115")).toBe(altura);
    await expect(linhas(page)).toHaveCount(51);
    await botao.click();
    await expect(linhas(page).first()).toContainText("/rolando-b");
    expect(await page.evaluate(() => scrollY)).toBe(0);
    await expect(botao).toHaveCount(0);

    // No topo, com o mouse na lista, também é leitura. Ao sair, a lista segue.
    await linhas(page).nth(2).hover();
    await chega(agora(204, "/com-o-mouse"));
    await expect(page.getByRole("button", { name: "Ver 1 hit novo" })).toBeVisible();
    await expect(linhas(page).first()).toContainText("/rolando-b");
    await page.mouse.move(1, 1);
    await expect(linhas(page).first()).toContainText("/com-o-mouse");
  });

  test("pausar segura as novas e continuar mostra todas", async ({ page, api }) => {
    await abrir(page, api);
    await page.getByRole("button", { name: "Pausar" }).click();
    for (const id of [201, 202]) await api.emitir("/api/visitas", "visita", agora(id, `/nova-${id}`));
    await expect(page.getByText("Lista pausada. 2 hits novos.")).toBeVisible();
    await expect(linhas(page).first()).toContainText("/pagina/130");
    // A página pedida ao continuar não traz as duas: a tela junta as que ouviu.
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(linhas(page).first()).toContainText("/nova-202");
    await expect(linhas(page).nth(1)).toContainText("/nova-201");
    await expect(linhas(page).nth(2)).toContainText("/pagina/130");
  });

  test("falha ao buscar as novas aparece no topo e deixa repetir", async ({ page, api }) => {
    await abrir(page, api);
    await page.evaluate(() => scrollTo(0, 900));
    await api.emitir("/api/visitas", "visita", agora(201, "/nova"));
    api.rotas["GET /api/trafego"] = () => [500, { erro: "o painel não conseguiu atender o pedido", acao: "Tente de novo." }];
    const botao = page.getByRole("button", { name: "Ver 1 hit novo" });
    await botao.click();
    await expect(page.getByText("O painel não conseguiu atender o pedido.")).toBeInViewport();
    delete api.rotas["GET /api/trafego"];
    await botao.click();
    await expect(linhas(page).first()).toContainText("/nova");
  });

  test("depois de reconectar, mostra o que passou enquanto não ouvia", async ({ page, api }) => {
    await abrir(page, api);
    await api.derrubar("/api/visitas");
    await expect(page.getByText("Sem contato com o painel. Reconectando.")).toBeVisible();
    api.visitas.unshift(agora(201, "/durante-a-queda"));
    await api.voltar("/api/visitas");
    await api.emitir("/api/visitas", "recentes", api.visitas.slice(0, 50));
    await expect(linhas(page).first()).toContainText("/durante-a-queda");
    await expect(page.getByText("Ao vivo.")).toBeVisible();
    await expect(linhas(page)).toHaveCount(50);
  });

  test("zerado em outra aba, a lista esvazia mesmo pausada e o número que recomeça aparece", async ({ page, api }) => {
    await abrir(page, api);
    await page.getByRole("button", { name: "Pausar" }).click();
    api.visitas = [];
    await api.emitir("/api/visitas", "recentes", []);
    await expect(page.getByText("Nenhum hit ainda")).toBeVisible();
    await page.getByRole("button", { name: "Continuar" }).click();
    await api.emitir("/api/visitas", "visita", agora(1, "/recomeco"));
    await expect(linhas(page)).toHaveCount(1);
    await expect(linhas(page)).toHaveClass("nova");
  });

  test("zerado com o canal caído, a lista filtrada troca ao reconectar", async ({ page, api }) => {
    await abrir(page, api);
    await page.getByRole("button", { name: "Com erro" }).click();
    await expect(linhas(page)).toHaveCount(13);
    await api.derrubar("/api/visitas");
    api.visitas = [agora(1, "/recomeco")];
    await api.voltar("/api/visitas");
    await api.emitir("/api/visitas", "recentes", api.visitas);
    await expect(page.getByText("Nenhum hit com esse filtro")).toBeVisible();
  });

  for (const falha of [false, true]) {
    test(`zerado enquanto busca as antigas, a lista esvazia${falha ? " mesmo com a busca falhando" : ""}`, async ({ page, api }) => {
      await abrir(page, api);
      const soltar = api.segurar("GET /api/trafego", falha ? [500, { erro: "o painel não conseguiu atender o pedido", acao: "Tente de novo." }] : [200, { estado: "ok", visitas: api.visitas.slice(50, 100), proxima: "" }]);
      await page.getByRole("button", { name: "Ver mais antigos" }).click();
      await expect(page.getByRole("button", { name: "Buscando" })).toBeAttached();
      delete api.rotas["GET /api/trafego"];
      api.visitas = [];
      await api.emitir("/api/visitas", "recentes", []);
      soltar();
      await expect(page.getByText("Nenhum hit ainda")).toBeVisible();
      await expect(linhas(page)).toHaveCount(0);
      await expect(page.getByText("O painel não conseguiu")).toHaveCount(0);
    });
  }

  test("zerado durante a primeira busca, as visitas apagadas não ficam", async ({ page, api }) => {
    api.visitas = muitasVisitas();
    const soltar = api.segurar("GET /api/trafego", [200, { estado: "ok", visitas: api.visitas.slice(0, 50), proxima: "" }]);
    await page.goto("/trafego");
    await expect.poll(() => api.quantos("GET /api/trafego")).toBe(1);
    delete api.rotas["GET /api/trafego"];
    api.visitas = [];
    await api.emitir("/api/visitas", "recentes", []);
    soltar();
    await expect(page.getByText("Nenhum hit ainda")).toBeVisible();
    await expect(linhas(page)).toHaveCount(0);
  });

  test("abrir a tela busca uma vez só", async ({ page, api }) => {
    api.visitas = muitasVisitas();
    const soltar = api.segurar("GET /api/trafego", [200, { estado: "ok", visitas: api.visitas.slice(0, 50), proxima: "" }]);
    await page.goto("/trafego");
    await api.emitir("/api/visitas", "recentes", api.visitas.slice(0, 50));
    soltar();
    await expect(linhas(page)).toHaveCount(50);
    await page.waitForTimeout(300);
    expect(api.quantos("GET /api/trafego")).toBe(1);
  });
});

test.describe("convite", () => {
  const preencher = async (page: Page, usuario = "maria") => {
    await page.getByLabel("Usuário").fill(usuario);
    await page.getByLabel("Crie uma senha").fill(SENHA);
    await page.getByLabel("Repita a senha").fill(SENHA);
    await page.keyboard.press("Enter");
  };

  test("do link ao Painel, sem deixar segredo para trás", async ({ page, api }) => {
    api.inicio.sessao = false;
    await page.goto(`/#convite=${CONVITE}`);
    await expect(titulo(page)).toHaveText("Olá, Maria");
    expect(page.url()).toBe("https://127.0.0.1:9443/");
    expect(api.pedidos.find((p) => p.rota === "POST /api/convite")!.corpo).toEqual({ convite: CONVITE });
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(page.getByText("Escolha um usuário com 3 caracteres ou mais.")).toBeVisible();
    await preencher(page);
    await expect(titulo(page)).toHaveText("Ligue o código no celular");
    expect(api.pedidos.find((p) => p.rota === "POST /api/convite/aceitar")!.corpo).toEqual({ convite: CONVITE, usuario: "maria", senha: SENHA });
    // O QR é sempre escuro no claro, com margem de 4 quadrados.
    await expect(page.locator(".qr")).toHaveCSS("background-color", "rgb(255, 255, 255)");
    await expect(page.locator(".qr")).toHaveCSS("fill", "rgb(0, 0, 0)");
    await expect(page.locator(".qr")).toHaveAttribute("viewBox", "0 0 49 49");
    expect(await page.locator(".qr path").getAttribute("d")).toMatch(/^M4 4h\d+v1h-\d+z/);
    await expect(page.locator(".celular code").nth(1)).toHaveText(SEGREDO);

    api.rotas["POST /api/convite/confirmar"] = () => [403, { erro: "o código está errado ou já foi usado", acao: "Espere o próximo." }];
    await page.getByLabel("Código").fill("000000");
    await page.keyboard.press("Enter");
    await expect(page.getByText("O código está errado ou já foi usado.")).toBeVisible();
    delete api.rotas["POST /api/convite/confirmar"];
    await page.getByLabel("Código").fill("492039");
    // Recarregar com o pedido a caminho perderia os códigos, que só aparecem uma vez.
    let soltar = () => {};
    const solta = new Promise<void>((ok) => { soltar = ok; });
    api.rotas["POST /api/convite/confirmar"] = async () => {
      await solta;
      api.inicio = { falta_senha: false, entrada: true, sessao: true };
      return [200, { sessao: true, recuperacao: RECUPERACAO }];
    };
    await page.keyboard.press("Enter");
    await expect(page.getByRole("button", { name: "Conferindo" })).toBeVisible();
    const aviso = page.waitForEvent("dialog", { timeout: 3000 });
    await page.close({ runBeforeUnload: true });
    await (await aviso).dismiss();
    soltar();
    await expect(titulo(page)).toHaveText("Guarde estes códigos");
    await expect(page.locator(".recuperacao li")).toHaveText(RECUPERACAO);
    await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
    await page.getByRole("button", { name: "Copiar códigos de recuperação" }).click();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(RECUPERACAO.join("\n"));

    await page.getByRole("button", { name: "Guardei" }).click();
    await expect(titulo(page)).toHaveText("Tudo funcionando");
    const guardado = await page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }, location.href, history.state, document.documentElement.outerHTML]));
    for (const s of [CONVITE, SENHA, SEGREDO, RECUPERACAO[0]!]) expect(guardado).not.toContain(s);
  });

  test("usuário ocupado volta para a escolha, com o motivo", async ({ page, api }) => {
    api.convidado.usuario = "maria";
    await page.goto(`/#convite=${CONVITE}`);
    await expect(page.getByLabel("Usuário")).toHaveValue("maria");
    api.rotas["POST /api/convite/confirmar"] = () => [409, { erro: "esse usuário já existe", acao: "Escolha outro." }];
    await preencher(page);
    await page.getByLabel("Código").fill("492039");
    await page.keyboard.press("Enter");
    await expect(titulo(page)).toHaveText("Olá, Maria");
    await expect(page.getByText("Esse usuário já existe.")).toBeVisible();
    await preencher(page, "maria.silva");
    await expect(titulo(page)).toHaveText("Ligue o código no celular");
  });

  test("convite que não vale mais explica e leva à entrada", async ({ page, api }) => {
    api.inicio.sessao = false;
    api.rotas["POST /api/convite/aceitar"] = () => [404, { erro: "o convite não vale mais", acao: "Peça outro a um administrador do painel." }];
    await page.goto(`/#convite=${CONVITE}`);
    await preencher(page);
    await expect(titulo(page)).toHaveText("Este convite não vale mais");
    await expect(page.getByText("Peça outro a um administrador do painel.")).toBeVisible();
    await page.getByRole("button", { name: "Ir para a entrada" }).click();
    await expect(titulo(page)).toHaveText("Entrar no painel");
  });

  test("link cortado diz que está incompleto, sem perguntar ao painel", async ({ page, api }) => {
    api.inicio.sessao = false;
    await page.goto(`/#convite=${CONVITE.slice(0, -5)}`);
    await expect(titulo(page)).toHaveText("O link do convite está incompleto");
    await expect(page.getByText("Copie o link inteiro da mensagem e abra de novo.")).toBeVisible();
    expect(page.url()).toBe("https://127.0.0.1:9443/");
    expect(api.quantos("POST /api/convite")).toBe(0);
    await page.evaluate((c) => { location.hash = `convite=${c}`; }, CONVITE);
    await expect(titulo(page)).toHaveText("Olá, Maria");
  });

  test("falha do painel deixa tentar de novo", async ({ page, api }) => {
    api.rotas["POST /api/convite"] = () => [500, { erro: "o painel não conseguiu atender o pedido", acao: "Tente de novo." }];
    await page.goto(`/#convite=${CONVITE}`);
    await expect(titulo(page)).toHaveText("O painel não conseguiu atender o pedido.");
    delete api.rotas["POST /api/convite"];
    await page.getByRole("button", { name: "Tentar de novo" }).click();
    await expect(titulo(page)).toHaveText("Olá, Maria");
  });
});

test.describe("envio duplo", () => {
  /** Dois cliques e um Enter com a resposta presa: só um pedido sai. */
  const umSo = async (page: Page, api: Api, rota: string) => {
    const soltar = api.segurar(rota, [500, { erro: "o painel não conseguiu atender o pedido", acao: "Tente de novo." }]);
    await page.locator(".botao.forte").dblclick();
    await page.locator("form input").last().press("Enter");
    soltar();
    await expect(page.getByText("O painel não conseguiu atender o pedido.")).toBeVisible();
    expect(api.quantos(rota)).toBe(1);
  };
  const conta = async (page: Page) => {
    await page.getByLabel("Usuário").fill("maria");
    await page.getByLabel("Crie uma senha").fill(SENHA);
    await page.getByLabel("Repita a senha").fill(SENHA);
  };

  test("entrar e código do celular", async ({ page, api }) => {
    api.inicio.sessao = false;
    await page.goto("/");
    await page.getByLabel("Usuário").fill("ana");
    await page.getByLabel("Senha").fill(SENHA);
    await umSo(page, api, "POST /api/entrar");
    api.rotas["POST /api/entrar"] = () => [200, { sessao: false, falta_codigo: true }];
    await page.getByRole("button", { name: "Entrar" }).click();
    await page.getByLabel("Código").fill("492039");
    await umSo(page, api, "POST /api/entrar/codigo");
  });

  test("primeiro acesso", async ({ page, api }) => {
    api.inicio = { falta_senha: true, entrada: false, sessao: false };
    await page.goto(`/#codigo=${CONVITE}`);
    await page.getByLabel("Seu nome").fill("Maria");
    await conta(page);
    await umSo(page, api, "POST /api/senha");
  });

  test("convite", async ({ page, api }) => {
    await page.goto(`/#convite=${CONVITE}`);
    await conta(page);
    await umSo(page, api, "POST /api/convite/aceitar");
    delete api.rotas["POST /api/convite/aceitar"];
    await page.getByRole("button", { name: "Continuar" }).click();
    await page.getByLabel("Código").fill("492039");
    await umSo(page, api, "POST /api/convite/confirmar");
  });
});
