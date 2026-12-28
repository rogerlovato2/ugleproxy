// Faz public/mapa a partir do Natural Earth 5.1.1 (domínio público, naturalearthdata.com).
//
//   curl -O https://naciscdn.org/naturalearth/50m/cultural/ne_50m_admin_0_countries.zip
//   curl -O https://naciscdn.org/naturalearth/10m/cultural/ne_10m_admin_1_states_provinces.zip
//   node ferramentas/gerar-mapa.mjs PASTA_COM_OS_DOIS public/mapa
//
// Precisa do unzip. Os países seguem a ISO 3166, como a base DB-IP: a Guiana Francesa e as
// outras partes com código próprio saem da França, e a Crimeia fica na Ucrânia.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { chave } from "../src/mapa.ts";

const PAISES = ["ne_50m_admin_0_countries", "5fed433373581fa648920435f937d95f2d3c0200e067409c6478dcdf1b853139"];
const ESTADOS = ["ne_10m_admin_1_states_provinces", "efc59726337323058f9446210adc96673179cd344e053666ee3d28cb58ba2b05"];
const TETO_ARQUIVO = 200_000;
const TETO_TOTAL = 4_000_000;

/** Partes com código próprio, por um retângulo: país de origem, código, oeste, sul, leste, norte. */
const TERRITORIOS = [
  ["FR", "GF", -55, 2, -51, 6], ["FR", "GP", -62, 15.8, -60.9, 16.6], ["FR", "MQ", -61.3, 14.3, -60.7, 15], ["FR", "RE", 55, -21.5, 56, -20.8], ["FR", "YT", 44.9, -13.1, 45.4, -12.5],
  ["NO", "SJ", -10, 70.5, 35, 81], ["NO", "BV", 3, -55, 4, -54], ["NL", "BQ", -69, 11.9, -62.9, 17.8], ["AU", "CX", 105, -11, 106, -10], ["AU", "CC", 96, -13, 97.5, -11], ["RU", "UA", 32.4, 44.3, 36.7, 46.3],
];
/** Svalbard fica ao norte dos 74 graus: o retângulo de SJ não pode levar a Noruega continental. */
const ehTerritorio = ([, para, o, s, l, n], [x, y]) => x > o && x < l && y > s && y < n && (para !== "SJ" || y > 74 || x < 0);

/** Sem código ISO no Natural Earth. */
const SEM_CODIGO = { Somaliland: "SO", "Northern Cyprus": "CY", "Baykonur Cosmodrome": "KZ" };

const porRegiao = (nomes) => (x) => nomes[x.region] && [nomes[x.region], x.region].flat();
const IRLANDA = { Ulster: ["Donegal", "Cavan", "Monaghan"], Connacht: ["Leitrim", "Sligo", "Galway", "Mayo", "Roscommon"], Munster: ["Cork", "Kerry", "Limerick", "Clare", "Waterford", "North Tipperary", "South Tipperary"] };
const NORUEGA = { "Trøndelag": ["Nord-Trøndelag", "Sør-Trøndelag"], Agder: ["Aust-Agder", "Vest-Agder"], Vestland: ["Hordaland", "Sogn og Fjordane"], Innlandet: ["Hedmark", "Oppland"] };
const grupoCom = (grupos, x) => Object.keys(grupos).find((g) => grupos[g].includes(x.name));

/** Onde a base DB-IP usa divisões maiores que as do Natural Earth. Devolve os nomes do grupo, o principal primeiro. */
const GRUPOS = {
  FR: porRegiao({ "Hauts-de-France": "Hauts-de-France", "Grand Est": "Grand Est", "Provence-Alpes-Côte-d'Azur": ["Provence-Alpes-Côte d'Azur", "Provence"], "Auvergne-Rhône-Alpes": ["Auvergne-Rhône-Alpes", "Rhône-Alpes"], "Nouvelle-Aquitaine": ["Nouvelle-Aquitaine", "New Aquitaine"], Occitanie: "Occitanie", "Bourgogne-Franche-Comté": ["Bourgogne-Franche-Comté", "Bourgogne"], "Pays de la Loire": "Pays de la Loire", Bretagne: "Brittany", Normandie: "Normandy", Corse: "Corsica", "Centre-Val de Loire": "Centre-Val de Loire", "Île-de-France": "Île-de-France" }),
  IT: porRegiao({ "Valle d'Aosta": "Aosta Valley", Piemonte: "Piedmont", Lombardia: "Lombardy", "Trentino-Alto Adige": "Trentino-Alto Adige", Liguria: "Liguria", "Emilia-Romagna": "Emilia-Romagna", Marche: "The Marches", Veneto: "Veneto", "Friuli-Venezia Giulia": "Friuli Venezia Giulia", Abruzzo: "Abruzzo", Molise: "Molise", Apulia: "Apulia", Basilicata: ["Basilicata", "Basilicate"], Calabria: "Calabria", Campania: "Campania", Lazio: "Lazio", Toscana: "Tuscany", Sicily: "Sicily", Sardegna: "Sardinia", Umbria: "Umbria" }),
  ES: porRegiao({ Ceuta: "Ceuta", Melilla: "Melilla", "Foral de Navarra": "Navarre", "País Vasco": "Basque Country", Aragón: "Aragon", Cataluña: "Catalonia", Extremadura: "Extremadura", Andalucía: "Andalusia", Galicia: "Galicia", "Castilla y León": "Castille and León", Valenciana: "Valencia", Murcia: "Murcia", Asturias: "Asturias", Cantabria: "Cantabria", "Canary Is.": "Canary Islands", "Islas Baleares": "Balearic Islands", "La Rioja": "La Rioja", "Castilla-La Mancha": "Castille-La Mancha", Madrid: "Madrid" }),
  LK: porRegiao({ "Næ̆gĕnahira paḷāta": "Eastern Province", "Uturu paḷāta": "Northern Province", "Vayamba paḷāta": "North Western Province", "Basnāhira paḷāta": "Western Province", "Dakuṇu paḷāta": "Southern Province", "Sabaragamuva paḷāta": "Sabaragamuwa Province", "Ūva paḷāta": "Uva Province", "Madhyama paḷāta": "Central Province", "Uturumæ̆da paḷāta": "North Central Province" }),
  PH: (x) => {
    const [nome] = x.region.split(" (");
    return [{ "Dinagat Islands": "Caraga", SOCCSKSARGEN: "Soccsksargen", CALABARZON: "Calabarzon", MIMAROPA: "Mimaropa", "Cordillera Administrative Region": "Cordillera", Davao: "Davao Region", Bicol: "Bicol Region" }[nome] ?? nome, nome];
  },
  BF: (x) => [x.region],
  UG: (x) => [`${x.region} Region`],
  MW: (x) => [`${x.region || { "MW-CT": "Northern", "MW-MH": "Southern" }[x.iso_3166_2]} Region`],
  BE: (x) => ({ Flemish: ["Flanders"], Walloon: ["Wallonia"] })[x.region] ?? ["Brussels Capital"],
  GB: (x) => [x.geonunit],
  RS: (x) => [x.geonunit === "Vojvodina" ? "Vojvodina" : "Central Serbia"],
  BA: (x) => (x.name.startsWith("Brčko") ? ["Brčko"] : x.region.startsWith("Rep") ? ["Srpska"] : ["Federation of B&H"]),
  TT: (x) => (x.name.endsWith("Tobago") ? ["Tobago"] : undefined),
  TW: (x) => ({ "Taipei City": ["Taipei"], "Kaohsiung City": ["Kaohsiung"], Kinmen: ["Fujian", "Fukien"] })[x.name] ?? ["Taiwan"],
  IE: (x) => (({ Connacht: ["Connacht", "Connaught"] })[grupoCom(IRLANDA, x)] ?? [grupoCom(IRLANDA, x) ?? "Leinster"]),
  // Os condados de 2020 que juntaram dois antigos. A base usa os dois jeitos.
  NO: (x) => grupoCom(NORUEGA, x) && [grupoCom(NORUEGA, x), ...NORUEGA[grupoCom(NORUEGA, x)]],
};

/** O nome que vale quando o do Natural Earth serve a dois lugares ou está trocado, pelo código ISO 3166-2. */
const NOME = {
  "CL-RM": "Santiago Metropolitan", "DK-84": "Capital Region", "HK-X03~": "Eastern", "HK-X18~": "Islands", "HR-01": "Zagreb County", "HR-21": "Zagreb", "MX-DIF": "Mexico City", "MX-MEX": "México", "MT-66": "Ħaż-Żebbuġ", "PA-1": "Bocas del Toro", "RU-AL": "Altai Republic", "RU-ALT": "Altai Krai", "RU-MOS": "Moscow", "RU-MOW": "Moscow Oblast",
  "UA-30": "Kyiv City", "UA-32": "Kyiv Oblast", "VN-39": "Đồng Nai", "VN-66": "Hưng Yên", "XK-X20~": "Pristina", "XK-X21~": "Prizren",
};
/** Como a base DB-IP escreve e o Natural Earth não. */
const OUTROS_NOMES = {
  "AO-LNO": ["Luanda Norte"], "AR-C": ["Buenos Aires F.D."], "AU-ACT": ["ACT"], "AZ-LAN": ["Lənkəran"], "AZ-XCI": ["Khojaly"], "BG-22": ["Sofia-grad", "Sofia-Capital"], "BH-13": ["Manama"], "BH-17": ["Al-muḥāfaẓat Aš-šamālīyah"], "BM-HA": ["Hamilton city"], "BM-SG": ["Saint George"],
  "BY-HM": ["Minsk City"], "BY-HO": ["Homyel’ Voblasc’"], "BY-HR": ["Grodnenskaya"], "CL-MA": ["Region of Magallanes"], "CY-02": ["Lemesos"], "CZ-ST": ["Central Bohemia"], "DE-HH": ["Free and Hanseatic City of Hamburg"], "DK-82": ["Central Jutland"], "DK-83": ["South Denmark"],
  "EG-BNS": ["Beni Suweif"], "FI-03": ["South Ostrobothnia"], "FI-04": ["South Savo"], "FI-11": ["Tampere"], "FI-14": ["North Ostrobothnia"], "FI-15": ["North Savo"], "FI-18": ["Newland"], "FI-19": ["Southwest Finland"], "GA-4": ["Ngouni"], "GE-SZ": ["Samegrelo and Zemo Svaneti"], "GT-SU": ["Suchitepeque"],
  "HR-12": ["Slavonski Brod-Posavina"], "HR-21": ["City of Zagreb"], "JO-AT": ["Tafielah"], "KH-18": ["Preah Sihanouk"], "KR-50": ["Sejong-si"], "KW-MU": ["Mubārak al Kabīr"], "KZ-ATY": ["Atyrau Oblisi"], "KZ-ZAP": ["Batys Qazaqstan"], "LA-LM": ["Loungnamtha"], "LA-XA": ["Xiagnabouli"],
  "MK-23": ["Delchevo"], "MK-30": ["Zhelino"], "MK-38": ["Karposh"], "MK-40": ["Kichevo"], "MK-42": ["Kochani"], "MK-50": ["Mavrovo i Rostusha"], "MK-60": ["Pehchevo"], "MK-63": ["Probishtip"], "MK-64": ["Radovish"], "MK-74": ["Studenichani"], "MK-82": ["Chucher Sandevo"], "MK-83": ["Shtip"], "MK-85": ["Grad Skopje"],
  "MN-063": ["East Govĭ"], "MR-01": ["Hodh Ech Chargi"], "MR-NKC": ["Nouakchott West", "Nouakchott South", "Nouakchott North", "Nouakchott Ouest", "Nouakchott Sud", "Nouakchott Nord"], "NG-FC": ["FCT"], "OM-SH": ["Southeastern"], "OM-SS": ["Northeastern"],
  "PL-DS": ["Lower Silesia"], "PL-PD": ["Podlasie"], "PL-PK": ["Subcarpathia"], "PL-SL": ["Silesia"], "PL-WN": ["Warmia-Masuria"], "PL-ZP": ["West Pomerania"], "SY-SU": ["Suwayda"], "MT-46": ["Ir-Rabat"], "SO-SD": ["Middle Shabele"], "SO-SH": ["Lower Shabeelle"], "ST-S": ["São Tomé Island"], "TJ-SU": ["Sughd"], "TL-OE": ["Oecusse"],
  "RU-AL": ["Altai"], "RU-ALT": ["Altay Kray"], "RU-CHU": ["Chukotka"], "RU-CU": ["Chuvashia"], "RU-KC": ["Karachayevo-Cherkesiya"], "RU-KDA": ["Krasnodarskiy"], "RU-KEM": ["Kuzbass"], "RU-KHM": ["Khanty-Mansia"], "RU-KK": ["Khakasiya"], "RU-KYA": ["Krasnoyarskiy"], "RU-MO": ["Mordoviya"],
  "RU-PRI": ["Primorskiy (Maritime)"], "RU-STA": ["Stavropol Kray"], "RU-VOR": ["Voronezj"], "RU-YAN": ["Yamalo-Nenets"], "RU-YAR": ["Jaroslavl"], "RU-ZAB": ["Zabaykalskiy", "Zabaykalskiy (Transbaikal)", "Transbaikal Territory"],
  "UA-05": ["Vinnitsa"], "UA-30": ["Kyiv"], "UA-40": ["Sebastopol City"], "US-DC": ["Washington, D.C."], "VE-A": ["Distrito Federal"], "VE-X": ["Estado La Guaira"], "YE-AM": ["Omran"], "YE-SA": ["Amanat Alasimah"],
};
/** O mesmo, pelo nome: sem código próprio no Natural Earth. */
const NOMES_DE_PARTE = { Bogota: ["Bogota D.C."], Somaliland: ["Woqooyi Galbeed", "Awdal", "Sool"], "Northern Cyprus": ["Keryneia"], "Baykonur lease in Qyzylorda": ["Baikonur"] };

/** Sem moradores ou, em Singapura e nas Turcas e Caicos, com divisões que a base não usa. */
const SEM_MAPA = ["TF", "UM", "SG", "TC"];
/** Sem moradores, só ocupariam um quadro. */
const DESABITADOS = new Set(["Macquarie Island", "Auckland Islands", "Campbell Islands", "Antipodes Islands", "Snares Islands", "Kermadec Islands"]);

/** O automático só tira as partes pequenas. O Alasca é grande e encolheria os outros 48. */
const EM_QUADRO = { US: ["US-AK", "US-HI"] };

function abrir(pasta, [nome, sha]) {
  const zip = join(pasta, `${nome}.zip`);
  const veio = createHash("sha256").update(readFileSync(zip)).digest("hex");
  if (veio !== sha) throw new Error(`${zip} não é o esperado: SHA-256 ${veio}`);
  const tirar = (fim) => execFileSync("unzip", ["-p", zip, nome + fim], { maxBuffer: 1 << 28 });
  const aneis = lerFormas(tirar(".shp"));
  return lerTabela(tirar(".dbf")).map((campos, i) => ({ ...campos, aneis: aneis[i] }));
}

function lerTabela(b) {
  const campos = [];
  for (let i = 32; b[i] !== 13; i += 32) campos.push([b.toString("latin1", i, i + 11).split("\0")[0], b[i + 16]]);
  return Array.from({ length: b.readUInt32LE(4) }, (_, i) => {
    let p = b.readUInt16LE(8) + i * b.readUInt16LE(10) + 1;
    return Object.fromEntries(campos.map(([nome, tamanho]) => [nome, b.toString("utf8", p, (p += tamanho)).replaceAll("\0", "").trim()]));
  });
}

/** Os anéis de cada polígono. Todo anel volta fechado: o primeiro ponto é o último. */
function lerFormas(b) {
  const formas = [];
  for (let p = 100; p < b.length; p += 8 + b.readInt32BE(p + 4) * 2) {
    const partes = b.readInt32LE(p + 44), pontos = b.readInt32LE(p + 48), inicio = p + 52 + partes * 4;
    const ponto = (i) => [b.readDoubleLE(inicio + i * 16), b.readDoubleLE(inicio + i * 16 + 8)];
    formas.push(Array.from({ length: partes }, (_, i) => {
      const fim = i + 1 < partes ? b.readInt32LE(p + 56 + i * 4) : pontos;
      const anel = [];
      for (let j = b.readInt32LE(p + 52 + i * 4); j < fim; j++) anel.push(ponto(j));
      return anel;
    }));
  }
  return formas;
}

const caixa = (aneis) => {
  const c = [Infinity, Infinity, -Infinity, -Infinity];
  for (const anel of aneis) for (const [x, y] of anel) c[0] = Math.min(c[0], x), c[1] = Math.min(c[1], y), c[2] = Math.max(c[2], x), c[3] = Math.max(c[3], y);
  return c;
};
const juntar = (a, b) => [Math.min(a[0], b[0]), Math.min(a[1], b[1]), Math.max(a[2], b[2]), Math.max(a[3], b[3])];
const meio = (anel) => { const [a, b, c, d] = caixa([anel]); return [(a + c) / 2, (b + d) / 2]; };
const area = (anel) => anel.reduce((s, [x, y], i) => { const [u, v] = anel[(i + 1) % anel.length]; return s + (x * v - u * y) / 2; }, 0);

const G = Math.PI / 180;
/** Equal Earth, de mesma área, com o meio em 10,7° L: a Rússia fica inteira. */
function mundial([lon, lat]) {
  const t = Math.asin((Math.sqrt(3) / 2) * Math.sin(lat * G)), t2 = t * t, t6 = t2 ** 3;
  const y = t * (1.340264 - 0.081106 * t2 + t6 * (0.000893 + 0.003796 * t2));
  return [((lon - 10.7) * G * Math.cos(t)) / ((Math.sqrt(3) / 2) * (1.340264 - 3 * 0.081106 * t2 + t6 * (7 * 0.000893 + 9 * 0.003796 * t2))), -y];
}
/** Azimutal de mesma área, com o meio no meio do país: não tem emenda em 180°. */
function local(aneis) {
  const m = [0, 0, 0];
  for (const anel of aneis) {
    const [lon, lat] = meio(anel);
    const peso = Math.abs(area(anel)) * Math.cos(lat * G);
    m[0] += peso * Math.cos(lat * G) * Math.cos(lon * G), m[1] += peso * Math.cos(lat * G) * Math.sin(lon * G), m[2] += peso * Math.sin(lat * G);
  }
  const lon0 = Math.atan2(m[1], m[0]), lat0 = Math.atan2(m[2], Math.hypot(m[0], m[1]));
  return ([lon, lat]) => {
    const l = lon * G - lon0, f = lat * G;
    const k = Math.sqrt(2 / (1 + Math.sin(lat0) * Math.sin(f) + Math.cos(lat0) * Math.cos(f) * Math.cos(l)));
    return [k * Math.cos(f) * Math.sin(l), -k * (Math.cos(lat0) * Math.sin(f) - Math.sin(lat0) * Math.cos(f) * Math.cos(l))];
  };
}

/** Tira as divisas de dentro: a linha que dois anéis do mesmo lugar percorrem em sentidos opostos. */
function fundir(aneis) {
  const saidas = new Map();
  const nome = (p) => p.join();
  const tem = new Map();
  for (const anel of aneis) for (let i = 0; i < anel.length; i++) {
    const a = anel[i], b = anel[(i + 1) % anel.length], volta = `${nome(b)}|${nome(a)}`;
    if (tem.get(volta)) tem.set(volta, tem.get(volta) - 1);
    else tem.set(`${nome(a)}|${nome(b)}`, (tem.get(`${nome(a)}|${nome(b)}`) ?? 0) + 1);
  }
  for (const [linha, vezes] of tem) for (let i = 0; i < vezes; i++) {
    const [a, b] = linha.split("|");
    if (saidas.has(a)) saidas.get(a).push(b); else saidas.set(a, [b]);
  }
  const fundidos = [];
  for (const inicio of saidas.keys()) while (saidas.get(inicio).length) {
    const anel = [];
    for (let p = inicio; ;) {
      anel.push(p.split(",").map(Number));
      p = saidas.get(p).pop();
      if (p === inicio) break;
    }
    fundidos.push(anel);
  }
  return fundidos;
}

/** Douglas-Peucker entre dois pontos que ficam. */
function simplificar(pontos, folga) {
  const fica = new Uint8Array(pontos.length);
  fica[0] = fica[pontos.length - 1] = 1;
  const fila = [[0, pontos.length - 1]];
  while (fila.length) {
    const [i, j] = fila.pop();
    const [ax, ay] = pontos[i], dx = pontos[j][0] - ax, dy = pontos[j][1] - ay, dd = dx * dx + dy * dy;
    let longe = folga * folga, onde = 0;
    for (let k = i + 1; k < j; k++) {
      const px = pontos[k][0] - ax, py = pontos[k][1] - ay, t = dd && Math.max(0, Math.min(1, (px * dx + py * dy) / dd));
      const d = (px - t * dx) ** 2 + (py - t * dy) ** 2;
      if (d > longe) [longe, onde] = [d, k];
    }
    if (onde) fica[onde] = 1, fila.push([i, onde], [onde, j]);
  }
  return pontos.filter((_, i) => fica[i]);
}

/** Simplifica cada divisa uma vez só: os dois vizinhos ficam com a mesma linha, sem fresta entre eles. */
function simplificarJuntos(formas, folga) {
  const nome = (p) => p.join();
  const vizinhos = new Map();
  for (const f of formas) for (const anel of f.aneis) anel.forEach((p, i) => {
    const antes = nome(anel.at(i - 1)), depois = nome(anel[(i + 1) % anel.length]);
    const par = antes < depois ? `${antes}|${depois}` : `${depois}|${antes}`;
    const v = vizinhos.get(nome(p));
    if (v === undefined) vizinhos.set(nome(p), par); else if (v !== par) vizinhos.set(nome(p), null);
  });
  const divisa = (pontos) => {
    const vira = nome(pontos[0]) > nome(pontos.at(-1)) || (nome(pontos[0]) === nome(pontos.at(-1)) && nome(pontos[1]) > nome(pontos.at(-2)));
    const s = simplificar(vira ? pontos.toReversed() : pontos, folga);
    return vira ? s.reverse() : s;
  };
  for (const f of formas) f.aneis = f.aneis.map((anel) => {
    let nos = anel.flatMap((p, i) => (vizinhos.get(nome(p)) === null ? [i] : []));
    if (nos.length < 2) {
      // Sem encontro com outra divisa: começa no menor ponto e corta no mais distante dele.
      const a = nos[0] ?? anel.reduce((m, p, i) => (nome(p) < nome(anel[m]) ? i : m), 0);
      const longe = (p) => (p[0] - anel[a][0]) ** 2 + (p[1] - anel[a][1]) ** 2;
      nos = [a, anel.reduce((m, p, i) => (longe(p) > longe(anel[m]) || (longe(p) === longe(anel[m]) && nome(p) < nome(anel[m])) ? i : m), 0)].sort((x, y) => x - y);
    }
    return nos.flatMap((i, n) => {
      const j = nos[(n + 1) % nos.length];
      return divisa(j > i ? anel.slice(i, j + 1) : [...anel.slice(i), ...anel.slice(0, j + 1)]).slice(0, -1);
    });
  });
}

const caminho = (aneis) => aneis.map((anel) => {
  let d = "", [x, y] = anel[0];
  for (const [u, v] of anel.slice(1)) d += `${u - x < 0 || !d ? "" : " "}${u - x}${v - y < 0 ? "" : " "}${v - y}`, [x, y] = [u, v];
  return `M${anel[0].join(" ")}l${d}z`;
}).join("");

/** Arredonda, funde, simplifica e escreve. menor: a área abaixo da qual uma ilha some, menos a maior de cada lugar. */
function desenhar(formas, folga, menor) {
  for (const f of formas) f.meio = meio(f.aneis.reduce((a, b) => (Math.abs(area(b)) > Math.abs(area(a)) ? b : a)));
  for (const f of formas) f.aneis = fundir(f.aneis.map((anel) => anel.map(([x, y]) => [Math.round(x), Math.round(y)]).filter((p, i, t) => p.join() !== t.at(i - 1).join())).filter((anel) => anel.length > 2));
  simplificarJuntos(formas, folga);
  return formas.map(({ aneis, ...f }) => {
    const ordem = aneis.filter((a) => a.length > 2).sort((a, b) => Math.abs(area(b)) - Math.abs(area(a)));
    const ficam = ordem.filter((a, i) => !i || Math.abs(area(a)) >= menor);
    if (ficam.length && Math.abs(area(ficam[0])) >= 60) return { ...f, d: caminho(ficam) };
    // Pequeno demais para se ver: um losango no lugar dele.
    const [x, y] = f.meio.map(Math.round);
    return { ...f, d: `M${x} ${y - 8}l8 8-8 8-8-8z` };
  });
}

function mundo(paises) {
  const formas = new Map();
  for (const p of paises) {
    const codigo = SEM_CODIGO[p.ADMIN] ?? p.ISO_A2_EH;
    if (codigo === "AQ") continue;
    for (const anel of p.aneis) {
      const dentro = TERRITORIOS.find((t) => t[0] === codigo && ehTerritorio(t, meio(anel)));
      const n = dentro?.[1] ?? (/^[A-Z]{2}$/.test(codigo) ? codigo : p.ADMIN);
      if (!formas.has(n)) formas.set(n, { n, aneis: [] });
      // O que passa de 180° para leste continua do lado direito.
      formas.get(n).aneis.push(anel.slice(1).map(([x, y]) => mundial([meio(anel)[0] < -169.3 ? x + 360 : x, y])));
    }
  }
  const todas = [...formas.values()];
  const [x0, y0, x1, y1] = caixa(todas.flatMap((f) => f.aneis));
  const escala = 4000 / (x1 - x0);
  for (const f of todas) f.aneis = f.aneis.map((anel) => anel.map(([x, y]) => [(x - x0) * escala, (y - y0) * escala]));
  return { largura: 4000, altura: Math.ceil((y1 - y0) * escala), formas: desenhar(todas, 1.6, 6).map(({ n, d }) => ({ n, d })) };
}

const LARGURA = 3200, ALTURA = 1500;
const escalaEm = ([a, b, c, d], l, h) => Math.min(l / (c - a), h / (d - b));

/** As partes que cabem sem encolher o resto. As outras, pequenas e distantes, ficam de fora do quadro. */
function principais(aneis) {
  const total = aneis.reduce((s, a) => s + Math.abs(area(a)), 0);
  const [a, b, c, d] = caixa(aneis), perto = 0.03 * Math.max(c - a, d - b);
  let grupos = [];
  for (const anel of aneis) {
    let g = { caixa: caixa([anel]), aneis: [anel] };
    for (let mudou = true; mudou;) {
      mudou = false;
      grupos = grupos.filter((o) => {
        const junto = o.caixa[0] - g.caixa[2] < perto && g.caixa[0] - o.caixa[2] < perto && o.caixa[1] - g.caixa[3] < perto && g.caixa[1] - o.caixa[3] < perto;
        if (junto) g = { caixa: juntar(o.caixa, g.caixa), aneis: [...o.aneis, ...g.aneis] }, mudou = true;
        return !junto;
      });
    }
    grupos.push(g);
  }
  for (const g of grupos) g.area = g.aneis.reduce((s, x) => s + Math.abs(area(x)), 0);
  grupos.sort((x, y) => y.area - x.area);
  const ficam = grupos.filter((g, i) => !i || g.area > total * 0.06);
  let quadro = ficam.map((g) => g.caixa).reduce(juntar);
  const tamanho = ([a, b, c, d]) => (c - a) * (d - b);
  const minima = escalaEm(quadro, LARGURA, ALTURA) * 0.85, maxima = tamanho(quadro) * 2.5;
  const longe = (g) => Math.max(quadro[0] - g.caixa[2], g.caixa[0] - quadro[2], quadro[1] - g.caixa[3], g.caixa[1] - quadro[3]);
  for (const g of grupos.filter((x) => !ficam.includes(x)).sort((x, y) => longe(x) - longe(y))) {
    const maior = juntar(quadro, g.caixa);
    if (escalaEm(maior, LARGURA, ALTURA) < minima || tamanho(maior) > maxima) continue;
    quadro = maior;
    ficam.push(g);
  }
  return new Set(ficam.flatMap((g) => g.aneis));
}

/** Projeta os lugares juntos e tira as partes distantes. Devolve os que ficaram inteiros de fora. */
function enquadrar(formas) {
  const projetar = local(formas.flatMap((f) => f.aneis));
  const projetadas = formas.map((f) => ({ ...f, aneis: f.aneis.map((a) => a.map(projetar)), aneisGeo: f.aneis }));
  const ficam = principais(projetadas.flatMap((f) => f.aneis));
  const dentro = [], fora = [];
  for (const f of projetadas) {
    const aneis = f.aneis.filter((a) => ficam.has(a));
    if (aneis.length) dentro.push({ ...f, aneis, aneisGeo: undefined }); else fora.push({ ...f, aneis: f.aneisGeo, aneisGeo: undefined });
  }
  return { dentro, fora };
}

function por(formas, l, h, x, y) {
  const c = caixa(formas.flatMap((f) => f.aneis)), escala = escalaEm(c, l, h);
  for (const f of formas) f.aneis = f.aneis.map((a) => a.map(([u, v]) => [x + (u - c[0]) * escala, y + (v - c[1]) * escala]));
  return [(c[2] - c[0]) * escala, (c[3] - c[1]) * escala];
}

function pais(codigo, formas) {
  const fixas = formas.filter((f) => EM_QUADRO[codigo]?.includes(f.iso));
  const { dentro, fora } = enquadrar(formas.filter((f) => !fixas.includes(f)));
  let [largura, altura] = por(dentro, LARGURA, ALTURA, 0, 0);
  const quadros = [], borda = 24, vao = 60;
  // Ao lado de um país alto, embaixo de um largo.
  const alto = largura < altura * 0.9, tamanho = alto ? [altura / 3, altura / 4] : [altura / 2, altura / 3.6];
  let anda = 0;
  // shortcut: um quadro por estado distante, juntar os vizinhos se algum país passar de 4.
  const separadas = [...fixas, ...fora].map((f) => [f]);
  for (const grupo of separadas) {
    const { dentro: parte } = enquadrar(grupo);
    const x = alto ? largura + vao : anda, y = alto ? anda : altura + vao;
    const [l, h] = por(parte, ...tamanho, x + borda, y + borda);
    dentro.push(...parte);
    quadros.push([x, y, l + 2 * borda, h + 2 * borda].map(Math.round));
    anda += (alto ? h : l) + 2 * borda + vao;
  }
  for (const [x, y, l, h] of quadros) largura = Math.max(largura, x + l), altura = Math.max(altura, y + h);
  // Ilhas pequenas demais para o tamanho do quadro: o mapa seria uma folha vazia.
  if (dentro.reduce((s, f) => s + Math.abs(f.aneis.reduce((t, a) => t + area(a), 0)), 0) < largura * altura * 0.02) return null;
  const prontas = desenhar(dentro, 2, 12).map(({ n, a, d }) => ({ n, ...(a.length && { a }), d }));
  return { largura: Math.ceil(largura), altura: Math.ceil(altura), formas: prontas, ...(quadros.length && { quadros }) };
}

function estadosPorPais(estados) {
  const paises = {};
  for (const x of estados) {
    const codigo = ["UA-43", "UA-40"].includes(x.iso_3166_2) ? "UA" : SEM_CODIGO[x.admin] ?? x.iso_a2;
    if (!/^[A-Z]{2}$/.test(codigo) || SEM_MAPA.includes(codigo) || !x.name || DESABITADOS.has(x.name)) continue;
    const aneis = x.aneis.filter((anel) => !TERRITORIOS.some((t) => t[0] === codigo && ehTerritorio(t, meio(anel)))).map((anel) => anel.slice(1));
    if (aneis.length) (paises[codigo] ??= []).push({ ...x, aneis });
  }
  return Object.entries(paises).map(([codigo, xs]) => [codigo, unir(codigo, xs)]).filter(([, formas]) => formas.length > 1).sort(([a], [b]) => (a < b ? -1 : 1));
}

/** Junta os pedaços do mesmo lugar e dá a cada um o nome e os outros nomes, sem nenhum que sirva a dois. */
function unir(codigo, xs) {
  const lugares = [];
  for (const x of xs) {
    const grupo = GRUPOS[codigo]?.(x);
    const igual = lugares.find((l) => (grupo ? l.grupo?.[0] === grupo[0] : !l.grupo && l.x.name_en === x.name_en && (l.x.name === x.name || (l.iso === x.iso_3166_2 && chave(l.x.name).slice(0, 4) === chave(x.name).slice(0, 4)))));
    if (igual) igual.aneis.push(...x.aneis);
    else lugares.push({ x, grupo, iso: x.iso_3166_2, aneis: x.aneis });
  }
  const repete = (l) => lugares.some((o) => o !== l && [o.x.name, o.x.name_en].some((n) => chave(n) === chave(l.x.name_en)));
  // A base escreve quase tudo em inglês, menos o Brasil.
  for (const l of lugares) l.n = l.grupo?.[0] ?? NOME[l.iso] ?? (codigo === "BR" || !l.x.name_en || repete(l) ? l.x.name : l.x.name_en);
  const donos = new Map(lugares.map((l) => [chave(l.n), l]));
  const marcar = (nomesDe) => {
    const novos = new Map();
    for (const l of lugares) for (const c of new Set(nomesDe(l).map(chave))) if (c && !donos.has(c)) novos.set(c, novos.has(c) ? null : l);
    for (const [c, l] of novos) donos.set(c, l);
  };
  marcar((l) => [...(l.grupo ?? []), ...(OUTROS_NOMES[l.iso] ?? []), ...(NOMES_DE_PARTE[l.x.name] ?? [])]);
  marcar((l) => (l.grupo ? [] : ["name", "name_en", "name_alt", "name_local", "gn_name", "woe_name", "gns_name", "name_pt", "name_es", "name_fr", "name_de"].flatMap((c) => l.x[c].split("|"))));
  return lugares.map((l) => ({ n: l.n, a: [...donos].filter(([c, dono]) => dono === l && c !== chave(l.n)).map(([c]) => c), iso: l.iso, aneis: l.aneis }));
}

const [origem, destino] = process.argv.slice(2);
if (!destino) throw new Error("uso: node ferramentas/gerar-mapa.mjs PASTA_COM_OS_ZIP PASTA_DO_RESULTADO");
mkdirSync(destino, { recursive: true });
let soma = 0;
const gravar = (nome, desenho) => {
  const texto = JSON.stringify(desenho) + "\n", bytes = Buffer.byteLength(texto);
  if (bytes > TETO_ARQUIVO) throw new Error(`${nome}.json ficou com ${bytes} bytes, mais que ${TETO_ARQUIVO}`);
  soma += bytes;
  writeFileSync(join(destino, `${nome}.json`), texto);
};
const paises = estadosPorPais(abrir(origem, ESTADOS)).map(([codigo, formas]) => [codigo, pais(codigo, formas)]).filter(([, desenho]) => desenho);
for (const [codigo, desenho] of paises) gravar(codigo, desenho);
gravar("mundo", { ...mundo(abrir(origem, PAISES)), paises: paises.map(([codigo]) => codigo) });
if (soma > TETO_TOTAL) throw new Error(`os mapas somam ${soma} bytes, mais que ${TETO_TOTAL}`);
console.log(`${paises.length + 1} mapas, ${soma} bytes`);
