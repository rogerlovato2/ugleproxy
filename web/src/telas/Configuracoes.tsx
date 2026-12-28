import { type FormEvent, type ReactNode, useEffect, useId, useRef, useState } from "react";
import { baixarCopia, type Celular, type Conta, ErroApi, pedir, type Redes as Lista, type SituacaoCopia, type Trancado } from "../api";
import { Aviso, AvisoErro, Campo, campoDe, Copiar, TextoCausa, Titulo } from "../componentes/basicos";
import { CodigosDeRecuperacao, LerQr } from "../componentes/Celular";
import { Confirmar, Fechar, Fim, Janela } from "../componentes/Janela";
import { Redes } from "../componentes/Redes";
import { contar, faltaNaSenha, quando, tamanho } from "../formato";
import { useConsulta, useEnvio } from "../ganchos";
import { t } from "../i18n";

type Aberta = "nome" | "senha" | "celular" | "copia" | "redes" | "zerar";
type Props = { conta: Conta; mudouConta: () => void; trancou: (lista: Trancado) => void };

export function Configuracoes({ conta, mudouConta, trancou }: Props) {
  const [aberta, setAberta] = useState<Aberta | null>(null);
  const [aviso, setAviso] = useState("");
  const abrir = (qual: Aberta) => () => {
    setAviso("");
    setAberta(qual);
  };
  const fechar = () => setAberta(null);
  const avisar = (texto: string) => {
    fechar();
    setAviso(texto);
  };
  const pronto = (texto: string) => {
    avisar(texto);
    mudouConta();
  };
  const admin = conta.papel === "administrador";
  const poucos = conta.recuperacao <= 2;
  return (
    <>
      <div className="topo-tela"><div><Titulo aba={t("Configurações")}>{t("Configurações")}</Titulo><p className="fraco">{admin ? t("Do sistema e do seu acesso.") : t("Do seu acesso.")}</p></div></div>
      <div role="status">{aviso && <Aviso tipo="ok">{aviso}</Aviso>}</div>
      {admin && (
        <Bloco titulo={t("Sistema")}>
          <QuemAbre aberta={aberta === "redes"} abrir={abrir("redes")} fechar={fechar} avisar={avisar} trancou={trancou} />
          <LinhaCopia copiar={abrir("copia")} />
          <li className="linha larga">
            <b>{t("Dados de hits")}</b>
            <div className="fraco">{t("Lista de hits, totais, países, estados e visitantes do mapa")}</div>
            <button type="button" className="botao" aria-label={t("Zerar os dados de hits")} onClick={abrir("zerar")}>{t("Zerar")}</button>
          </li>
        </Bloco>
      )}
      <Bloco titulo={t("Seu acesso")}>
        <li className="linha">
          <b>{t("Nome e usuário")}</b>
          <div className="fraco"><bdi>{conta.nome}</bdi></div>
          <div className="fraco"><bdi>{conta.usuario}</bdi></div>
          <button type="button" className="botao" aria-label={t("Editar nome e usuário")} onClick={abrir("nome")}>{t("Editar")}</button>
        </li>
        <li className="linha larga">
          <b>{t("Sua senha")}</b>
          <div className="fraco">{t("Trocar encerra o seu acesso nos outros aparelhos")}</div>
          <button type="button" className="botao" aria-label={t("Trocar senha")} onClick={abrir("senha")}>{t("Trocar")}</button>
        </li>
        <li className="linha">
          <b>{t("Código no celular ao entrar")}</b>
          <div className="fraco">{t("Pede um código além da senha")}</div>
          <div>
            <span className={`marca ${conta.celular ? "" : "alerta"}`}>{conta.celular ? t("Ligado") : t("Desligado")}</span>
            {conta.celular && <small className={poucos ? "pouco" : ""}>{conta.recuperacao === 1 ? t("resta 1 código de recuperação") : conta.recuperacao ? t("restam %s códigos de recuperação", conta.recuperacao) : t("sem códigos de recuperação: gere novos")}</small>}
          </div>
          <button type="button" className={`botao ${conta.celular ? "" : "forte"}`} aria-label={conta.celular ? t("Mudar código no celular") : t("Ligar código no celular")} onClick={abrir("celular")}>{conta.celular ? t("Mudar") : t("Ligar")}</button>
        </li>
      </Bloco>
      <p className="dica credito">{t("Localização dos hits:")} <a href="https://db-ip.com" target="_blank" rel="noreferrer">IP Geolocation by DB-IP<span className="so-leitor"> {t("(abre em outra aba)")}</span></a></p>
      {aberta === "nome" && <NomeUsuario conta={conta} fechar={fechar} pronto={() => pronto(t("Nome e usuário salvos."))} />}
      {aberta === "senha" && <TrocarSenha fechar={fechar} pronto={() => pronto(t("Senha trocada. Os outros aparelhos saíram do painel."))} />}
      {aberta === "celular" && <CodigoNoCelular conta={conta} fechar={fechar} mudouConta={mudouConta} pronto={pronto} />}
      {aberta === "copia" && <CopiarAgora fechar={fechar} />}
      {aberta === "zerar" && (
        <Confirmar titulo={t("Zerar os dados de hits?")} botao={t("Zerar agora")} esperando={t("Zerando")} perigo fechar={fechar} fazer={() => pedir("DELETE", "/api/visitas")} depois={() => avisar(t("Dados de hits zerados. Os próximos hits já contam."))}>
          {t("Apaga a lista de hits, os números do Painel e de Tráfego, a contagem diária por estado e os visitantes do mapa, de todos os sites. Não dá para desfazer. Sites, certificados, usuários e registro de mudanças continuam. As cópias de segurança já feitas ainda guardam os dados antigos até vencerem.")}
        </Confirmar>
      )}
    </>
  );
}

function Bloco({ titulo, children }: { titulo: string; children: ReactNode }) {
  const id = useId();
  return (
    <section className="painel bloco" aria-labelledby={id}>
      <div className="topo-painel"><h2 id={id}>{titulo}</h2></div>
      <ul className="linhas">{children}</ul>
    </section>
  );
}

const nomes = (lista: Lista) => lista.redes.map((r) => r.rede).join(", ");

function QuemAbre({ aberta, abrir, fechar, avisar, trancou }: { aberta: boolean; abrir: () => void; fechar: () => void; avisar: (texto: string) => void; trancou: (lista: Trancado) => void }) {
  const { dados, erro, recarregar } = useConsulta<Lista>("/api/redes", 60_000);
  const salvou = (nova: Trancado) => {
    if (nova.fora) return trancou(nova);
    avisar(nova.redes.length ? t("Só estas redes abrem o painel: %s.", nomes(nova)) : t("A lista está vazia: qualquer rede privada abre o painel."));
    recarregar();
  };
  return (
    <li className="linha">
      <b>{t("Quem pode abrir o painel")}</b>
      <div className="fraco">{t("Só do painel. Os sites não mudam")}</div>
      <div className="fraco">{dados ? dados.redes.length ? t("Só %s", contar(dados.redes.length, t("rede"), t("redes"))) : t("Qualquer rede privada") : erro && t("Não deu para ver a lista")}</div>
      {dados && <button type="button" className="botao" aria-label={t("Mudar quem pode abrir o painel")} onClick={abrir}>{t("Mudar")}</button>}
      {!dados && erro && <div className="causas"><AvisoErro erro={erro} /></div>}
      {aberta && dados && <Redes atual={dados} fechar={fechar} salvou={salvou} mudaram={recarregar} />}
    </li>
  );
}

/** Fim da linha para quem salvou uma lista sem o próprio endereço: aqui nada mais do painel responde. */
export function SemAcesso({ lista, voltou }: { lista: Trancado; voltou: () => void }) {
  const { ocupado, erro, enviar } = useEnvio();
  return (
    <div className="assistente">
      {lista.semResposta ? (
        <>
          <Titulo aba={t("Sem acesso")}>{t("O painel parou de responder")}</Titulo>
          <p className="abertura">{t("A lista nova provavelmente foi salva e tirou o acesso do seu endereço,")} <b>{lista.seu_ip}</b>{t(", mas a confirmação não chegou.")}</p>
          <p>{t("Entre no servidor e veja primeiro como a lista ficou:")}</p>
          <dl className="comando"><Copiar nome={t("Ver a lista")} valor={lista.comando.replace(/ adicionar .*/, "")} /></dl>
          <p>{t("Se ela não estiver vazia e faltar o seu endereço, rode o comando abaixo. Com ela vazia, não rode: só o seu endereço passaria a abrir o painel.")}</p>
        </>
      ) : (
        <>
          <Titulo aba={t("Sem acesso")}>{t("Este aparelho não abre mais o painel")}</Titulo>
          <p className="abertura">{t("A lista nova foi salva e não inclui o seu endereço,")} <b>{lista.seu_ip}</b>. {t("Os sites publicados continuam no ar.")}</p>
          <p>{t("Abra o painel de um endereço da lista ou entre no servidor e rode:")}</p>
        </>
      )}
      <dl className="comando"><Copiar nome={t("Incluir o seu endereço")} valor={lista.comando} /></dl>
      <div role="alert">{erro && <Aviso tipo="alerta"><strong>{t("O painel ainda não abre neste aparelho.")}</strong> {t("Depois do comando, espere 5 segundos e tente de novo.")}</Aviso>}</div>
      <div className="rodape"><button type="button" className="botao forte" aria-disabled={ocupado} onClick={() => enviar(() => pedir("GET", "/api/inicio", undefined, 5000), voltou)}>{ocupado ? t("Tentando") : t("Tentar abrir")}</button></div>
    </div>
  );
}

function LinhaCopia({ copiar }: { copiar: () => void }) {
  const { dados, erro } = useConsulta<SituacaoCopia>("/api/copia", 60_000);
  return (
    <li className="linha">
      <b>{t("Cópia de segurança")}</b>
      <div className="fraco">{t("Sites, usuários e certificados")}</div>
      <div className="fraco">
        {dados && (dados.ultima ? <>{t("Última %s", quando(dados.ultima))}<small>{contar(dados.guardadas, t("cópia diária"), t("cópias diárias"))}, {tamanho(dados.bytes)}</small></> : <>{t("Nenhuma cópia diária ainda")}<small>{t("ela é feita às 3h")}</small></>)}
        {!dados && erro && t("Não deu para ver a última")}
      </div>
      <button type="button" className="botao" onClick={copiar}>{t("Copiar agora")}</button>
      {dados?.falha && <div className="causas"><Aviso tipo="alerta"><TextoCausa titulo={t("A cópia diária falhou %s.", quando(dados.falha.quando))} causa={dados.falha.causa} /></Aviso></div>}
    </li>
  );
}

function NomeUsuario({ conta, fechar, pronto }: { conta: Conta; fechar: () => void; pronto: () => void }) {
  const [erros, setErros] = useState<{ nome?: string; usuario?: string }>({});
  const { ocupado, erro, enviar } = useEnvio();
  const salvar = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const [nome, usuario] = [campoDe(e.currentTarget, "nome"), campoDe(e.currentTarget, "usuario")];
    const novos = !nome.value.trim() ? { nome: t("Digite seu nome.") } : [...usuario.value.trim()].length < 3 ? { usuario: t("Escolha um usuário com 3 caracteres ou mais.") } : {};
    setErros(novos);
    if ("nome" in novos) return nome.focus();
    if ("usuario" in novos) return usuario.focus();
    void enviar(() => pedir("PUT", "/api/conta", { nome: nome.value, usuario: usuario.value }), pronto);
  };
  return (
    <Janela titulo={t("Nome e usuário")} fechar={fechar}>
      <form onSubmit={salvar} noValidate>
        <Campo rotulo={t("Seu nome")} name="nome" autoComplete="name" autoCapitalize="words" defaultValue={conta.nome} erro={erros.nome} />
        <Campo rotulo={t("Usuário")} name="usuario" autoComplete="username" defaultValue={conta.usuario} erro={erros.usuario} dica={t("É o que você digita para entrar.")} />
        <Fim erro={erro}><Fechar /><button className="botao forte" aria-disabled={ocupado}>{ocupado ? t("Salvando") : t("Salvar")}</button></Fim>
      </form>
    </Janela>
  );
}

/** Confere os campos na ordem da tela e leva o foco ao primeiro com problema. */
function useErros() {
  const [erros, setErros] = useState<Record<string, string | undefined>>({});
  const conferir = (form: HTMLFormElement, regras: [nome: string, erro: string | undefined | false][]) => {
    const ruim = regras.find(([, erro]) => erro);
    setErros(ruim ? { [ruim[0]]: ruim[1] || undefined } : {});
    if (ruim) campoDe(form, ruim[0]).focus();
    return !ruim;
  };
  return { erros, conferir };
}

function TrocarSenha({ fechar, pronto }: { fechar: () => void; pronto: () => void }) {
  const { erros, conferir } = useErros();
  const { ocupado, erro, enviar } = useEnvio();
  const trocar = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const [atual, nova, outra] = ["atual", "nova", "outra"].map((n) => campoDe(e.currentTarget, n).value) as [string, string, string];
    if (!conferir(e.currentTarget, [["atual", !atual && t("Digite a senha atual.")], ["nova", faltaNaSenha(nova)], ["outra", outra !== nova && t("As duas senhas estão diferentes.")]])) return;
    void enviar(() => pedir("PUT", "/api/conta/senha", { atual, nova }), pronto);
  };
  return (
    <Janela titulo={t("Trocar senha")} fechar={fechar}>
      <form onSubmit={trocar} noValidate>
        <Campo rotulo={t("Senha atual")} name="atual" type="password" autoComplete="current-password" erro={erros.atual} />
        <Campo rotulo={t("Senha nova")} name="nova" type="password" autoComplete="new-password" erro={erros.nova} dica={t("Pelo menos 12 caracteres. Uma frase comprida é fácil de lembrar.")} />
        <Campo rotulo={t("Repita a senha nova")} name="outra" type="password" autoComplete="new-password" erro={erros.outra} />
        <Fim erro={erro}><Fechar /><button className="botao forte" aria-disabled={ocupado}>{ocupado ? t("Trocando") : t("Trocar senha")}</button></Fim>
      </form>
    </Janela>
  );
}

type Passo = { nome: "escolher" | "trocar" | "gerar" | "desligar" } | { nome: "qr"; celular: Celular } | { nome: "codigos"; codigos: string[]; ligou: boolean };
type Recuperacao = { recuperacao: string[] };

function CodigoNoCelular({ conta, fechar, mudouConta, pronto }: { conta: Conta; fechar: () => void; mudouConta: () => void; pronto: (aviso: string) => void }) {
  const [passo, setPasso] = useState<Passo>({ nome: conta.celular ? "escolher" : "trocar" });
  const [recusa, setRecusa] = useState<ErroApi | null>(null);
  const [esperando, setEsperando] = useState(false);
  const mostrar = (ligou: boolean) => (codigos: string[]) => {
    setPasso({ nome: "codigos", codigos, ligou });
    mudouConta();
  };
  const voltar = conta.celular ? () => setPasso({ nome: "escolher" }) : undefined;
  switch (passo.nome) {
    case "escolher": return (
      <Janela key="escolher" titulo={t("Código no celular")} fechar={fechar}>
        <p className="abertura">{t("Está ligado.")} {conta.recuperacao ? t("Você ainda tem %s de recuperação de 8, para entrar sem o celular.", contar(conta.recuperacao, t("código"), t("códigos"))) : t("Seus códigos de recuperação acabaram: gere novos para não ficar de fora sem o celular.")}</p>
        <div className="escolhas">
          <button type="button" className="botao" onClick={() => setPasso({ nome: "trocar" })}>{t("Trocar de celular")}<small>{t("O atual vale até o novo ser confirmado")}</small></button>
          <button type="button" className="botao" onClick={() => setPasso({ nome: "gerar" })}>{t("Gerar novos códigos de recuperação")}<small>{t("Os antigos param de valer")}</small></button>
          {!conta.celular_obrigatorio && <button type="button" className="botao" onClick={() => setPasso({ nome: "desligar" })}>{t("Desligar")}<small>{t("Você volta a entrar só com a senha")}</small></button>}
        </div>
        {conta.celular_obrigatorio && <p className="dica">{t("Quem entra por convite sempre usa o código. Por isso ele não pode ser desligado.")}</p>}
        <div className="rodape"><Fechar>{t("Fechar")}</Fechar></div>
      </Janela>
    );
    case "trocar": return (
      <ComSenha key="trocar" titulo={conta.celular ? t("Trocar de celular") : t("Ligar o código no celular")} botao={t("Continuar")} fechar={fechar} voltar={voltar} inicial={recusa}
        texto={t("Depois da senha, você lê um desenho com o aplicativo de códigos do celular. Nada muda até você confirmar.")} fazer={(senha) => pedir<Celular>("POST", "/api/conta/celular", { senha })} depois={(celular) => { setRecusa(null); setPasso({ nome: "qr", celular }); }} />
    );
    case "qr": return (
      <Janela key="qr" titulo={t("Ligue o código no celular")} fechar={fechar} presa={esperando}>
        <LerQr celular={passo.celular} voltar={(ocupado) => <Fechar ocupado={ocupado} />} depois={mostrar(true)} confirmar={async (codigo) => {
          setEsperando(true);
          try {
            return (await pedir<Recuperacao>("PUT", "/api/conta/celular", { codigo })).recuperacao;
          } catch (e) {
            // O painel esqueceu o começo, por ter reiniciado: recomeça da senha.
            if ((e as ErroApi).status === 409) {
              setRecusa(e as ErroApi);
              setPasso({ nome: "trocar" });
            }
            throw e;
          } finally {
            setEsperando(false);
          }
        }} />
      </Janela>
    );
    case "gerar": return (
      <ComSenha key="gerar" titulo={t("Gerar novos códigos")} botao={t("Gerar códigos")} fechar={fechar} voltar={voltar} texto={t("Os 8 códigos antigos param de valer na hora.")} fazer={(senha) => pedir<Recuperacao>("POST", "/api/conta/recuperacao", { senha })} depois={(r) => mostrar(false)(r.recuperacao)} />
    );
    case "desligar": return (
      <ComSenha key="desligar" titulo={t("Desligar o código no celular?")} botao={t("Desligar")} perigo fechar={fechar} voltar={voltar} texto={t("Quem descobrir sua senha entra no painel. Os códigos de recuperação são apagados e os outros aparelhos saem do painel.")} fazer={(senha) => pedir("POST", "/api/conta/celular/desligar", { senha })} depois={() => pronto(t("Código no celular desligado."))} />
    );
    case "codigos": {
      const fim = () => pronto(passo.ligou ? t("Código no celular ligado. Os outros aparelhos saíram do painel.") : t("Códigos de recuperação novos. Os antigos não valem mais."));
      return (
        <Janela key="codigos" titulo={t("Guarde estes códigos")} fechar={fim} perda={t("Os códigos não aparecem de novo. Se você não guardou, vai precisar gerar outros.")}>
          <p className="abertura">{t("Se ficar sem o celular, use um deles para entrar. Cada um vale uma vez e eles só aparecem agora.")}</p>
          <CodigosDeRecuperacao codigos={passo.codigos} />
          <div className="rodape"><button type="button" className="botao forte" onClick={fim}>{t("Guardei")}</button></div>
        </Janela>
      );
    }
  }
}

type ComSenhaProps<R> = { titulo: string; texto: string; botao: string; perigo?: boolean; inicial?: ErroApi | null; fechar: () => void; voltar?: () => void; fazer: (senha: string) => Promise<R>; depois: (r: R) => void };

/** Pede a senha atual antes de mexer no código do celular. Presa no envio: a resposta pode trazer o que só aparece uma vez. */
function ComSenha<R>({ titulo, texto, botao, perigo, inicial, fechar, voltar, fazer, depois }: ComSenhaProps<R>) {
  const { erros, conferir } = useErros();
  const { ocupado, erro, enviar } = useEnvio();
  const mandar = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const senha = campoDe(e.currentTarget, "senha").value;
    if (conferir(e.currentTarget, [["senha", !senha && t("Digite sua senha.")]])) void enviar(() => fazer(senha), depois);
  };
  return (
    <Janela titulo={titulo} fechar={fechar} presa={ocupado}>
      <p className="abertura">{texto}</p>
      <form onSubmit={mandar} noValidate>
        <Campo rotulo={t("Sua senha")} name="senha" type="password" autoComplete="current-password" erro={erros.senha} />
        <Fim erro={erro ?? (ocupado ? null : inicial)}>
          {voltar ? <button type="button" className="botao" aria-disabled={ocupado} onClick={() => !ocupado && voltar()}>{t("Voltar")}</button> : <Fechar ocupado={ocupado} />}
          <button className={`botao ${perigo ? "perigo" : "forte"}`} aria-disabled={ocupado}>{ocupado ? t("Conferindo") : botao}</button>
        </Fim>
      </form>
    </Janela>
  );
}

type Escolhido = FileSystemFileHandle & { remove?: () => Promise<void> };
type ComSeletor = { showSaveFilePicker?: (o: { suggestedName: string }) => Promise<Escolhido> };

/** O seletor cria o arquivo vazio na hora. Um arquivo que já tinha conteúdo não é tocado. */
async function apagarVazio(arquivo: Escolhido | null) {
  try {
    if (arquivo && (await arquivo.getFile()).size === 0) await arquivo.remove?.();
  } catch {
    // A pessoa já mexeu no arquivo: não há o que limpar.
  }
}

function CopiarAgora({ fechar }: { fechar: () => void }) {
  const { erros, conferir } = useErros();
  const { ocupado, erro, enviar } = useEnvio();
  const [salva, setSalva] = useState<{ nome: string; direto: boolean } | null>(null);
  const arquivo = useRef<Escolhido | null>(null);
  const corte = useRef<AbortController>(null!);
  // Sair da janela, da tela ou da sessão no meio corta o download.
  useEffect(() => {
    const c = new AbortController();
    corte.current = c;
    return () => {
      c.abort();
      void apagarVazio(arquivo.current);
    };
  }, []);

  const copiar = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const [atual, senha, outra] = ["atual", "senha", "outra"].map((n) => campoDe(e.currentTarget, n).value) as [string, string, string];
    if (!conferir(e.currentTarget, [
      ["atual", !atual && t("Digite sua senha do painel.")], ["senha", faltaNaSenha(senha)], ["outra", outra !== senha && t("As duas senhas estão diferentes.")],
    ])) return;
    void enviar(async () => {
      const { showSaveFilePicker } = window as ComSeletor;
      if (showSaveFilePicker && !arquivo.current) {
        const agora = new Date(Date.now() - new Date().getTimezoneOffset() * 60_000).toISOString();
        try {
          arquivo.current = await showSaveFilePicker({ suggestedName: `ugleproxy-${agora.slice(0, 10).replaceAll("-", "")}-${agora.slice(11, 16).replace(":", "")}.copia` });
        } catch (e) {
          // Desistiu de escolher. Com qualquer outro erro, o navegador baixa do jeito comum.
          if ((e as DOMException).name === "AbortError") return null;
        }
      }
      try {
        return { nome: await baixarCopia({ atual, senha_copia: senha }, arquivo.current, corte.current.signal), direto: !!arquivo.current };
      } catch (e) {
        // Com a senha errada, o lugar escolhido continua valendo na próxima tentativa.
        if (!(e as ErroApi).status) {
          await apagarVazio(arquivo.current);
          arquivo.current = null;
        }
        throw e;
      }
    }, (feita) => feita && setSalva(feita));
  };

  if (salva) {
    return (
      <Janela key="salva" titulo={t("Cópia pronta")} fechar={fechar}>
        <Aviso tipo="ok">{salva.direto ? <>{t("A cópia inteira está em")} <b><bdi>{salva.nome}</bdi></b>.</> : <>{t("A cópia chegou inteira. O navegador salva")} <b><bdi>{salva.nome}</bdi></b> {t("nos seus downloads.")}</>}</Aviso>
        <p className="abertura">{t("Guarde o arquivo fora do servidor e a senha dele em outro lugar, como um cofre de senhas. Quem tiver os dois tem acesso a tudo.")}</p>
        <div className="rodape"><button type="button" className="botao forte" onClick={fechar}>{t("Fechar")}</button></div>
      </Janela>
    );
  }
  return (
    <Janela key="copia" titulo={t("Copiar agora")} fechar={fechar} presa={ocupado}>
      <p className="abertura">{t("Baixa um arquivo cifrado com tudo que é preciso para refazer este servidor em outro lugar.")}</p>
      <form onSubmit={copiar} noValidate>
        <Campo rotulo={t("Sua senha do painel")} name="atual" type="password" autoComplete="current-password" readOnly={ocupado} erro={erros.atual} />
        {/* one-time-code: com new-password, o navegador oferece trocar a senha guardada do painel por esta. */}
        <Campo rotulo={t("Senha para a cópia")} name="senha" type="password" autoComplete="one-time-code" readOnly={ocupado} erro={erros.senha} dica={t("Pelo menos 12 caracteres. Só serve para abrir este arquivo.")} />
        <Campo rotulo={t("Repita a senha da cópia")} name="outra" type="password" autoComplete="one-time-code" readOnly={ocupado} erro={erros.outra} />
        <Aviso tipo="alerta"><strong>{t("Sem essa senha, ninguém abre a cópia.")}</strong> {t("O painel não a guarda e não há como recuperar.")}</Aviso>
        <div role="status">{ocupado && <Aviso tipo="andamento">{t("Preparando e baixando a cópia. Não feche esta janela.")}</Aviso>}</div>
        <AvisoErro erro={erro} />
        <div className="rodape">
          {ocupado ? <button type="button" className="botao" onClick={fechar}>{t("Parar")}</button> : <Fechar />}
          <button className="botao forte" aria-disabled={ocupado}>{ocupado ? t("Copiando") : t("Copiar agora")}</button>
        </div>
      </form>
    </Janela>
  );
}
