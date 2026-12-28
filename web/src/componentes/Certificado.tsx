import { type FormEvent, type ReactNode, useId, useRef, useState } from "react";
import { type Certificado, type Causa, ErroApi, LIMITE_TOKEN, pedir, type Token } from "../api";
import { contar, dataLonga, frase } from "../formato";
import { useEnvio, useNaTela } from "../ganchos";
import { doServidor, t } from "../i18n";
import { cobertura, Opcao, Termos } from "./AdicionarSite";
import { Aviso, Campo, campoDe, TextoCausa } from "./basicos";
import { Fechar, Fim, Janela } from "./Janela";
import { FormToken, resumir, SEM_COFRE } from "./Token";

export type Caminho = "" | "pedir" | "enviar";
type Props = { fechar: () => void; /** id é o certificado para mostrar em seguida. Com 0, nenhum. */ feito: (id: number) => void };

const textoDe = ({ causa }: ErroApi) => `${frase(causa.erro)} ${frase(causa.acao)}`;

export function AdicionarCertificado({ comeco, conectou, ...props }: Props & { comeco: Caminho; /** Uma conta nova foi guardada no caminho. */ conectou: () => void }) {
  const [caminho, setCaminho] = useState(comeco);
  if (caminho === "pedir") return <PedirCertificado {...props} conectou={conectou} />;
  if (caminho === "enviar") return <EnviarCertificado {...props} />;
  return (
    <Janela titulo={t("Adicionar certificado")} fechar={props.fechar}>
      <p className="abertura">{t("Um site novo não precisa disto: o certificado dele sai sozinho.")}</p>
      <div className="caminhos">
        <button type="button" onClick={() => setCaminho("pedir")}><b>{t("Pedir um novo")}</b><span>{t("O painel pede de graça à Let's Encrypt e renova sozinho. O domínio precisa estar na Cloudflare.")}</span></button>
        <button type="button" onClick={() => setCaminho("enviar")}><b>{t("Enviar o meu")}</b><span>{t("Você já tem o certificado e a chave dele. O painel não renova este: você envia o próximo antes do fim.")}</span></button>
      </div>
      <Fim><Fechar /></Fim>
    </Janela>
  );
}

function PedirCertificado({ fechar, feito, conectou }: Props & { conectou: () => void }) {
  const [endereco, setEndereco] = useState("");
  const [alcance, setAlcance] = useState<"so_este" | "todos">("so_este");
  const [ruim, setRuim] = useState("");
  const [conectando, setConectando] = useState(false);
  const [conectado, setConectado] = useState("");
  const [guardado, setGuardado] = useState(false);
  const { ocupado, erro, enviar } = useEnvio();
  const naTela = useNaTela();
  const form = useRef<HTMLFormElement>(null);
  const nome = endereco.trim();

  const mandar = () => enviar(async () => {
    setRuim("");
    try {
      return await pedir<{ id: number; guardado: boolean }>("POST", "/api/certificados", { endereco: nome, certificado: alcance }, LIMITE_TOKEN);
    } catch (e) {
      const falha = e as ErroApi;
      if (falha.mais.campo === "token") return null;
      if (falha.mais.campo === "endereco") {
        setRuim(textoDe(falha));
        campoDe(form.current!, "endereco").focus();
      }
      throw e;
    }
  }, (r) => (!r ? setConectando(true) : r.guardado ? setGuardado(true) : feito(r.id)));

  if (guardado) {
    return (
      <Janela key="guardado" titulo={t("Esse certificado já existe")} fechar={() => feito(0)}>
        <Aviso tipo="ok">{t("O certificado de")} <b><bdi>{nome}</bdi></b> {t("já valia por causa de um site e não foi preciso emitir outro. Agora ele fica guardado, mesmo que o site saia.")}</Aviso>
        <div className="rodape"><Fechar>{t("Fechar")}</Fechar></div>
      </Janela>
    );
  }
  if (conectando) {
    return (
      <Janela key="token" titulo={t("Conecte a conta da Cloudflare")} fechar={fechar}>
        <p className="abertura">{t("O ugleproxy usa esse acesso para emitir e renovar o certificado de")} <b><bdi>{nome}</bdi></b>{t(". Você só faz isso uma vez por domínio.")}</p>
        <FormToken botao={t("Conectar")} esperando={t("Conferindo o token")} voltar={<button type="button" className="botao" onClick={() => setConectando(false)}>{t("Voltar")}</button>}
          enviar={async (token) => {
            const { zonas } = await pedir<Token>("POST", "/api/tokens", { token, endereco: nome }, LIMITE_TOKEN);
            conectou();
            if (!naTela.current) return;
            setConectado(resumir(zonas));
            setConectando(false);
            void mandar();
          }} />
      </Janela>
    );
  }
  return (
    <Janela key="pedir" titulo={t("Pedir um certificado")} fechar={fechar}>
      <p className="abertura">{t("Sai de graça pela Let's Encrypt e renova sozinho, mesmo sem um site.")}</p>
      <form ref={form} noValidate onSubmit={(e: FormEvent) => {
        e.preventDefault();
        if (ocupado) return;
        if (nome) return void mandar();
        setRuim(t("Digite o domínio."));
        campoDe(form.current!, "endereco").focus();
      }}>
        <Campo rotulo={t("Domínio")} name="endereco" inputMode="url" autoComplete="off" placeholder={t("exemplo.com.br")} dica={t("Pode ser um subdomínio, como app.exemplo.com.br.")} readOnly={ocupado} value={endereco} erro={ruim}
          onChange={(e) => { setEndereco(e.target.value); setRuim(""); setConectado(""); }} />
        <fieldset disabled={ocupado}>
          <legend>{t("Certificado")}</legend>
          <Opcao nome="alcance" marcada={alcance === "so_este"} escolher={() => setAlcance("so_este")} titulo={t("Só este endereço")} texto={nome || t("O domínio que você digitar.")} />
          <Opcao nome="alcance" marcada={alcance === "todos"} escolher={() => setAlcance("todos")} titulo={t("Todos os subdomínios")} texto={cobertura(["", nome || t("exemplo.com.br")])} />
        </fieldset>
        <Termos ao={t("Ao pedir")} />
        <div role="status">{conectado && <Aviso tipo="ok">{t("Conta da Cloudflare conectada para")} <b><bdi>{conectado}</bdi></b>.</Aviso>}</div>
        <Fim erro={erro?.mais.campo ? null : erro}><Fechar /><button className="botao forte" aria-disabled={ocupado}>{ocupado ? t("Pedindo") : t("Pedir certificado")}</button></Fim>
      </form>
    </Janela>
  );
}

type Visto = { nomes: string[]; emissor: string; inicio: string; fim: string; avisa_em: string; aviso: Causa | null };
type Ruins = { certificado?: string; chave?: string };
const MAIOR = 64 << 10;

/** Confere primeiro e só salva depois que a pessoa vê o que foi achado. Com trocar, entra no lugar dele. */
export function EnviarCertificado({ trocar, fechar, feito }: Props & { trocar?: Certificado }) {
  const [certificado, setCertificado] = useState("");
  const [visto, setVisto] = useState<Visto | null>(null);
  const [voltou, setVoltou] = useState(false);
  const [ruins, setRuins] = useState<Ruins>({});
  const { ocupado, erro, enviar } = useEnvio();
  const form = useRef<HTMLFormElement>(null);
  // Fora do estado do React. Sai daqui no pedido que salva, dê certo ou não.
  const chave = useRef("");

  const mandar = (salvar: boolean) => {
    const corpo = { certificado, chave: chave.current, trocar: trocar?.id ?? 0, salvar, confirmar: salvar && !!visto?.aviso };
    return pedir<Visto & { id: number }>("POST", "/api/certificados/enviado", corpo, LIMITE_TOKEN).catch((e: ErroApi) => {
      const { campo } = e.mais;
      if (campo === "certificado" || campo === "chave") {
        setRuins({ [campo]: textoDe(e) });
        if (form.current) campoDe(form.current, campo).focus();
      }
      throw e;
    });
  };
  const conferir = (e: FormEvent) => {
    e.preventDefault();
    if (ocupado) return;
    chave.current = campoDe(form.current!, "chave").value;
    const faltam: Ruins = {
      ...(!certificado.trim() && { certificado: t("Escolha o arquivo ou cole o certificado.") }),
      ...(!chave.current.trim() && { chave: t("Escolha o arquivo ou cole a chave.") }),
    };
    setRuins(faltam);
    const falta = Object.keys(faltam)[0];
    if (falta) return campoDe(form.current!, falta).focus();
    void enviar(() => mandar(false), setVisto);
  };
  const voltar = () => {
    chave.current = "";
    setVoltou(true);
    setVisto(null);
  };
  const salvar = () => enviar(async () => {
    try {
      return await mandar(true);
    } catch (e) {
      voltar();
      throw e;
    } finally {
      chave.current = "";
    }
  }, (r) => feito(r.id));

  if (visto) {
    return (
      <Janela key="conferir" titulo={trocar ? t("Trocar por este certificado?") : t("Salvar este certificado?")} fechar={fechar} presa={ocupado} perda={t("O certificado ainda não foi salvo.")}>
        <dl className="achado">
          <div><dt>{visto.nomes.length > 1 ? t("Endereços") : t("Endereço")}</dt><dd>{visto.nomes.map((n) => <bdi key={n}>{n}</bdi>)}</dd></div>
          <div><dt>{t("Quem emitiu")}</dt><dd><bdi>{doServidor(visto.emissor)}</bdi></dd></div>
          <div><dt>{t("Vale até")}</dt><dd>{dataLonga(visto.fim)}</dd></div>
        </dl>
        {visto.aviso && <Aviso tipo="alerta"><TextoCausa causa={visto.aviso} /></Aviso>}
        <p className="dica"><b>{t("O painel não renova este certificado.")}</b> {Date.parse(visto.avisa_em) > Date.now() ? t("Ele avisa em %s, para você enviar o próximo.", dataLonga(visto.avisa_em)) : t("Ele já está perto do fim: envie o próximo até %s.", dataLonga(visto.fim))}</p>
        <Fim>
          <button type="button" className="botao" aria-disabled={ocupado} onClick={() => !ocupado && voltar()}>{t("Voltar")}</button>
          <button type="button" className="botao forte" aria-disabled={ocupado} onClick={salvar}>{ocupado ? t("Salvando") : trocar ? (visto.aviso ? t("Trocar mesmo assim") : t("Trocar")) : visto.aviso ? t("Salvar mesmo assim") : t("Salvar")}</button>
        </Fim>
      </Janela>
    );
  }
  const limpar = (nome: keyof Ruins) => setRuins((r) => ({ ...r, [nome]: undefined }));
  const grande = (nome: keyof Ruins) => setRuins((r) => ({ ...r, [nome]: t("Esse arquivo é grande demais para ser um certificado ou uma chave. Confira se escolheu o certo.") }));
  return (
    <Janela key="enviar" titulo={trocar ? <>{t("Enviar um novo para")} <bdi>{trocar.nomes[0]}</bdi></> : t("Enviar um certificado")} fechar={fechar}>
      <p className="abertura">{!trocar?.sites.length ? t("Escolha os arquivos ou cole o texto deles, no formato PEM.")
        : trocar.sites.length === 1 ? t("Ele passa a valer no site que usa o atual, sem tirar o site do ar.")
        : t("Ele passa a valer nos %s que usam o atual, sem tirar nenhum do ar.", contar(trocar.sites.length, t("site"), t("sites")))}</p>
      <form ref={form} onSubmit={conferir} noValidate>
        <CampoPem rotulo={t("Certificado")} name="certificado" valor={certificado} mudar={(v) => { setCertificado(v); limpar("certificado"); }} grande={() => grande("certificado")} erro={ruins.certificado} ocupado={ocupado}
          dica={t("Com os intermediários, se vieram separados. Costuma se chamar fullchain.pem ou .crt.")} />
        <CampoPem rotulo={t("Chave privada")} name="chave" mudar={() => limpar("chave")} grande={() => grande("chave")} erro={ruins.chave} ocupado={ocupado}
          dica={<>{voltou && <b>{t("Por segurança, coloque a chave de novo.")} </b>}{t("Sem senha. Costuma se chamar privkey.pem ou .key. Fica criptografada neste servidor e nunca mais aparece na tela.")}</>} />
        <Fim erro={erro?.mais.campo ? null : erro}><Fechar /><button className="botao forte" aria-disabled={ocupado}>{ocupado ? t("Conferindo") : t("Conferir")}</button></Fim>
      </form>
    </Janela>
  );
}

/** Texto PEM colado ou lido de um arquivo. Sem valor, o texto fica só no campo, fora do estado do React. */
function CampoPem({ rotulo, name, valor, mudar, grande, erro, dica, ocupado }: { rotulo: string; name: string; valor?: string; mudar: (v: string) => void; grande: () => void; erro?: string; dica: ReactNode; ocupado: boolean }) {
  const id = useId();
  const texto = useRef<HTMLTextAreaElement>(null);
  const arquivo = useRef<HTMLInputElement>(null);
  const ler = async () => {
    const escolhido = arquivo.current!.files?.[0];
    if (!escolhido) return;
    const lido = escolhido.size > MAIOR ? null : await escolhido.text().catch(() => null);
    // O mesmo arquivo, corrigido, pode ser escolhido de novo.
    if (arquivo.current) arquivo.current.value = "";
    if (lido === null) return grande();
    if (!texto.current) return;
    if (valor === undefined) texto.current.value = lido;
    mudar(lido);
  };
  return (
    <div className="campo">
      <div className="topo-pem">
        <label htmlFor={id}>{rotulo}</label>
        <button type="button" className="botao pequeno" aria-disabled={ocupado} onClick={() => !ocupado && arquivo.current!.click()}>{t("Escolher arquivo")}<span className="so-leitor"> {t("de %s", rotulo.toLowerCase())}</span></button>
        <input ref={arquivo} type="file" hidden onChange={ler} />
      </div>
      <textarea id={id} ref={texto} name={name} rows={4} value={valor} onChange={(e) => mudar(e.target.value)} readOnly={ocupado} aria-invalid={erro ? true : undefined} aria-describedby={`${id}-dica ${id}-erro`}
        placeholder="-----BEGIN" {...SEM_COFRE} autoComplete="off" spellCheck={false} autoCapitalize="none" autoCorrect="off" />
      <div className="erro-campo" id={`${id}-erro`} role="alert">{erro}</div>
      <div className="dica" id={`${id}-dica`}>{dica}</div>
    </div>
  );
}
