import { readFileSync } from "node:fs";
import { describe, expect, test } from "vitest";
import { CHEIA, LARGURAS, niveis } from "./ampulheta";
import type { Avancadas, Mudanca, Papel, Visita } from "./api";
import { lerCodigo, lerConvite } from "./codigo";
import { faixaDoSite, fluxoHorizontal, fluxoVertical, larguras, principais } from "./fluxo";
import { definirIdioma, doServidor, t } from "./i18n";
import { atende, bandeira, contar, interpretarLembrado, cidadeEEstado, diasAte, frase, horasDoResumo, linkDoSite, nomePais, plural, porcento, procedencia, horaMinuto, quando, renovaEm, situacaoVisita, tamanho, visivel } from "./formato";
import { caminhoDoArco, DURACAO, DURACAO_NOME, forcaDoNome, lancar, maisProximo, MAX_ARCOS, type Origem, PONTOS, porNomes, projetor, trecho, type Vetor, vetor } from "./globo";
import { mudancas, novaSenha, pedidoDe, type Rascunho, rascunhoDe, reaplicar, resumir, secaoDoCampo } from "./opcoes";
import { fraseMudanca } from "./registro";
import { redeNormal } from "./rede";
import { podeAbrir, telaDe } from "./rota";
import { juntar, passa, rotaTrafego, SEM_FILTRO } from "./trafego";

describe("larguras", () => {
  test("são proporcionais ao volume", () => {
    expect(larguras([75, 25], 40)).toEqual([30, 10]);
    expect(larguras([10], 52)).toEqual([52]);
  });
  test("têm no mínimo 2 px quando há visita", () => expect(larguras([1_000_000, 1], 52)[1]).toBe(2));
  test("são zero sem visita", () => {
    expect(larguras([10, 0], 52)).toEqual([52, 0]);
    expect(larguras([0, 0], 52)).toEqual([0, 0]);
    expect(larguras([], 52)).toEqual([]);
  });
});

test("o fluxo mostra os cinco maiores e soma os outros", () => {
  const sites = [9, 8, 7, 6, 5, 4, 3, 0].map((total, i) => ({ nome: `s${i}`, total }));
  expect(principais(sites)).toEqual([...sites.slice(0, 5), { nome: "Outros", total: 7 }]);
  expect(principais(sites.slice(3))).toEqual(sites.slice(3, 7));
  expect(principais(sites.slice(7))).toEqual([]);
});

test("a visita vai para a faixa do site dela, a de Outros ou nenhuma", () => {
  const sites = [9, 8, 7, 6, 5, 4, 3, 0].map((total, i) => ({ nome: `s${i}`, total }));
  expect(["s0", "s4", "s5", "s6", "s7", "fora"].map((s) => faixaDoSite(sites, s))).toEqual([0, 4, 5, 5, -1, -1]);
});

describe("desenho do fluxo", () => {
  const totais = [1000, 1, 0, 3, 2, 1];
  const ALTOS = [68, 130, 68, 150, 68, 68];
  test("as faixas saem do ugleproxy lado a lado, sem buraco nem sobreposição", () => {
    const { faixas, chegada } = fluxoHorizontal(1114, totais);
    expect(chegada).toBeCloseTo(faixas.reduce((s, f) => s + f.largura, 0));
    for (let i = 1; i < faixas.length; i++) {
      const [a, b] = [faixas[i - 1]!, faixas[i]!];
      expect(b.inicio - a.inicio).toBeCloseTo((a.largura + b.largura) / 2);
    }
  });
  test("o destino cresce com o nome e a faixa chega no meio dele", () => {
    const { destinos, faixas } = fluxoHorizontal(720, totais, ALTOS);
    expect(destinos.map((d) => d.h)).toEqual(ALTOS);
    expect(faixas[1]!.caminho).toMatch(new RegExp(` ${destinos[1]!.y + 65}$`));
  });
  test("os destinos não se encostam e cabem na altura", () => {
    for (const d of [fluxoHorizontal(720, totais), fluxoHorizontal(720, totais, ALTOS), fluxoVertical(256, totais)]) {
      d.destinos.forEach((no, i) => {
        expect(no.x + no.w).toBeLessThanOrEqual(d.largura);
        expect(no.y + no.h).toBeLessThanOrEqual(d.altura);
        expect(no.y).toBeGreaterThanOrEqual(i ? d.destinos[i - 1]!.y + d.destinos[i - 1]!.h + 8 : 0);
      });
    }
  });
});

describe("código do link de instalação", () => {
  const codigo = "q3v0nTzL2xY8bWm4KcR1Dg";
  test("sai do fragmento, do link inteiro ou do código puro", () => {
    expect(lerCodigo("#codigo=" + codigo)).toBe(codigo);
    expect(lerCodigo(` https://192.168.0.5:9443/#codigo=${codigo}\n`)).toBe(codigo);
    expect(lerCodigo(codigo)).toBe(codigo);
  });
  test("recusa o que não tem cara de código", () => {
    for (const ruim of ["", "#", "#codigo=", "#outro=abc", "https://192.168.0.5:9443/", "<script>", "a b"]) expect(lerCodigo(ruim)).toBe("");
  });
});

test("código do convite só sai do fragmento de convite", () => {
  expect(lerConvite("#convite=q3v0nTzL2xY8bWm4KcR1Dg")).toBe("q3v0nTzL2xY8bWm4KcR1Dg");
  for (const ruim of ["", "#convite=", "#codigo=q3v0nTzL2xY8bWm4KcR1Dg", "#convite=<script>", "convite=q3v0nTzL2xY8bWm4KcR1Dg", "#convite=q3v0nTzL2xY8bWm4KcR1D"]) expect(lerConvite(ruim)).toBe("");
});

test("caracteres que mudam a ordem ou somem viram um código visível", () => {
  expect(visivel("/a\u202Egpj.exe")).toBe("/a[U+202E]gpj.exe");
  expect(visivel("/a\u200Bb\u0000\u2066")).toBe("/a[U+200B]b[U+0000][U+2066]");
  expect(visivel("/<script>alert(1)</script>/ação")).toBe("/<script>alert(1)</script>/ação");
});

test("porcentagem nunca arredonda uma falha para 100%", () => {
  expect(porcento(1000, 1000)).toBe("100%");
  expect(porcento(99_999, 100_000)).toBe("99,9%");
  expect(porcento(0, 10)).toBe("0%");
});

test("dias que faltam", () => {
  const agora = new Date("2026-12-26T12:00:00Z");
  expect(diasAte("2026-12-27T13:00:00Z", agora)).toBe(1);
  expect(diasAte("2026-12-26T13:00:00Z", agora)).toBe(0);
  expect(diasAte("2026-12-26T11:00:00Z", agora)).toBeLessThan(0);
});

test("horas do resumo no fuso de quem vê", () => {
  const h = horasDoResumo("2026-12-26T14:00:00Z", Array.from({ length: 24 }, (_, i) => i), "America/Sao_Paulo");
  expect(h).toHaveLength(24);
  expect(h[23]).toEqual({ rotulo: "11h", dia: "26/12", total: 23 });
  expect(h[0]).toEqual({ rotulo: "12h", dia: "25/12", total: 0 });
  expect(horasDoResumo("2026-12-26T14:00:00Z", [1], "Asia/Kolkata")[0]!.rotulo).toBe("19:30");
});

test("situação da visita", () => {
  expect(situacaoVisita({ status: 200, pausa: false })).toEqual({ texto: "Atendido", ruim: false });
  expect(situacaoVisita({ status: 101, pausa: false }).texto).toBe("Atendido");
  expect(situacaoVisita({ status: 302, pausa: false })).toEqual({ texto: "Redirecionado", ruim: false });
  expect(situacaoVisita({ status: 304, pausa: false }).texto).toBe("Atendido");
  expect(situacaoVisita({ status: 404, pausa: false })).toEqual({ texto: "Não encontrado", ruim: false });
  expect(situacaoVisita({ status: 403, pausa: false })).toEqual({ texto: "Recusado", ruim: false });
  expect(situacaoVisita({ status: 499, pausa: false })).toEqual({ texto: "Interrompido", ruim: false });
  expect(situacaoVisita({ status: 502, pausa: false })).toEqual({ texto: "Com erro", ruim: true });
  expect(situacaoVisita({ status: 503, pausa: true })).toEqual({ texto: "Em pausa", ruim: false });
});

test("o link do site só existe se for https no próprio endereço", () => {
  expect(linkDoSite("https://app.exemplo.com.br:8443", "app.exemplo.com.br")).toBe("https://app.exemplo.com.br:8443/");
  for (const ruim of ["javascript:alert(1)", "http://app.exemplo.com.br", "https://outro.example", "https://a@app.exemplo.com.br", ""]) {
    expect(linkDoSite(ruim, "app.exemplo.com.br")).toBeNull();
  }
});

test("frase começa com maiúscula e termina com ponto", () => {
  expect(frase("o destino não respondeu")).toBe("O destino não respondeu.");
  expect(frase("Já tem ponto.")).toBe("Já tem ponto.");
  expect(frase("")).toBe("");
});

test("caminho vira tela", () => {
  for (const nome of ["trafego", "sites", "usuarios", "certificados", "configuracoes"]) expect(telaDe(`/${nome}`)).toBe(nome);
  for (const ruim of ["/", "/novo", "/sites/12", "/inventada", "/constructor", "/sites/"]) expect(telaDe(ruim)).toBe("painel");
  expect(telaDe("/ajustes")).toBe("configuracoes"); // o endereço antigo
});

test("cada papel só abre as próprias telas", () => {
  const abre = (papel: Papel) => (["painel", "sites", "trafego", "usuarios", "certificados", "configuracoes"] as const).filter((t) => podeAbrir(papel, t));
  expect(abre("administrador")).toEqual(["painel", "sites", "trafego", "usuarios", "certificados", "configuracoes"]);
  expect(abre("gestor")).toEqual(["painel", "sites", "trafego", "configuracoes"]);
  expect(abre("leitura")).toEqual(["painel", "trafego", "configuracoes"]);
});

describe("ampulheta", () => {
  // Quanto do vidro cada areia ocupa, pela altura dela e a largura do vidro em cada altura.
  const area = (altura: number, doGargalo: boolean) => (doGargalo ? LARGURAS.toReversed() : LARGURAS).slice(0, altura).reduce((a, b) => a + b, 0) / LARGURAS.reduce((a, b) => a + b, 0);
  test("a areia de cima é a parte do prazo que falta e a de baixo é o resto", () => {
    for (const resta of [0, 1, 10, 24, 50, 65, 90, 100]) {
      const { cima, baixo } = niveis(resta);
      expect(area(44 - cima, true)).toBeCloseTo((resta / 100) * CHEIA, 1);
      expect(area(40 - baixo, false)).toBeCloseTo((1 - resta / 100) * CHEIA, 1);
    }
  });
  test("vazia em cima quando vence e nunca passa do vidro", () => {
    expect(niveis(0).cima).toBe(44);
    expect(niveis(100).baixo).toBe(40);
    expect(niveis(140)).toEqual(niveis(100));
    expect(niveis(-3)).toEqual(niveis(0));
  });
});

test("quando algo aconteceu", () => {
  const agora = new Date("2026-12-27T18:00:00Z");
  const em = (data: string) => quando(data, agora, "America/Sao_Paulo");
  expect(em("2026-12-27T03:05:00Z")).toBe("hoje às 00:05");
  expect(em("2026-12-27T02:59:00Z")).toBe("ontem às 23:59");
  expect(em("2026-12-25T13:41:00Z")).toBe("25 de dezembro às 10:41");
  expect(em("2025-12-27T18:00:00Z")).toBe("27 de dezembro de 2025 às 15:00");
  expect(em("2026-12-29T18:00:00Z")).toBe("29 de dezembro às 15:00");
});

test("tamanho em palavras de gente", () => {
  expect(tamanho(48_234_496)).toBe("48,2 MB");
  expect(tamanho(73_728)).toBe("73,7 kB");
});

test("a renovação começa quando falta um terço do prazo", () => {
  expect(renovaEm("2026-10-01T00:00:00Z", "2026-12-30T00:00:00Z")).toBe(new Date("2026-11-30T00:00:00Z").getTime());
});

test("certificado que atende um endereço", () => {
  const nomes = ["*.exemplo.com.br", "exemplo.com.br"];
  expect(["app.exemplo.com.br", "exemplo.com.br", "x.app.exemplo.com.br", "outroexemplo.com.br"].map((e) => atende(nomes, e))).toEqual([true, true, false, false]);
});

describe("quem mudou o quê", () => {
  const m = (acao: string, mais: Partial<Mudanca> = {}): Mudanca => ({ id: 1, quando: "2026-12-27T14:03:00Z", autor_id: 1, autor: "Ana", acao, alvo: "app.exemplo.com.br", papel: "", ...mais });
  test("toda ação de docs/api.md tem uma frase", () => {
    const doc = readFileSync(new URL("../../docs/api.md", import.meta.url), "utf8");
    const tabela = doc.slice(doc.indexOf("| `acao` |"), doc.indexOf("## New site"));
    const acoes = tabela.split("\n").flatMap((l) => [...(l.split("|")[1] ?? "").matchAll(/`([a-z_]+)`/g)].map((x) => x[1]!)).filter((a) => a !== "acao");
    expect(acoes.length).toBeGreaterThan(35);
    expect(acoes.filter((a) => fraseMudanca(m(a)).startsWith("Ana:"))).toEqual([]);
  });
  test("diz quem, o quê e o papel", () => {
    expect(fraseMudanca(m("site_destino_pedido"))).toBe("Ana pediu para mudar o destino de app.exemplo.com.br");
    expect(fraseMudanca(m("pessoa_convidada", { alvo: "Caio", papel: "leitura" }))).toBe("Ana convidou Caio, papel Leitura");
    expect(fraseMudanca(m("redes_mudadas", { alvo: "10.0.0.0/8" }))).toBe("Ana mudou quem pode abrir o painel: 10.0.0.0/8");
    expect(fraseMudanca(m("redes_mudadas", { alvo: "" }))).toBe("Ana deixou qualquer rede privada abrir o painel");
    expect(fraseMudanca(m("inventada"))).toBe("Ana: inventada, app.exemplo.com.br");
    expect(fraseMudanca(m("entrou", { autor: "Ana\u202E", alvo: "ana" }))).toBe("Ana[U+202E] entrou no painel");
  });
});

test("nome do país", () => {
  expect(nomePais("BR")).toBe("Brasil");
  expect(nomePais("DE")).toBe("Alemanha");
  expect(nomePais("local")).toBe("Rede local");
  for (const ruim of ["", "br", "<b>", "BRA"]) expect(nomePais(ruim)).toBe("Desconhecido");
});
test("só país que tem nome ganha bandeira", () => {
  expect(bandeira("BR")).toBe("🇧🇷");
  expect(bandeira("PT")).toBe("🇵🇹");
  for (const sem of ["", "local", "br", "ZZ", "QQ", "<b>", "BRA"]) expect(bandeira(sem)).toBe("");
});

describe("globo", () => {
  const perto = (a: number[], b: number[]) => a.forEach((n, i) => expect(n).toBeCloseTo(b[i]!, 5));
  const modulo = (v: Vetor) => Math.hypot(...v);
  const camera = { lat: 0, lon: 0, x: 100, y: 100, raio: 50 };

  test("os pontos de terra ficam na superfície e onde há terra", () => {
    expect(PONTOS.length).toBe(2590);
    for (const p of PONTOS) expect(modulo(p)).toBeCloseTo(1);
    const distancia = (lat: number, lon: number) => Math.min(...PONTOS.map((p) => Math.hypot(...p.map((n, i) => n - vetor(lat, lon)[i]!))));
    expect(distancia(-15, -50)).toBeLessThan(0.05); // Brasil
    expect(distancia(0, -30)).toBeGreaterThan(0.15); // Atlântico
  });
  test("projeta o centro, os lados e o que está atrás", () => {
    const pr = projetor(camera);
    perto(pr(vetor(0, 0)), [100, 100, 1]);
    perto(pr(vetor(0, 90)), [150, 100, 0]);
    perto(pr(vetor(90, 0)), [100, 50, 0]);
    expect(pr(vetor(0, 180))[2]).toBeLessThan(0);
    // Quem está sob a câmera fica no centro, em qualquer posição.
    perto(projetor({ ...camera, lat: -24, lon: -47 })(vetor(-24, -47)), [100, 100, 1]);
  });
  test("o arco sai da visita, sobe e chega ao servidor", () => {
    const [de, ate] = [vetor(38, -9), vetor(-24, -47)];
    const em = caminhoDoArco(de, ate);
    perto(em(0), de);
    perto(em(1), ate);
    expect(modulo(em(0.5))).toBeGreaterThan(1.1);
  });
  test("visita ao lado do servidor ou do outro lado do mundo não quebra a conta", () => {
    for (const [de, ate] of [[vetor(-24, -47), vetor(-24, -47)], [vetor(24, 133), vetor(-24, -47)], [vetor(90, 0), vetor(-90, 0)]] as const) {
      const em = caminhoDoArco(de, ate);
      for (let u = 0; u <= 1; u += 0.05) {
        expect(modulo(em(u))).toBeGreaterThan(0.99);
        expect(modulo(em(u))).toBeLessThan(1.4);
      }
    }
  });
  test("o traço cresce, encolhe e some", () => {
    expect(trecho(0)).toEqual({ inicio: 0, fim: 0, forca: 1 });
    expect(trecho(DURACAO / 2)).toEqual({ inicio: 0, fim: 1, forca: 1 });
    expect(trecho(DURACAO)).toEqual({ inicio: 1, fim: 1, forca: 0 });
  });
  test("há um limite de arcos ao mesmo tempo, e os terminados dão lugar", () => {
    const arco = (em: number) => ({ de: vetor(0, 0), ruim: false, em });
    let arcos = Array.from({ length: MAX_ARCOS + 5 }, () => arco(0)).reduce((lista, a) => lancar(lista, a, 0), [] as ReturnType<typeof arco>[]);
    expect(arcos).toHaveLength(MAX_ARCOS);
    arcos = lancar(arcos, arco(DURACAO), DURACAO);
    expect(arcos).toEqual([arco(DURACAO)]);
  });

  describe("nomes", () => {
    /** Cada letra mede 10 px. */
    const medir = (s: string) => s.length * 10;
    const de = (nome: string, x: number, y: number, z = 1): Origem => ({ nome, em: [x, y, z], forca: 1 });
    const por = (origens: Origem[], servidor: Vetor | null = null, largura = 300) => porNomes(origens, servidor, largura, medir);
    const nomes = (...a: Parameters<typeof por>) => por(...a).map((n) => n.texto);

    test("fica à direita do ponto, ou à esquerda quando não cabe", () => {
      expect(por([de("Curitiba", 100, 50)])).toEqual([{ texto: "Curitiba", x: 112, y: 50, forca: 1 }]);
      expect(por([de("Curitiba", 250, 50)])).toEqual([{ texto: "Curitiba", x: 158, y: 50, forca: 1 }]);
    });
    test("o que não cabe de nenhum lado é cortado no lado maior, dentro da tela", () => {
      for (const x of [0, 20, 100, 149, 151, 200, 280, 300]) {
        const [n] = por([de("a".repeat(80), x, 50)]);
        expect(n!.texto).toMatch(/^a+…$/);
        expect(n!.x).toBeGreaterThanOrEqual(4);
        expect(n!.x + medir(n!.texto)).toBeLessThanOrEqual(296);
        expect(n!.x > x).toBe(x < 150);
      }
      expect(nomes([de("São José dos Campos", 100, 50)], null, 176)).toEqual(["São Jos…"]);
      expect(nomes([de("Rio de Janeiro", 5, 50)], null, 71)).toEqual(["Rio…"]); // sem espaço antes das reticências
      expect(nomes([de("Rio de Janeiro", 20, 50)], null, 40)).toEqual([]);
    });
    test("o corte não parte um caractere ao meio", () => {
      expect(por([de("😀".repeat(40), 20, 50)], null, 100)[0]!.texto).toMatch(/^(😀)+…$/u);
      // Uma bandeira são duas letras de dois pontos de código cada.
      expect(nomes([de("🇧🇷\u00a0Brasil", 20, 50)], null, 100)).toEqual(["🇧🇷…"]);
      expect(nomes([de("🇧🇷\u00a0Brasil", 20, 50)], null, 80)).toEqual([]);
    });
    test("mesmo lugar tem um nome só, com a força do mais novo", () => {
      expect(por([{ ...de("Curitiba", 100, 50), forca: 0.2 }, de("Curitiba", 100, 50)])).toEqual([{ texto: "Curitiba", x: 112, y: 50, forca: 1 }]);
    });
    test("mesmo lugar tem um nome só, mesmo que cada nome coubesse de um lado", () => {
      expect(nomes([de("Portugal", 200, 50), de("Vila Nova de Gaia", 200, 50)])).toEqual(["Vila Nova de Gaia"]);
    });
    test("entre vizinhos o mais novo ganha, e os afastados ficam", () => {
      expect(nomes([de("Longe", 100, 90), de("Velho", 100, 50), de("Novo", 104, 55)])).toEqual(["Novo", "Longe"]);
      // Lado a lado sem se tocar.
      expect(nomes([de("Um", 20, 50), de("Dois", 100, 50)])).toEqual(["Dois", "Um"]);
    });
    test("não cobre o servidor, e quem está quase em cima dele ainda tem nome", () => {
      expect(por([de("Curitiba", 100, 50)], [130, 50, 1])[0]!.x).toBe(8);
      expect(por([de("Curitiba", 100, 50)], [130, 50, -1])[0]!.x).toBe(112); // do lado de trás não atrapalha
      expect(por([de("Curitiba", 100, 50)], [130, 80, 1])[0]!.x).toBe(112);
      // No canto, o lado livre pode pedir um nome mais curto.
      expect(por([de("Curitiba", 70, 50)], [100, 50, 1])[0]).toMatchObject({ texto: "Curi…", x: 8 });
      for (const [dx, dy] of [[0, 0], [3.6, 0], [-3.6, 0], [3.6, 3.6], [0, -3.6]] as const)
        expect(nomes([de("Curitiba", 150, 50)], [150 + dx, 50 + dy, 1])).toEqual(["Curitiba"]);
    });
    test("o apontado ganha dos mais novos, e os afastados ficam", () => {
      const velho = { ...de("Velho", 100, 50), apontado: true };
      expect(nomes([velho, de("Longe", 100, 90), de("Novo", 104, 55)])).toEqual(["Velho", "Longe"]);
    });
    test("o apontado só cobre o servidor quando inteiro não cabe do outro lado", () => {
      const apontar = (x: number, servidor: Vetor, largura?: number) => por([{ ...de("Curitiba", x, 50), apontado: true }], servidor, largura)[0];
      expect(apontar(100, [130, 50, 1])).toMatchObject({ texto: "Curitiba", x: 8 });
      expect(apontar(70, [100, 50, 1])).toMatchObject({ texto: "Curitiba", x: 82 });
      expect(nomes([de("Curitiba", 20, 50)], [50, 50, 1])).toEqual([]);
      expect(apontar(20, [50, 50, 1])).toMatchObject({ texto: "Curitiba", x: 32 });
      // Inteiro não cabe em lado nenhum: fica no que não cobre.
      expect(apontar(60, [90, 50, 1], 130)).toMatchObject({ texto: "Cur…", x: 8 });
    });
    test("outra visita do mesmo ponto nem é medida", () => {
      let medidas = 0;
      porNomes(Array.from({ length: 40 }, () => de("Curitiba", 100, 50)), null, 300, (s) => { medidas++; return medir(s); });
      const uma = medidas;
      medidas = 0;
      porNomes([de("Curitiba", 100, 50)], null, 300, (s) => { medidas++; return medir(s); });
      expect(uma).toBe(medidas);
    });
    test("o nome dura mais que o arco e se apaga no último segundo", () => {
      expect(DURACAO_NOME).toBe(8000);
      expect([0, DURACAO, 7000, 7500, 8000, 9000, Infinity].map(forcaDoNome)).toEqual([1, 1, 1, 0.5, 0, 0, 0]);
    });
    test("acha o lugar mais próximo do mouse", () => {
      const lugares: Vetor[] = [[100, 100, 1], [103, 100, 1], [200, 100, 1], [150, 100, -0.1]];
      expect(maisProximo(lugares, 101, 100, 14)).toBe(0);
      expect(maisProximo(lugares, 102, 100, 14)).toBe(1);
      expect(maisProximo(lugares, 200, 113, 14)).toBe(2);
      expect(maisProximo(lugares, 200, 115, 14)).toBe(-1);
      expect(maisProximo(lugares, 150, 100, 14)).toBe(-1); // do lado de trás
      expect(maisProximo([[100, 100, 1], [100, 100, 1]], 100, 100, 14)).toBe(1); // o mais novo
      expect(maisProximo([], 100, 100, 14)).toBe(-1);
    });
    test("do lado de trás não tem nome nem tira o de ninguém", () => {
      expect(nomes([de("Curitiba", 100, 50), de("Atrás", 100, 50, -0.1)])).toEqual(["Curitiba"]);
    });
  });
});

describe("opções avançadas", () => {
  const vazias = (): Avancadas => ({
    versao: "a1",
    destino: "http://192.0.2.21:3000",
    opcoes: { cloudflare: "", outros: [], balanceamento: "", pesos: [], regras: [], sem_regra: "", cabecalhos: [], seguranca: { hsts_dias: 0, hsts_subdominios: false, hsts_preload: false, nosniff: false, referencia: "", esconder_servidor: false }, senha: null, pagina: "" },
  });
  const com = (mudar: (r: Rascunho) => void) => {
    const r = rascunhoDe(vazias());
    mudar(r);
    return pedidoDe(r);
  };

  test("sem mexer, o que volta para o painel é o que veio", () => {
    expect(com(() => {})).toEqual(vazias());
    expect(mudancas(vazias(), com(() => {}))).toEqual([]);
    const pagina = { ...vazias(), destino: "" };
    pagina.opcoes.pagina = "<p>oi</p>";
    expect(rascunhoDe(pagina).tipo).toBe("pagina");
    expect(pedidoDe(rascunhoDe(pagina))).toEqual(pagina);
    const recusa = { ...vazias(), destino: "" };
    recusa.opcoes.sem_regra = "404";
    expect(rascunhoDe(recusa).tipo).toBe("regras");
    expect(pedidoDe(rascunhoDe(recusa))).toEqual(recusa);
  });
  test("trocar o que o site mostra não manda sobras do tipo anterior", () => {
    const r = rascunhoDe(vazias());
    r.opcoes.outros = ["192.0.2.22"];
    r.opcoes.pagina = "<p>oi</p>";
    expect(pedidoDe(r).opcoes.pagina).toBe("");
    expect(pedidoDe({ ...r, tipo: "pagina" })).toMatchObject({ destino: "", opcoes: { outros: [], pagina: "<p>oi</p>", sem_regra: "" } });
    expect(pedidoDe({ ...r, tipo: "regras" })).toMatchObject({ destino: "", opcoes: { outros: [], pagina: "", sem_regra: "404" } });
  });
  test("o tipo de balanceamento só vai com dois destinos e os pesos só com o tipo deles", () => {
    const dois = (balanceamento: Avancadas["opcoes"]["balanceamento"]) => com((r) => { Object.assign(r.opcoes, { outros: ["192.0.2.22", "192.0.2.23"], balanceamento, pesos: [3, 1, 1] }); });
    expect(dois("peso").opcoes).toMatchObject({ balanceamento: "peso", pesos: [3, 1, 1] });
    expect(dois("reserva").opcoes).toMatchObject({ balanceamento: "reserva", pesos: [] });
    expect(pedidoDe({ ...rascunhoDe(dois("peso")), tipo: "pagina" }).opcoes).toMatchObject({ balanceamento: "", pesos: [] });
    const um = rascunhoDe(dois("peso"));
    um.opcoes.outros = [];
    expect(pedidoDe(um).opcoes).toMatchObject({ balanceamento: "", pesos: [] });
    expect(rascunhoDe(dois("")).opcoes.pesos).toEqual([1, 1, 1]);
    expect((["", "peso", "menos_conexoes", "mesmo_servidor", "reserva"] as const).map((t) => resumir("destino", dois(t)))).toEqual([
      "Divide os hits entre 3 destinos, em rodízio.",
      "Divide os hits entre 3 destinos, por peso.",
      "Divide os hits entre 3 destinos, por menos conexões.",
      "Divide os hits entre 3 destinos, com cada visitante no mesmo servidor.",
      "Envia para http://192.0.2.21:3000 e deixa 2 destinos de reserva.",
    ]);
    // Só o peso muda: aparece no resumo e fica quando outra pessoa salvou no meio.
    const r = rascunhoDe(dois("peso"));
    r.opcoes.pesos = [9, 1, 1];
    expect(mudancas(dois("peso"), pedidoDe(r))).toEqual([{ secao: "destino", texto: "Divide os hits entre 3 destinos, por peso. O conteúdo mudou." }]);
    expect(pedidoDe(reaplicar(r, dois("peso"), { ...dois("reserva"), versao: "b2" }).rascunho).opcoes).toMatchObject({ balanceamento: "peso", pesos: [9, 1, 1] });
  });
  test("o resumo diz em palavras o que muda", () => {
    expect(mudancas(vazias(), com((r) => { r.opcoes.cloudflare = "exigir"; r.opcoes.senha = { usuario: "convidado", valor: "senha-de-teste" }; }))).toEqual([
      { secao: "senha", texto: "Pede usuário e senha. O usuário é convidado." },
      { secao: "cloudflare", texto: "Só aceita hits que vêm da Cloudflare." },
    ]);
    // Uma mudança que a frase não mostra também aparece.
    const antes = com((r) => { r.opcoes.cabecalhos = [{ nome: "X-Chave", valor: null, secreto: true }]; });
    const depois = structuredClone(antes);
    depois.opcoes.cabecalhos[0]!.valor = "segredo-novo";
    expect(mudancas(antes, depois)).toEqual([{ secao: "cabecalhos", texto: "Manda X-Chave. O conteúdo mudou." }]);
    const pagina = com((r) => { r.tipo = "pagina"; r.opcoes.pagina = "<p>oi</p>"; });
    expect(mudancas(vazias(), pagina)).toEqual([{ secao: "destino", texto: "Mostra uma página fixa." }]);
  });
  test("o que outra pessoa salvou entra e o que foi digitado aqui fica", () => {
    const r = rascunhoDe(vazias());
    r.opcoes.seguranca.nosniff = true;
    r.opcoes.cloudflare = "confiar";
    const novas = { ...vazias(), versao: "b2" };
    novas.opcoes.senha = { usuario: "convidado", valor: null };
    novas.opcoes.cloudflare = "exigir";
    const { rascunho, deFora, trocadas } = reaplicar(r, vazias(), novas);
    const pedido = pedidoDe(rascunho);
    expect(pedido.versao).toBe("b2");
    expect(pedido.opcoes.senha).toEqual({ usuario: "convidado", valor: null });
    expect(pedido.opcoes.seguranca.nosniff).toBe(true);
    expect(pedido.opcoes.cloudflare).toBe("confiar");
    expect(deFora).toEqual(["senha"]);
    expect(trocadas).toEqual(["cloudflare"]);
    expect(mudancas(novas, pedido).map((m) => m.secao)).toEqual(["seguranca", "cloudflare"]);
    // O que o site mostra anda junto: destino, página e o resto das regras.
    const pagina = { ...rascunhoDe(vazias()), tipo: "pagina" as const };
    pagina.opcoes.pagina = "<p>oi</p>";
    const outro = { ...vazias(), versao: "b2", destino: "http://192.0.2.99:80" };
    expect(pedidoDe(reaplicar(pagina, vazias(), outro).rascunho)).toMatchObject({ destino: "", opcoes: { pagina: "<p>oi</p>", outros: [] } });
    expect(pedidoDe(reaplicar(rascunhoDe(vazias()), vazias(), outro).rascunho).destino).toBe("http://192.0.2.99:80");
  });
  test("o erro do painel abre a opção certa", () => {
    for (const [campo, secao] of [["destino", "destino"], ["outros.0", "destino"], ["balanceamento", "destino"], ["pesos.1", "destino"], ["pagina", "destino"], ["sem_regra", "destino"], ["regras.2.cabecalhos.0.valor", "regras"], ["cabecalhos", "cabecalhos"], ["seguranca.hsts_dias", "seguranca"], ["senha.valor", "senha"], ["cloudflare", "cloudflare"]]) {
      expect(secaoDoCampo(campo)).toBe(secao);
    }
    expect(secaoDoCampo("outra")).toBeUndefined();
    expect(secaoDoCampo(undefined)).toBeUndefined();
  });
});

test("a mesma rede escrita de outro jeito é a mesma", () => {
  for (const [texto, normal] of [
    ["192.168.1.40/24", "192.168.1.0/24"], [" 10.0.0.5/32 ", "10.0.0.5"], ["10.0.0.5", "10.0.0.5"], ["10.255.0.0/9", "10.128.0.0/9"],
    ["FD00:0:0:0:1:0:0:7/64", "fd00::/64"], ["fd00:0::0001", "fd00::1"], ["fd00::1/128", "fd00::1"], ["fe80::1%en0", "fe80::1"],
    ["::ffff:10.0.0.5", "10.0.0.5"], ["::ffff:10.0.0.5/120", "10.0.0.0/24"],
    // O que não é uma rede volta como veio: quem recusa é o painel.
    ["10.0.0.0/33", "10.0.0.0/33"], ["10.0.0.0/", "10.0.0.0/"], ["10.0.0", "10.0.0"], ["casa", "casa"], ["", ""],
  ]) expect(redeNormal(texto!)).toBe(normal);
});

describe("tráfego", () => {
  const v = (id: number, mais: Partial<Visita> = {}): Visita => ({ id, hora: new Date(1_800_000_000_000 + id * 1000).toISOString(), site: "a.example", metodo: "GET", caminho: "/", ip: "203.0.113.7", status: 200, ms: 1, pausa: false, pais: "BR", cidade: "", estado: "", origem: null, robo: "", navegador: "", sistema: "", posicao: null, ...mais });

  test("o filtro da tela é o mesmo do painel", () => {
    expect(passa(v(1), SEM_FILTRO, undefined)).toBe(true);
    const erro = { ...SEM_FILTRO, erro: true };
    expect([200, 404, 499, 500, 502].map((status) => passa(v(1, { status }), erro, "BR"))).toEqual([false, false, false, true, true]);
    expect(passa(v(1, { status: 503, pausa: true }), erro, "BR")).toBe(false);
    const site = { ...SEM_FILTRO, site: "a.example" };
    expect([passa(v(1), site, "BR"), passa(v(1, { site: "b.example" }), site, "BR")]).toEqual([true, false]);
    const fora = { ...SEM_FILTRO, fora: true };
    expect(["BR", "PT", "local", ""].map((pais) => passa(v(1, { pais }), fora, "BR"))).toEqual([false, true, false, false]);
    expect(passa(v(1, { pais: "PT" }), fora, undefined)).toBe(false);
    expect(passa(v(1, { pais: "PT", status: 200 }), { ...fora, erro: true }, "BR")).toBe(false);
    expect(["", "?", "Google"].map((robo) => passa(v(1, { robo }), { ...SEM_FILTRO, semRobos: true }, "BR"))).toEqual([true, false, false]);
  });
  test("o endereço leva só os filtros ligados e o cursor como veio", () => {
    expect(rotaTrafego(SEM_FILTRO)).toBe("/api/trafego");
    expect(rotaTrafego({ erro: true, fora: true, semRobos: true, site: "a.example" }, "1798-42")).toBe("/api/trafego?erro=1&fora=1&sem_robos=1&site=a.example&antes=1798-42");
    expect(rotaTrafego({ ...SEM_FILTRO, site: "a&erro=1" })).toBe("/api/trafego?site=a%26erro%3D1");
  });
  test("as visitas ao vivo entram antes da página, sem repetir nem voltar no tempo", () => {
    const ids = (l: Visita[]) => l.map((x) => x.id);
    expect(ids(juntar([v(9), v(8), v(7), v(3)], [v(7), v(6)]))).toEqual([9, 8, 7, 6]);
    expect(ids(juntar([v(2)], []))).toEqual([2]);
    // Mesmo instante: vale o número. O painel corta os zeros do fim da hora.
    const hora = "2026-12-26T14:05:31.5Z";
    expect(ids(juntar([v(6, { hora: "2026-12-26T14:05:31.482Z" }), v(5, { hora })], [v(4, { hora })]))).toEqual([5, 4]);
  });
});

test("cidade e estado: sigla no Brasil, nome por extenso fora", () => {
  const siglas = {
    Acre: "AC", Alagoas: "AL", Amapá: "AP", Amazonas: "AM", Bahia: "BA", Ceará: "CE", "Distrito Federal": "DF", "Espírito Santo": "ES", Goiás: "GO",
    Maranhão: "MA", "Mato Grosso": "MT", "Mato Grosso do Sul": "MS", "Minas Gerais": "MG", Pará: "PA", Paraíba: "PB", Paraná: "PR", Pernambuco: "PE", Piauí: "PI",
    "Rio de Janeiro": "RJ", "Rio Grande do Norte": "RN", "Rio Grande do Sul": "RS", Rondônia: "RO", Roraima: "RR", "Santa Catarina": "SC", "São Paulo": "SP", Sergipe: "SE", Tocantins: "TO",
  };
  expect(new Set(Object.values(siglas)).size).toBe(27);
  for (const [estado, sigla] of Object.entries(siglas)) expect(cidadeEEstado({ pais: "BR", cidade: "Santos", estado })).toEqual(["Santos", sigla]);
  for (const [pais, cidade, estado, quero] of [
    ["BR", "São Paulo", "São Paulo", "São Paulo, SP"], ["BR", "", "Bahia", "BA"], ["BR", "Curitiba", "", "Curitiba"], ["BR", "X", "Outro", "X, Outro"], ["BR", "X", "constructor", "X, constructor"],
    ["US", "Mountain View", "California", "Mountain View, California"], ["PT", "Lisbon", "Lisbon", "Lisbon"], ["PT", "Santos", "Bahia", "Santos, Bahia"], ["PT", "", "Lisbon", "Lisbon"],
    ["PT", "", "", ""], ["local", "", "", ""], ["", "", "", ""],
  ] as const) expect(cidadeEEstado({ pais, cidade, estado }).join(", ")).toBe(quero);
});

test("a senha sorteada passa no que o painel aceita", () => {
  const senhas = Array.from({ length: 200 }, novaSenha);
  // O mesmo que conferirSenha cobra em internal/site/opcoes.go: 12 a 72, só ASCII visível.
  for (const s of senhas) expect(s).toMatch(/^[ -~]{12,72}$/);
  expect(new Set(senhas).size).toBe(senhas.length);
});

describe("interpretarLembrado", () => {
  const periodo = (d: number) => [30, 60, 365].includes(d);
  test("devolve o valor guardado quando é válido", () => {
    expect(interpretarLembrado("365", 30, periodo)).toBe(365);
    expect(interpretarLembrado("false", true)).toBe(false);
  });
  test("devolve o inicial quando falta, não é JSON ou o validador recusa", () => {
    expect(interpretarLembrado(null, 30, periodo)).toBe(30);
    expect(interpretarLembrado("quebrado", 30, periodo)).toBe(30);
    expect(interpretarLembrado("45", 30, periodo)).toBe(30);
  });
});

describe("t (i18n)", () => {
  test("devolve a frase em pt e preenche %s", () => {
    expect(t("Rede local")).toBe("Rede local");
    expect(t("Faltam %s para chegar a 12 caracteres.", 3)).toBe("Faltam 3 para chegar a 12 caracteres.");
  });
  test("idioma sem tradução cai na frase em pt", () => {
    definirIdioma("en");
    try {
      expect(t("frase só em pt")).toBe("frase só em pt");
    } finally {
      definirIdioma("pt");
    }
  });
  test("texto do servidor é traduzido, também o gravado antes, e o de fora fica igual", () => {
    expect(frase("a sessão terminou")).toBe("A sessão terminou.");
    definirIdioma("en");
    try {
      expect(frase("Entre de novo com a senha.")).toBe("Sign in again with your password.");
      expect(frase("o certificado de *.exemplo.com não foi emitido: o limite de pedidos da autoridade certificadora foi atingido"))
        .toBe("The certificate of *.exemplo.com was not issued: the certificate authority’s request limit was reached.");
      expect(doServidor("Resposta da Cloudflare: HTTP 403, código 10000, código 9109")).toBe("Cloudflare response: HTTP 403, code 10000, code 9109");
      definirIdioma("fr");
      expect(doServidor("Mensagem do nginx: [emerg] bind() to 0.0.0.0:80 failed (13: Permission denied)")).toBe("Message de nginx : [emerg] bind() to 0.0.0.0:80 failed (13: Permission denied)");
      expect(doServidor("dial tcp: <b>$& (x</b>: refused")).toBe("dial tcp: <b>$& (x</b>: refused");
      const aninhado = "a: b [".repeat(40) + "x" + "]".repeat(40); // sem a memória, não termina
      expect(doServidor(aninhado)).toBe(aninhado);
      expect(doServidor("write tcp: use of closed network connection")).toBe("write tcp: use of closed network connection");
    } finally {
      definirIdioma("pt");
    }
  });

  test("polonês: 21 não é singular", () => {
    definirIdioma("pl");
    try {
      expect([0, 1, 2, 5, 12, 21, 22, 25].map((n) => plural(n, "a", "b|c")).join("")).toBe("cabcccbc");
    } finally {
      definirIdioma("pt");
    }
  });

  test("grego: hora de 24 horas", () => {
    definirIdioma("el");
    try {
      expect(horaMinuto(new Date(2026, 11, 28, 17, 5))).toBe("17:05");
    } finally {
      definirIdioma("pt");
    }
  });

  test("procedência: de onde veio e com o quê", () => {
    const de = (mais: object) => procedencia({ site: "a.example", origem: "", robo: "", navegador: "", sistema: "", ...mais }).join(" · ");
    expect(de({ origem: null })).toBe("");
    expect(de({ origem: "x.com", navegador: "Chrome", sistema: "iPhone" })).toBe("Veio do x.com · Chrome no iPhone");
    expect(de({ sistema: "Linux" })).toBe("Sem origem informada · Linux");
    expect(de({ origem: "www.a.example", navegador: "Safari" })).toBe("Safari");
    expect([de({ robo: "Google" }), de({ robo: "?" }), de({ robo: "?", origem: "b.example" })]).toEqual(["Robô do Google", "Provável robô", "Provável robô · Veio do b.example"]);
  });

  test("russo: a palavra segue o fim do número", () => {
    definirIdioma("ru");
    try {
      expect([0, 1, 2, 5, 11, 12, 21, 24, 111].map((n) => plural(n, "a", "b|c")).join("")).toBe("cabcccabc");
    } finally {
      definirIdioma("pt");
    }
  });

  test("chinês: ponto próprio e sem plural", () => {
    definirIdioma("zh");
    try {
      expect(frase("Você ainda não saiu")).toMatch(/[^.。]。$/);
      expect(frase("未知。")).toBe("未知。");
      expect(contar(1, "um", "varios")).toBe("1 varios");
    } finally {
      definirIdioma("pt");
    }
  });
});
