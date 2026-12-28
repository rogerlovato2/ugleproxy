import { type FormEvent, type ReactNode, useId, useRef, useState } from "react";
import { type Certificado, type Causa, ErroApi, LIMITE_TOKEN, pedir, type Token } from "../api";
import { contar, dataLonga, frase } from "../formato";
import { useEnvio, useNaTela } from "../ganchos";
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
    <Janela titulo="Adicionar certificado" fechar={props.fechar}>
      <p className="abertura">Um site novo não precisa disto: o certificado dele sai sozinho.</p>
      <div className="caminhos">
        <button type="button" onClick={() => setCaminho("pedir")}><b>Pedir um novo</b><span>O painel pede de graça à Let's Encrypt e renova sozinho. O domínio precisa estar na Cloudflare.</span></button>
        <button type="button" onClick={() => setCaminho("enviar")}><b>Enviar o meu</b><span>Você já tem o certificado e a chave dele. O painel não renova este: você envia o próximo antes do fim.</span></button>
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
      <Janela key="guardado" titulo="Esse certificado já existe" fechar={() => feito(0)}>
        <Aviso tipo="ok">O certificado de <b><bdi>{nome}</bdi></b> já valia por causa de um site e não foi preciso emitir outro. Agora ele fica guardado, mesmo que o site saia.</Aviso>
        <div className="rodape"><Fechar>Fechar</Fechar></div>
      </Janela>
    );
  }
  if (conectando) {
    return (
      <Janela key="token" titulo="Conecte a conta da Cloudflare" fechar={fechar}>
        <p className="abertura">O ugleproxy usa esse acesso para emitir e renovar o certificado de <b><bdi>{nome}</bdi></b>. Você só faz isso uma vez por domínio.</p>
        <FormToken botao="Conectar" esperando="Conferindo o token" voltar={<button type="button" className="botao" onClick={() => setConectando(false)}>Voltar</button>}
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
    <Janela key="pedir" titulo="Pedir um certificado" fechar={fechar}>
      <p className="abertura">Sai de graça pela Let's Encrypt e renova sozinho, mesmo sem um site.</p>
      <form ref={form} noValidate onSubmit={(e: FormEvent) => {
        e.preventDefault();
        if (ocupado) return;
        if (nome) return void mandar();
        setRuim("Digite o domínio.");
        campoDe(form.current!, "endereco").focus();
      }}>
        <Campo rotulo="Domínio" name="endereco" inputMode="url" autoComplete="off" placeholder="exemplo.com.br" dica="Pode ser um subdomínio, como app.exemplo.com.br." readOnly={ocupado} value={endereco} erro={ruim}
          onChange={(e) => { setEndereco(e.target.value); setRuim(""); setConectado(""); }} />
        <fieldset disabled={ocupado}>
          <legend>Certificado</legend>
          <Opcao nome="alcance" marcada={alcance === "so_este"} escolher={() => setAlcance("so_este")} titulo="Só este endereço" texto={nome || "O domínio que você digitar."} />
          <Opcao nome="alcance" marcada={alcance === "todos"} escolher={() => setAlcance("todos")} titulo="Todos os subdomínios" texto={cobertura(["", nome || "exemplo.com.br"])} />
        </fieldset>
        <Termos ao="Ao pedir" />
        <div role="status">{conectado && <Aviso tipo="ok">Conta da Cloudflare conectada para <b><bdi>{conectado}</bdi></b>.</Aviso>}</div>
        <Fim erro={erro?.mais.campo ? null : erro}><Fechar /><button className="botao forte" aria-disabled={ocupado}>{ocupado ? "Pedindo" : "Pedir certificado"}</button></Fim>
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
      ...(!certificado.trim() && { certificado: "Escolha o arquivo ou cole o certificado." }),
      ...(!chave.current.trim() && { chave: "Escolha o arquivo ou cole a chave." }),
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
      <Janela key="conferir" titulo={trocar ? "Trocar por este certificado?" : "Salvar este certificado?"} fechar={fechar} presa={ocupado} perda="O certificado ainda não foi salvo.">
        <dl className="achado">
          <div><dt>{visto.nomes.length > 1 ? "Endereços" : "Endereço"}</dt><dd>{visto.nomes.map((n) => <bdi key={n}>{n}</bdi>)}</dd></div>
          <div><dt>Quem emitiu</dt><dd><bdi>{visto.emissor}</bdi></dd></div>
          <div><dt>Vale até</dt><dd>{dataLonga(visto.fim)}</dd></div>
        </dl>
        {visto.aviso && <Aviso tipo="alerta"><TextoCausa causa={visto.aviso} /></Aviso>}
        <p className="dica"><b>O painel não renova este certificado.</b> {Date.parse(visto.avisa_em) > Date.now() ? `Ele avisa em ${dataLonga(visto.avisa_em)}, para você enviar o próximo.` : `Ele já está perto do fim: envie o próximo até ${dataLonga(visto.fim)}.`}</p>
        <Fim>
          <button type="button" className="botao" aria-disabled={ocupado} onClick={() => !ocupado && voltar()}>Voltar</button>
          <button type="button" className="botao forte" aria-disabled={ocupado} onClick={salvar}>{ocupado ? "Salvando" : (trocar ? "Trocar" : "Salvar") + (visto.aviso ? " mesmo assim" : "")}</button>
        </Fim>
      </Janela>
    );
  }
  const limpar = (nome: keyof Ruins) => setRuins((r) => ({ ...r, [nome]: undefined }));
  const grande = (nome: keyof Ruins) => setRuins((r) => ({ ...r, [nome]: "Esse arquivo é grande demais para ser um certificado ou uma chave. Confira se escolheu o certo." }));
  return (
    <Janela key="enviar" titulo={trocar ? <>Enviar um novo para <bdi>{trocar.nomes[0]}</bdi></> : "Enviar um certificado"} fechar={fechar}>
      <p className="abertura">{!trocar?.sites.length ? "Escolha os arquivos ou cole o texto deles, no formato PEM."
        : trocar.sites.length === 1 ? "Ele passa a valer no site que usa o atual, sem tirar o site do ar."
        : `Ele passa a valer nos ${contar(trocar.sites.length, "site", "sites")} que usam o atual, sem tirar nenhum do ar.`}</p>
      <form ref={form} onSubmit={conferir} noValidate>
        <CampoPem rotulo="Certificado" name="certificado" valor={certificado} mudar={(v) => { setCertificado(v); limpar("certificado"); }} grande={() => grande("certificado")} erro={ruins.certificado} ocupado={ocupado}
          dica="Com os intermediários, se vieram separados. Costuma se chamar fullchain.pem ou .crt." />
        <CampoPem rotulo="Chave privada" name="chave" mudar={() => limpar("chave")} grande={() => grande("chave")} erro={ruins.chave} ocupado={ocupado}
          dica={<>{voltou && <b>Por segurança, coloque a chave de novo. </b>}Sem senha. Costuma se chamar privkey.pem ou .key. Fica criptografada neste servidor e nunca mais aparece na tela.</>} />
        <Fim erro={erro?.mais.campo ? null : erro}><Fechar /><button className="botao forte" aria-disabled={ocupado}>{ocupado ? "Conferindo" : "Conferir"}</button></Fim>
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
        <button type="button" className="botao pequeno" aria-disabled={ocupado} onClick={() => !ocupado && arquivo.current!.click()}>Escolher arquivo<span className="so-leitor"> de {rotulo.toLowerCase()}</span></button>
        <input ref={arquivo} type="file" hidden onChange={ler} />
      </div>
      <textarea id={id} ref={texto} name={name} rows={4} value={valor} onChange={(e) => mudar(e.target.value)} readOnly={ocupado} aria-invalid={erro ? true : undefined} aria-describedby={`${id}-dica ${id}-erro`}
        placeholder="-----BEGIN" {...SEM_COFRE} autoComplete="off" spellCheck={false} autoCapitalize="none" autoCorrect="off" />
      <div className="erro-campo" id={`${id}-erro`} role="alert">{erro}</div>
      <div className="dica" id={`${id}-dica`}>{dica}</div>
    </div>
  );
}
