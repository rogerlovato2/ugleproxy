import { type RefObject, useEffect, useEffectEvent, useRef } from "react";
import type { Posicao, Visita } from "../api";
import { APAGAR_NOME, type Arco, type Camera, caminhoDoArco, DURACAO, DURACAO_NOME, forcaDoNome, lancar, maisProximo, PONTOS, porNomes, projetor, trecho, type Vetor, vetor } from "../globo";
import { bandeira, cidadeEEstado, nomePais, situacaoVisita, visivel } from "../formato";
import { t } from "../i18n";

/** Quantos lugares de visitas recentes continuam marcados depois do arco. */
const MARCADOS = 40;
/** Os pontos de terra vão para a tela em poucos grupos de mesma força: um a um seria lento. */
const GRUPOS = 6;
/** A que distância do lugar, em pixels, o mouse e o dedo o acertam. */
const ACERTO_MOUSE = 14;
const ACERTO_DEDO = 22;
/** Mexer mais que isso, em pixels, é arrastar. Segurar mais que isso, em milissegundos, não é toque curto. */
const FOLGA = 5;
const TOQUE = 500;
const REDUZIR = "(prefers-reduced-motion: reduce)";

type Cena = { lat: number; lon: number; relogio: number; arcos: Arco[]; lugares: Lugar[] };
type Lugar = { de: Vetor; nome: string; em: number };
/** O lugar do mouse, com força total, ou o do último toque, que se apaga como os outros. */
type Apontado = { lugar: Lugar; forca: number } | null;
type Props = { servidor: Posicao | null; girando: boolean; receber: RefObject<(v: Visita) => void> };

export function Globo({ servidor, girando, receber }: Props) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const cena = useRef<Cena>({ lat: 6, lon: servidor ? servidor.lon - 5 : -52, relogio: 0, arcos: [], lugares: [] });
  const [lat, lon] = [servidor?.lat, servidor?.lon];
  // Fora do efeito abaixo: recomeçar tudo a cada clique perderia a visita que chega na mesma hora.
  const gira = useEffectEvent(() => girando);

  useEffect(() => {
    const tela = canvas.current!;
    const c = cena.current;
    const alvo = lat === undefined || lon === undefined ? null : vetor(lat, lon);
    const calmo = matchMedia(REDUZIR);
    const escuro = matchMedia("(prefers-color-scheme: dark)");
    let quadro = 0;
    let antes = 0;
    let aVista = false;
    let mudou = true;
    let pega: { x: number; y: number; lat: number; lon: number; em: number; arrastou: boolean } | null = null;
    let mouse: { x: number; y: number } | null = null;
    let sob: Lugar | undefined;
    let toque: Lugar | null = null;

    const desenhar = () => pintar(tela, c, alvo, sob ? { lugar: sob, forca: 1 } : toque && { lugar: toque, forca: forcaDoNome(c.relogio - toque.em) });
    const achar = (x: number, y: number, raio: number) => {
      const projetar = projetor(camera(tela, c));
      return c.lugares[maisProximo(c.lugares.map((l) => projetar(l.de)), x, y, raio)];
    };
    const apontar = () => {
      const agora = mouse ? achar(mouse.x, mouse.y, ACERTO_MOUSE) : undefined;
      if (agora === sob) return;
      sob = agora;
      tela.style.cursor = sob ? "pointer" : "";
      mudou = true;
    };
    const andar = (agora: number) => {
      // Depois de uma parada, o globo continua de onde estava, sem salto.
      const passou = antes ? Math.min(50, agora - antes) : 0;
      antes = agora;
      c.relogio += passou;
      // Como a Terra, de oeste para leste: o lado que se vê anda da esquerda para a direita.
      if (!pega && gira()) {
        c.lon -= passou * 0.004;
        mudou = true;
      }
      // O quadro em que o último arco sai ainda é desenhado, já sem ele.
      if (c.arcos.length) mudou = true;
      c.arcos = c.arcos.filter((a) => c.relogio - a.em < DURACAO);
      // Um nome parado não pede desenho. Só enquanto se apaga e no quadro em que sai.
      const apagando = ({ em }: Lugar) => c.relogio - em > DURACAO_NOME - APAGAR_NOME && c.relogio - em - passou < DURACAO_NOME;
      if (c.lugares.some(apagando) || (toque && apagando(toque))) mudou = true;
      apontar();
      if (mudou) desenhar();
      mudou = false;
      quadro = requestAnimationFrame(andar);
    };
    const conferir = () => {
      mudou = true;
      // O relógio deles para junto: ficariam presos no meio do caminho.
      if (calmo.matches) {
        c.arcos = [];
        c.lugares = c.lugares.map((l) => ({ ...l, em: -Infinity }));
        mouse = toque = null;
        apontar();
      }
      const anda = aVista && !calmo.matches && !document.hidden;
      if (anda && quadro) return;
      cancelAnimationFrame(quadro);
      quadro = antes = 0;
      if (anda) quadro = requestAnimationFrame(andar);
      else desenhar();
    };

    receber.current = (v) => {
      if (!quadro || !v.posicao) return;
      const de = vetor(v.posicao.lat, v.posicao.lon);
      c.arcos = lancar(c.arcos, { de, ruim: situacaoVisita(v).ruim, em: c.relogio }, c.relogio);
      c.lugares = [...c.lugares, { de, nome: visivel((v.cidade && cidadeEEstado(v).join(", ")) || `${bandeira(v.pais)}\u00a0${nomePais(v.pais)}`.trim()), em: c.relogio }].slice(-MARCADOS);
      mudou = true;
    };

    const pegar = (e: PointerEvent) => {
      if (e.button !== 0) return;
      pega = { x: e.clientX, y: e.clientY, lat: c.lat, lon: c.lon, em: e.timeStamp, arrastou: false };
      tela.setPointerCapture(e.pointerId);
    };
    const mover = (e: PointerEvent) => {
      if (pega && Math.hypot(e.clientX - pega.x, e.clientY - pega.y) > FOLGA) pega.arrastou = true;
      // Sem o quadro andando, com movimento reduzido, não há nomes.
      if (e.pointerType !== "touch" && quadro) mouse = pega?.arrastou ? null : { x: e.offsetX, y: e.offsetY };
      if (!pega) return;
      c.lon = pega.lon - (e.clientX - pega.x) * 0.35;
      c.lat = Math.max(-90, Math.min(90, pega.lat + (e.clientY - pega.y) * 0.35));
      mudou = true;
      if (!quadro) desenhar();
    };
    const largar = (e: PointerEvent) => {
      if (!pega || !quadro) {
        pega = null;
        return;
      }
      if (e.pointerType !== "touch") mouse = { x: e.offsetX, y: e.offsetY };
      else if (!pega.arrastou && e.timeStamp - pega.em < TOQUE) {
        const lugar = achar(e.offsetX, e.offsetY, ACERTO_DEDO);
        toque = lugar ? { ...lugar, em: c.relogio } : null;
        mudou = true;
      }
      pega = null;
    };
    const sair = () => { mouse = null; };
    // O dedo estava rolando a página: o globo volta para onde estava.
    const desistir = () => {
      if (!pega) return;
      [c.lat, c.lon] = [pega.lat, pega.lon];
      pega = null;
      mudou = true;
      if (!quadro) desenhar();
    };
    tela.addEventListener("pointerdown", pegar);
    tela.addEventListener("pointermove", mover);
    tela.addEventListener("pointerup", largar);
    tela.addEventListener("pointercancel", desistir);
    tela.addEventListener("pointerleave", sair);
    document.addEventListener("visibilitychange", conferir);
    calmo.addEventListener("change", conferir);
    escuro.addEventListener("change", conferir);
    const tema = new MutationObserver(conferir);
    tema.observe(document.documentElement, { attributeFilter: ["data-tema"] });
    const tamanho = new ResizeObserver(conferir);
    tamanho.observe(tela);
    const vista = new IntersectionObserver((entradas) => {
      aVista = entradas.at(-1)!.isIntersecting;
      conferir();
    });
    vista.observe(tela);
    return () => {
      cancelAnimationFrame(quadro);
      receber.current = () => {};
      tela.removeEventListener("pointerdown", pegar);
      tela.removeEventListener("pointermove", mover);
      tela.removeEventListener("pointerup", largar);
      tela.removeEventListener("pointercancel", desistir);
      tela.removeEventListener("pointerleave", sair);
      tela.style.cursor = "";
      document.removeEventListener("visibilitychange", conferir);
      calmo.removeEventListener("change", conferir);
      escuro.removeEventListener("change", conferir);
      tema.disconnect();
      tamanho.disconnect();
      vista.disconnect();
    };
  }, [lat, lon, receber]);

  return <canvas ref={canvas} role="img" aria-label={t("Globo com a origem dos hits. As listas de países e de hits trazem os mesmos dados.")} />;
}

function camera(tela: HTMLCanvasElement, { lat, lon }: Cena): Camera {
  const [largura, altura] = [tela.clientWidth, tela.clientHeight];
  return { lat, lon, x: largura / 2, y: altura / 2, raio: Math.min(largura, altura) * 0.44 };
}

function pintar(tela: HTMLCanvasElement, c: Cena, servidor: Vetor | null, apontado: Apontado) {
  const cx = tela.getContext("2d")!;
  const densidade = devicePixelRatio || 1;
  const [largura, altura] = [tela.clientWidth, tela.clientHeight];
  const [w, h] = [Math.round(largura * densidade), Math.round(altura * densidade)];
  if (tela.width !== w || tela.height !== h) [tela.width, tela.height] = [w, h];
  const estilo = getComputedStyle(tela);
  const cor = (nome: string) => estilo.getPropertyValue(nome);
  const vista = camera(tela, c);
  const { x, y, raio } = vista;
  const projetar = projetor(vista);
  const circulo = (a: number, b: number, r: number) => {
    cx.moveTo(a + r, b);
    cx.arc(a, b, r, 0, 2 * Math.PI);
  };

  cx.setTransform(densidade, 0, 0, densidade, 0, 0);
  cx.clearRect(0, 0, largura, altura);
  cx.beginPath();
  circulo(x, y, raio);
  cx.fillStyle = cor("--mar");
  cx.fill();
  cx.strokeStyle = cor("--linha");
  cx.lineWidth = 1;
  cx.stroke();

  const grupos = Array.from({ length: GRUPOS }, () => [] as Vetor[]);
  for (const p of PONTOS) {
    const v = projetar(p);
    if (v[2] > 0) grupos[Math.min(GRUPOS - 1, Math.floor(v[2] * GRUPOS))]!.push(v);
  }
  cx.fillStyle = cor("--terra");
  grupos.forEach((grupo, i) => {
    cx.globalAlpha = 0.25 + (0.75 * (i + 0.5)) / GRUPOS;
    cx.beginPath();
    for (const [a, b, z] of grupo) circulo(a, b, raio * 0.0062 * (0.5 + 0.5 * z) + 0.35);
    cx.fill();
  });
  cx.globalAlpha = 1;

  const marcar = (v: Vetor, tinta: string, r: number) => {
    const [a, b, z] = projetar(v);
    if (z <= 0) return;
    cx.fillStyle = tinta;
    cx.beginPath();
    circulo(a, b, r);
    cx.fill();
  };
  const verde = cor("--verde");
  for (const lugar of c.lugares) marcar(lugar.de, verde, 3);

  cx.lineWidth = 2;
  for (const arco of c.arcos) {
    const idade = c.relogio - arco.em;
    const { inicio, fim, forca } = trecho(idade);
    cx.strokeStyle = cor(arco.ruim ? "--texto-ruim" : "--texto-verde");
    if (servidor) {
      const em = caminhoDoArco(arco.de, servidor);
      let riscando = false;
      cx.globalAlpha = forca;
      cx.beginPath();
      for (let i = 0; i <= 40; i++) {
        const [a, b, z] = projetar(em(inicio + ((fim - inicio) * i) / 40));
        const escondido = z < 0 && Math.hypot(a - x, b - y) < raio;
        if (!escondido) riscando ? cx.lineTo(a, b) : cx.moveTo(a, b);
        riscando = !escondido;
      }
      cx.stroke();
    }
    // Um anel se abre no lugar de onde a visita veio.
    const [a, b, z] = projetar(arco.de);
    const abertura = 1 - idade / 1800;
    if (z > 0 && abertura > 0) {
      cx.globalAlpha = abertura;
      cx.beginPath();
      circulo(a, b, 3 + (1 - abertura) * 15);
      cx.stroke();
    }
  }
  const origens = c.lugares.map((l) => ({ nome: l.nome, em: projetar(l.de), forca: forcaDoNome(c.relogio - l.em) })).filter((o) => o.forca > 0);
  const primeiro = apontado && { nome: apontado.lugar.nome, em: projetar(apontado.lugar.de), forca: apontado.forca, apontado: true };
  cx.font = `13px ${estilo.fontFamily}`;
  cx.textAlign = "left";
  cx.textBaseline = "middle";
  cx.lineWidth = 4;
  cx.lineJoin = "round";
  cx.strokeStyle = cor("--mar");
  cx.fillStyle = cor("--tinta");
  for (const n of porNomes(primeiro?.forca ? [...origens, primeiro] : origens, servidor && projetar(servidor), largura, (s) => cx.measureText(s).width)) {
    cx.globalAlpha = n.forca;
    cx.strokeText(n.texto, n.x, n.y);
    cx.fillText(n.texto, n.x, n.y);
  }
  cx.globalAlpha = 1;
  if (servidor) {
    marcar(servidor, cor("--tinta"), 5);
    marcar(servidor, verde, 3);
  }
}
