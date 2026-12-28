import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { type Avancadas, type Balanceamento, type Cabecalho, type ErroApi, pedir, type Regra, type Site } from "../api";
import { frase } from "../formato";
import { useConsulta, useEnvio } from "../ganchos";
import { t } from "../i18n";
import { BALANCEAMENTOS, mudancas, novaSenha, pedidoDe, type Rascunho, rascunhoDe, reaplicar, resumir, type Secao, secaoDoCampo, SECOES } from "../opcoes";
import { Opcao } from "./AdicionarSite";
import { Aviso, Campo, Copiar, Selecao } from "./basicos";
import { Fechar, Fim, Janela } from "./Janela";

type Props = { site: Site; /** Abre direto nesta opção. */ comeco?: Secao; fechar: () => void; mudou: () => void };

/** O que um site pode ter além do destino. Nada vale antes de Salvar, que manda tudo de uma vez. */
export function OpcoesAvancadas(props: Props) {
  const { site, comeco, fechar, mudou } = props;
  const { dados, erro, recarregar } = useConsulta<Avancadas>(`/api/sites/${site.id}/opcoes`, 60_000);
  // A releitura não troca o que está sendo editado.
  const [antes, setAntes] = useState(dados);
  if (dados && !antes) setAntes(dados);
  const caminho = `/api/sites/${site.id}/opcoes`;
  if (antes) {
    return (
      <JanelaOpcoes titulo={<>{t("Opções avançadas de")} <bdi>{site.endereco}</bdi></>} abertura={t("Nada aqui é obrigatório. Um site comum funciona com tudo desligado.")} resumo={t("Ao salvar, muda isto")} botao={t("Salvar tudo")}
        guardada={antes} comeco={comeco} fechar={fechar} enviar={(p) => pedir("PUT", caminho, p)} reler={() => pedir<Avancadas>("GET", caminho)} depois={mudou} />
    );
  }
  return (
    <Janela titulo={<>{t("Opções avançadas de")} <bdi>{site.endereco}</bdi></>} fechar={fechar}>
      {!erro && <div className="osso baixo" role="status"><span className="so-leitor">{t("Buscando as opções")}</span></div>}
      <Fim erro={erro}><Fechar />{erro && <button type="button" className="botao forte" onClick={recarregar}>{t("Tentar de novo")}</button>}</Fim>
    </Janela>
  );
}

type JanelaProps = {
  titulo: ReactNode;
  abertura: string;
  resumo: string;
  botao: string;
  guardada: Avancadas;
  /** O que já foi escolhido e ainda não está no painel. */
  escolhida?: Avancadas;
  /** De um envio que esta janela não fez: abre no campo dele. */
  recusada?: ErroApi;
  comeco?: Secao;
  /** Fechar volta à janela anterior. */
  passo?: boolean;
  fechar: () => void;
  enviar: (p: Avancadas) => Promise<unknown>;
  reler?: () => Promise<Avancadas>;
  depois: () => void;
};

const nomes = (secoes: Secao[]) => secoes.map((s) => t(SECOES[s])).join(", ");

export function JanelaOpcoes({ titulo, abertura, resumo, botao, escolhida, recusada, passo, fechar, enviar: mandar, reler, depois, ...props }: JanelaProps) {
  const comeco = secaoDoCampo(recusada?.mais.campo) ?? props.comeco;
  const [antes, setAntes] = useState(props.guardada);
  const [r, setR] = useState(() => rascunhoDe(escolhida ?? antes));
  const [aberta, setAberta] = useState(comeco);
  const [ultima, setUltima] = useState(comeco);
  const [enviado, setEnviado] = useState(recusada && r);
  const [deOutra, setDeOutra] = useState<{ deFora: Secao[]; trocadas: Secao[] }>();
  const { ocupado, erro, enviar } = useEnvio();
  // O erro é do que foi enviado: mexer em qualquer opção o tira da tela.
  const recusa = enviado === r ? erro ?? recusada : null;
  const vaiMudar = mudancas(antes, pedidoDe(r));
  const mexeu = escolhida ? mudancas(escolhida, pedidoDe(r)).length > 0 : vaiMudar.length > 0;
  const abrir = (s: Secao) => {
    setAberta(s);
    setUltima(s);
  };
  const salvar = () => {
    if (ocupado) return;
    if (!mexeu) return fechar();
    setEnviado(r);
    void enviar(() => mandar(pedidoDe(r)).catch(async (e: ErroApi) => {
      if (e.mais.mudou && reler) {
        const novas = await reler();
        const { rascunho, ...resto } = reaplicar(r, antes, novas);
        setAntes(novas);
        setR(rascunho);
        setDeOutra(resto);
      }
      const s = secaoDoCampo(e.mais.campo);
      if (s) abrir(s);
      throw e;
    }), depois);
  };

  if (aberta) {
    const E = EDITORES[aberta];
    const campo = secaoDoCampo(recusa?.mais.campo) === aberta ? recusa!.mais.campo! : "";
    return (
      <Janela key={aberta} titulo={t(SECOES[aberta])} fechar={() => setAberta(undefined)} guarda passo={passo || mexeu}>
        <Editor campo={campo}>
          <E r={r} mudar={(o) => setR({ ...r, opcoes: { ...r.opcoes, ...o } })} mudarTudo={(o) => setR({ ...r, ...o })} guardada={antes}
            erroEm={(c) => (c === campo && recusa ? `${frase(recusa.causa.erro)} ${frase(recusa.causa.acao)}` : undefined)} />
        </Editor>
        <div className="rodape"><Fechar>{t("Pronto")}</Fechar></div>
      </Janela>
    );
  }
  return (
    <Janela key="lista" titulo={titulo} fechar={fechar} passo={passo} presa={ocupado} perda={mexeu ? t("As mudanças nas opções ainda não foram salvas.") : undefined}>
      <p className="abertura">{abertura}</p>
      <div role="status">
        {deOutra && (
          <Aviso tipo="alerta">
            <strong>{t("Alguém salvou estas opções enquanto você editava.")}</strong> {t("Nada do que você mudou se perdeu.")}
            {deOutra.deFora.length > 0 && t(" Entrou aqui o que mudou: %s.", nomes(deOutra.deFora))}
            {deOutra.trocadas.length > 0 && t(" As duas pessoas mudaram: %s. Ao salvar, vale o que você escolheu.", nomes(deOutra.trocadas))}
            {!deOutra.deFora.length && !deOutra.trocadas.length && t(" O que mudou não aparece nesta tela, como o valor de uma senha.")} {t("Confira e salve de novo.")}
          </Aviso>
        )}
      </div>
      <Linhas pedido={pedidoDe(r)} ultima={ultima} ocupado={ocupado} abrir={abrir} />
      <div role="status">
        {vaiMudar.length > 0 && (
          <div className="vai-mudar">
            <h3>{resumo}</h3>
            <ul>{vaiMudar.map(({ secao, texto }) => <li key={secao}><b>{t(SECOES[secao])}:</b> <bdi>{texto}</bdi></li>)}</ul>
          </div>
        )}
      </div>
      <Fim erro={secaoDoCampo(recusa?.mais.campo) ? null : recusa}>
        <Fechar ocupado={ocupado} />
        <button type="button" className="botao forte" aria-disabled={ocupado} onClick={salvar}>{ocupado ? t("Salvando") : botao}</button>
      </Fim>
    </Janela>
  );
}

function Linhas({ pedido, ultima, ocupado, abrir }: { pedido: Avancadas; ultima?: Secao; ocupado: boolean; abrir: (s: Secao) => void }) {
  const lista = useRef<HTMLUListElement>(null);
  // Quem volta de uma opção continua de onde estava.
  useEffect(() => { if (ultima) lista.current!.querySelector<HTMLElement>(`[data-secao="${ultima}"]`)!.focus(); }, []);
  return (
    <ul ref={lista} className="opcoes">
      {(Object.keys(SECOES) as Secao[]).map((s) => (
        <li key={s}>
          <div><b>{t(SECOES[s])}</b><small><bdi>{resumir(s, pedido)}</bdi></small></div>
          <button type="button" data-secao={s} className="botao pequeno" aria-label={t("Mudar %s", t(SECOES[s]))} aria-disabled={ocupado} onClick={() => !ocupado && abrir(s)}>{t("Mudar")}</button>
        </li>
      ))}
    </ul>
  );
}

/** Ao abrir com uma recusa do painel, o foco vai para o campo dela. */
function Editor({ campo, children }: { campo: string; children: ReactNode }) {
  const corpo = useRef<HTMLDivElement>(null);
  useEffect(() => { if (campo) corpo.current!.querySelector<HTMLElement>(`[name="${campo}"]`)?.focus(); }, []);
  return <div ref={corpo}>{children}</div>;
}

type Opcoes = Avancadas["opcoes"];
type EditorProps = { r: Rascunho; mudar: (o: Partial<Opcoes>) => void; mudarTudo: (o: Partial<Rascunho>) => void; guardada: Avancadas; erroEm: (campo: string) => string | undefined };

const EDITORES: Record<Secao, (p: EditorProps) => ReactNode> = { destino: OQueMostra, regras: Regras, cabecalhos: Cabecalhos, senha: Senha, seguranca: Seguranca, cloudflare: Cloudflare };

const com = <T,>(lista: T[], i: number, novo: Partial<T> | T): T[] => lista.map((x, n) => (n !== i ? x : typeof x === "object" ? { ...x, ...novo } : (novo as T)));
const sem = <T,>(lista: T[], i: number): T[] => lista.filter((_, n) => n !== i);

/** O erro que é de uma lista inteira, não de um campo. */
const ErroDaLista = ({ texto }: { texto?: string }) => <div role="alert">{texto && <Aviso tipo="erro">{texto}</Aviso>}</div>;

function Marcar({ marcada, mudar, titulo, texto, erro, nome }: { marcada: boolean; mudar: (v: boolean) => void; titulo: string; texto?: string; erro?: string; nome: string }) {
  const id = useId();
  return (
    <>
      <label className="opcao">
        <input type="checkbox" name={nome} checked={marcada} onChange={(e) => mudar(e.target.checked)} aria-invalid={erro ? true : undefined} aria-describedby={id} />
        <span>{titulo}{texto && <small>{texto}</small>}</span>
      </label>
      <div className="erro-campo" id={id} role="alert">{erro}</div>
    </>
  );
}

/** Remover tira o próprio botão da tela: o foco vai para o de adicionar, que fica. */
function Adicionar({ children, fazer, vez }: { children: ReactNode; fazer?: () => void; vez: number }) {
  const botao = useRef<HTMLButtonElement>(null);
  const antes = useRef(vez);
  useEffect(() => {
    if (vez < antes.current) botao.current?.focus();
    antes.current = vez;
  }, [vez]);
  return fazer && <button ref={botao} type="button" className="botao" onClick={fazer}>{children}</button>;
}

function OQueMostra({ r, mudar, mudarTudo, erroEm }: EditorProps) {
  const { tipo, destino, opcoes: { cloudflare, outros, balanceamento, pesos, pagina, sem_regra } } = r;
  const id = useId();
  const peso = (i: number) => balanceamento === "peso" && (
    <Campo rotulo={t("Peso do destino %s", i + 1)} name={`pesos.${i}`} inputMode="numeric" autoComplete="off" maxLength={3} value={pesos[i] || ""} erro={erroEm(`pesos.${i}`) ?? (pesos[i]! < 1 || pesos[i]! > 100 ? t("Esse peso não serve. Use um número inteiro de 1 a 100.") : undefined)}
      dica={i ? undefined : t("De 1 a 100. Com os pesos 3 e 1, o primeiro recebe 3 de cada 4 hits.")} onChange={(e) => mudar({ pesos: com(pesos, i, Number(e.target.value.replace(/\D/g, ""))) })} />
  );
  return (
    <>
      <fieldset>
        <legend>{t("Quem abre o site vê")}</legend>
        <Opcao nome="tipo" marcada={tipo === "servico"} escolher={() => mudarTudo({ tipo: "servico" })} titulo={t("Um serviço da sua rede")} texto={t("O comum: os hits vão para o IP e a porta de um ou mais servidores.")} />
        <Opcao nome="tipo" marcada={tipo === "pagina"} escolher={() => mudarTudo({ tipo: "pagina" })} titulo={t("Uma página fixa")} texto={t("Um aviso que você escreve em HTML, sem nenhum servidor por trás.")} />
        <Opcao nome="tipo" marcada={tipo === "regras"} escolher={() => mudarTudo({ tipo: "regras" })} titulo={t("Só os caminhos com regra")} texto={t("O resto é recusado. As regras ficam em Caminhos com outro destino.")} />
      </fieldset>
      {tipo === "servico" && (
        <>
          <Campo rotulo={outros.length ? t("Destino 1") : t("Onde ele está rodando")} name="destino" inputMode="url" autoComplete="off" placeholder="192.168.0.10:3000" value={destino} erro={erroEm("destino")} dica={t("IP e porta do servidor na sua rede.")} onChange={(e) => mudarTudo({ destino: e.target.value })} />
          {peso(0)}
          {outros.map((d, i) => (
            <div key={i} className="com-remover">
              <Campo rotulo={t("Destino %s", i + 2)} name={`outros.${i}`} inputMode="url" autoComplete="off" placeholder="192.168.0.11:3000" value={d} erro={erroEm(`outros.${i}`)} onChange={(e) => mudar({ outros: com(outros, i, e.target.value) })} />
              <button type="button" className="botao pequeno" aria-label={t("Remover o destino %s", i + 2)} onClick={() => mudar(outros.length > 1 ? { outros: sem(outros, i), pesos: sem(pesos, i + 1) } : { outros: [], pesos: [1], balanceamento: "" })}>{t("Remover")}</button>
              {peso(i + 1)}
            </div>
          ))}
          <ErroDaLista texto={erroEm("outros") ?? erroEm("pesos")} />
          <Adicionar vez={outros.length} fazer={outros.length < 7 ? () => mudar({ outros: [...outros, ""], pesos: [...pesos, 1] }) : undefined}>{t("Dividir com outro destino")}</Adicionar>
          {outros.length > 0 && (
            <fieldset>
              <legend>{t("Como dividir os hits")}</legend>
              {(Object.keys(BALANCEAMENTOS) as Balanceamento[]).map((b) => (
                <Opcao key={b} nome="balanceamento" marcada={balanceamento === b} escolher={() => mudar({ balanceamento: b })} titulo={t(BALANCEAMENTOS[b].titulo)} texto={t(BALANCEAMENTOS[b].texto)} />
              ))}
              <ErroDaLista texto={erroEm("balanceamento")} />
            </fieldset>
          )}
          {outros.length > 0 && (
            <div className="explica">
              <p>{t("Se um destino não responde, o ugleproxy tenta outro. Depois de duas falhas, o que falhou fica 30 segundos de fora.")}</p>
              <p>{t("A falha só é descoberta com um hit de verdade, que pode demorar alguns segundos a mais. Envios de formulário que já começaram não são repetidos, para nada ser gravado duas vezes.")}</p>
              {balanceamento === "mesmo_servidor" ? <p>{t("Se o destino da pessoa para, ela vai para outro e pode precisar entrar de novo. Um programa que não guarda cookies pode mudar de destino a cada hit. Tirar um destino da lista também pode mudar algumas pessoas de servidor.")}{cloudflare && t(" A Cloudflare pode parar de guardar cópias das páginas, porque o cookie vai em toda resposta.")}</p>
                : balanceamento === "reserva" ? <p>{t("Quando a reserva entra ou o destino 1 volta, a pessoa pode precisar entrar de novo se o login não valer em todos.")}</p>
                  : <p>{t("A mesma pessoa pode cair em destinos diferentes: o login precisa valer em todos.")}</p>}
            </div>
          )}
        </>
      )}
      {tipo === "pagina" && (
        <div className="campo">
          <label htmlFor={id}>{t("HTML da página")}</label>
          <textarea id={id} name="pagina" className="pagina" spellCheck={false} aria-invalid={erroEm("pagina") ? true : undefined} aria-describedby={`${id}-erro ${id}-dica`} placeholder={t("<h1>Voltamos logo</h1>")} value={pagina} onChange={(e) => mudar({ pagina: e.target.value })} />
          <div className="erro-campo" id={`${id}-erro`} role="alert">{erroEm("pagina")}</div>
          <div className="dica" id={`${id}-dica`}>{t("Até 64 KB. O estilo e as imagens precisam estar dentro da página. Por segurança, scripts e formulários não funcionam.")}</div>
        </div>
      )}
      {tipo === "regras" && (
        <>
          <fieldset>
            <legend>{t("O que responder ao resto")}</legend>
            <Opcao nome="sem_regra" marcada={sem_regra !== "403"} escolher={() => mudar({ sem_regra: "404" })} titulo={t("Não encontrado")} texto={t("Erro 404: como se o endereço não existisse.")} />
            <Opcao nome="sem_regra" marcada={sem_regra === "403"} escolher={() => mudar({ sem_regra: "403" })} titulo={t("Proibido")} texto={t("Erro 403: diz que existe, mas não pode abrir.")} />
          </fieldset>
          <ErroDaLista texto={erroEm("sem_regra") ?? erroEm("destino")} />
        </>
      )}
      {tipo !== "servico" && destino && <Aviso tipo="alerta">{t("Ao salvar, o site deixa de usar")} <bdi>{destino}</bdi>. {t("Para voltar, você vai precisar digitar esse destino de novo.")}</Aviso>}
    </>
  );
}

const REGRA: Regra = { caminho: "", exata: false, destino: "", tirar_prefixo: false, cabecalhos: [] };

function Regras({ r: { opcoes: { regras } }, mudar, erroEm }: EditorProps) {
  const id = useId();
  const trocar = (i: number, novo: Partial<Regra>) => mudar({ regras: com(regras, i, novo) });
  return (
    <>
      <p className="abertura">{t("Manda uma parte do site para outro servidor. Exemplo: tudo que começa com /api vai para 192.168.0.12:4000 e o resto continua no destino principal.")}</p>
      <ErroDaLista texto={erroEm("regras")} />
      {regras.map((regra, i) => {
        const campo = `regras.${i}.`;
        const nome = regra.caminho || "/api";
        return (
          <fieldset key={i} className="regra">
            <legend>{t("Regra %s", i + 1)}</legend>
            <Campo rotulo={t("Caminho")} name={`${campo}caminho`} autoComplete="off" placeholder="/api" value={regra.caminho} erro={erroEm(`${campo}caminho`)} dica={t("O que vem depois do endereço. Maiúsculas e minúsculas contam.")} onChange={(e) => trocar(i, { caminho: e.target.value })} />
            <Opcao nome={`${id}-${i}`} marcada={!regra.exata} escolher={() => trocar(i, { exata: false })} titulo={t("Ele e tudo abaixo")} texto={t("Vale para %s e %s/pedidos.", nome, nome.replace(/\/$/, ""))} />
            <Opcao nome={`${id}-${i}`} marcada={regra.exata} escolher={() => trocar(i, { exata: true, tirar_prefixo: false })} titulo={t("Só esse caminho")} texto={t("Vale para %s e mais nada.", nome)} />
            <Campo rotulo={t("Destino da regra")} name={`${campo}destino`} inputMode="url" autoComplete="off" placeholder="192.168.0.12:4000" value={regra.destino} erro={erroEm(`${campo}destino`)} onChange={(e) => trocar(i, { destino: e.target.value })} />
            {!regra.exata && (
              <Marcar nome={`${campo}tirar_prefixo`} marcada={regra.tirar_prefixo} mudar={(v) => trocar(i, { tirar_prefixo: v })} erro={erroEm(`${campo}tirar_prefixo`)}
                titulo={t("Tirar o caminho antes de enviar")} texto={t("O destino recebe /pedidos no lugar de %s/pedidos.", nome.replace(/\/$/, ""))} />
            )}
            <details open={regra.cabecalhos.length > 0 || undefined}>
              <summary>{t("Cabeçalhos desta regra")}</summary>
              <ListaCabecalhos campo={`${campo}cabecalhos`} lista={regra.cabecalhos} mudar={(cabecalhos) => trocar(i, { cabecalhos })} erroEm={erroEm} />
            </details>
            <button type="button" className="botao pequeno" aria-label={t("Remover a regra %s", i + 1)} onClick={() => mudar({ regras: sem(regras, i) })}>{t("Remover")}</button>
          </fieldset>
        );
      })}
      <Adicionar vez={regras.length} fazer={regras.length < 20 ? () => mudar({ regras: [...regras, REGRA] }) : undefined}>{t("Adicionar regra")}</Adicionar>
      <p className="explica">{t("Com alguma regra ligada, o site recusa caminhos escritos de um jeito que poderia enganar a regra, como barra dupla ou uma barra em código (%2F).")}</p>
    </>
  );
}

function Cabecalhos({ r: { opcoes: { cabecalhos } }, mudar, erroEm }: EditorProps) {
  return (
    <>
      <p className="abertura">{t("Uma informação que o ugleproxy junta a cada hit antes de enviar. Exemplo: uma chave que o destino exige para responder. O visitante não vê e não consegue mandar outra no lugar.")}</p>
      <ListaCabecalhos campo="cabecalhos" lista={cabecalhos} mudar={(c) => mudar({ cabecalhos: c })} erroEm={erroEm} />
      <p className="explica">{t("Vale para o destino principal. Os caminhos com outro destino têm os próprios cabeçalhos, dentro de cada regra.")}</p>
    </>
  );
}

function ListaCabecalhos({ campo, lista, mudar, erroEm }: { campo: string; lista: Cabecalho[]; mudar: (l: Cabecalho[]) => void; erroEm: EditorProps["erroEm"] }) {
  return (
    <>
      <ErroDaLista texto={erroEm(campo)} />
      {lista.map((c, i) => (
        <fieldset key={i}>
          <legend>{t("Cabeçalho %s", i + 1)}</legend>
          <Campo rotulo={t("Nome")} name={`${campo}.${i}.nome`} autoComplete="off" placeholder="X-Api-Key" value={c.nome} erro={erroEm(`${campo}.${i}.nome`)} onChange={(e) => mudar(com(lista, i, { nome: e.target.value }))} />
          <Campo rotulo={t("Valor")} name={`${campo}.${i}.valor`} type={c.secreto ? "password" : "text"} autoComplete="new-password" value={c.valor ?? ""} erro={erroEm(`${campo}.${i}.valor`)}
            placeholder={c.valor === null ? t("Guardado") : undefined} dica={c.valor === null ? t("O valor guardado continua. Digite só para trocar.") : undefined} onChange={(e) => mudar(com(lista, i, { valor: e.target.value }))} />
          <Marcar nome={`${campo}.${i}.secreto`} marcada={c.secreto} mudar={(secreto) => mudar(com(lista, i, { secreto, valor: c.valor ?? (secreto ? null : "") }))} titulo={t("É secreto")} texto={t("Fica guardado com criptografia e não aparece de novo aqui.")} />
          <button type="button" className="botao pequeno" aria-label={t("Remover o cabeçalho %s", i + 1)} onClick={() => mudar(sem(lista, i))}>{t("Remover")}</button>
        </fieldset>
      ))}
      <Adicionar vez={lista.length} fazer={lista.length < 20 ? () => mudar([...lista, { nome: "", valor: "", secreto: true }]) : undefined}>{t("Adicionar cabeçalho")}</Adicionar>
    </>
  );
}

function Senha({ r: { opcoes: { senha } }, mudar, guardada, erroEm }: EditorProps) {
  const [sorteada, setSorteada] = useState("");
  return (
    <>
      <p className="abertura">{t("O navegador pede usuário e senha antes de mostrar qualquer coisa do site. Serve para um serviço que não tem login próprio.")}</p>
      <Marcar nome="senha" marcada={!!senha} mudar={(v) => mudar({ senha: v ? guardada.opcoes.senha ?? { usuario: "", valor: "" } : null })} titulo={t("Pedir usuário e senha")} />
      {senha && (
        <>
          <Campo rotulo={t("Usuário")} name="senha.usuario" autoComplete="off" value={senha.usuario} erro={erroEm("senha.usuario")} dica={t("Um só para todo mundo, como convidado.")} onChange={(e) => mudar({ senha: { ...senha, usuario: e.target.value } })} />
          <Campo rotulo={t("Senha")} name="senha.valor" type="password" autoComplete="new-password" value={senha.valor ?? ""} erro={erroEm("senha.valor")} placeholder={senha.valor === null ? t("Guardada") : undefined}
            dica={senha.valor === null ? t("A senha guardada continua. Digite só para trocar.") : t("De 12 a 72 letras sem acento, números ou símbolos. Anote: ela não aparece de novo aqui.")} onChange={(e) => mudar({ senha: { ...senha, valor: e.target.value } })} />
          <button type="button" className="botao pequeno" onClick={() => { const valor = novaSenha(); setSorteada(valor); mudar({ senha: { ...senha, valor } }); }}>{t("Gerar senha aleatória")}</button>
          {/* O campo esconde o que foi sorteado: sem isto ninguém teria como anotar. */}
          {sorteada && senha.valor === sorteada && <dl className="comando"><Copiar nome={t("Senha sorteada")} valor={sorteada} /></dl>}
          <div className="explica">
            <p>{t("Aplicativos e integrações que usam este endereço também vão precisar da senha. Um site que já usa o cabeçalho Authorization, como muitas APIs, para de funcionar com esta opção.")}</p>
            <p>{t("Para tirar o acesso de alguém, troque a senha. Cada tentativa errada aparece em Tráfego com o código 401.")}</p>
          </div>
        </>
      )}
    </>
  );
}

const prazosFixos = (): Record<number, string> => ({ 1: t("1 dia, para experimentar"), 30: t("30 dias"), 180: t("6 meses"), 365: t("1 ano"), 730: t("2 anos") });
const referencias = (): Record<string, string> => ({
  "": t("Deixar como está"),
  "strict-origin-when-cross-origin": t("Para outros sites, só o endereço, sem a página"),
  "strict-origin": t("Só o endereço, sem a página, sempre"),
  "same-origin": t("Nada para outros sites"),
  "no-referrer": t("Nada, nunca"),
});

function Seguranca({ r: { opcoes: { seguranca: s } }, mudar, erroEm }: EditorProps) {
  const trocar = (novo: Partial<typeof s>) => mudar({ seguranca: { ...s, ...novo } });
  const prazos = { [s.hsts_dias]: t("%s dias", s.hsts_dias), ...prazosFixos() };
  return (
    <>
      <p className="abertura">{t("Instruções que o ugleproxy manda ao navegador do visitante em toda resposta, de erro também.")}</p>
      <fieldset>
        <legend>{t("Só abrir com HTTPS")}</legend>
        <Marcar nome="hsts" marcada={s.hsts_dias > 0} mudar={(v) => trocar({ hsts_dias: v ? 30 : 0, hsts_subdominios: false, hsts_preload: false })} titulo={t("Proibir o navegador de abrir sem HTTPS")} texto={t("Conhecido como HSTS.")} />
        {s.hsts_dias > 0 && (
          <>
            <Aviso tipo="alerta"><strong>{t("É difícil de desfazer.")}</strong> {t("Quem visitar o site guarda essa regra até o prazo acabar, mesmo que você desligue aqui. Se o HTTPS falhar, essa pessoa não consegue abrir. Comece com um prazo curto.")}</Aviso>
            <Selecao rotulo={t("Por quanto tempo")} name="seguranca.hsts_dias" value={s.hsts_dias} onChange={(e) => trocar({ hsts_dias: Number(e.target.value) })}>
              {Object.entries(prazos).map(([dias, texto]) => <option key={dias} value={dias}>{texto}</option>)}
            </Selecao>
            <div className="erro-campo" role="alert">{erroEm("seguranca.hsts_dias")}</div>
            <Marcar nome="seguranca.hsts_subdominios" marcada={s.hsts_subdominios} mudar={(v) => trocar({ hsts_subdominios: v })} erro={erroEm("seguranca.hsts_subdominios")} titulo={t("Valer para os subdomínios")} texto={t("Inclui os que não passam por este servidor. Todos precisam ter HTTPS.")} />
            <Marcar nome="seguranca.hsts_preload" marcada={s.hsts_preload} mudar={(v) => trocar({ hsts_preload: v })} erro={erroEm("seguranca.hsts_preload")} titulo={t("Aceitar entrar na lista dos navegadores")} texto={t("Exige 1 ano e os subdomínios. Sair da lista leva meses.")} />
          </>
        )}
      </fieldset>
      <Marcar nome="seguranca.nosniff" marcada={s.nosniff} mudar={(v) => trocar({ nosniff: v })} titulo={t("Não adivinhar o tipo dos arquivos")} texto={t("Evita que um arquivo enviado por alguém seja aberto como se fosse um programa da página.")} />
      <Marcar nome="seguranca.esconder_servidor" marcada={s.esconder_servidor} mudar={(v) => trocar({ esconder_servidor: v })} titulo={t("Esconder o programa do destino")} texto={t("Tira da resposta o nome e a versão do que roda no destino, como PHP ou ASP.NET. O nome do servidor web dele nunca aparece.")} />
      <Selecao rotulo={t("O que contar a outros sites sobre de onde a pessoa veio")} name="seguranca.referencia" value={s.referencia} onChange={(e) => trocar({ referencia: e.target.value })}>
        {Object.entries(referencias()).map(([valor, texto]) => <option key={valor} value={valor}>{texto}</option>)}
      </Selecao>
    </>
  );
}

function Cloudflare({ r: { opcoes: { cloudflare } }, mudar }: EditorProps) {
  return (
    <>
      <p className="abertura">{t("Para quando a nuvem laranja está ligada no DNS deste site: os hits passam pela Cloudflare antes de chegar aqui.")}</p>
      <fieldset>
        <legend>{t("De quem aceitar hits")}</legend>
        <Opcao nome="cloudflare" marcada={!cloudflare} escolher={() => mudar({ cloudflare: "" })} titulo={t("Desligada")} texto={t("A nuvem está cinza ou o site não usa a Cloudflare na frente.")} />
        <Opcao nome="cloudflare" marcada={cloudflare === "confiar"} escolher={() => mudar({ cloudflare: "confiar" })} titulo={t("Pela Cloudflare e direto")} texto={t("O destino também recebe o país do visitante, informado pela Cloudflare.")} />
        <Opcao nome="cloudflare" marcada={cloudflare === "exigir"} escolher={() => mudar({ cloudflare: "exigir" })} titulo={t("Só pela Cloudflare")} texto={t("Quem tenta abrir direto pelo IP deste servidor é recusado.")} />
      </fieldset>
      {cloudflare === "exigir" && <Aviso tipo="alerta"><strong>{t("Confira se a nuvem está laranja.")}</strong> {t("Com ela cinza, ninguém consegue abrir o site, nem dentro da sua rede.")}</Aviso>}
      {cloudflare === "exigir" && <p className="explica">{t("Qualquer conta da Cloudflare pode mandar hits para este servidor, não só a sua. Se o site não tem login, ligue também a Senha antes de abrir. Se o destino já confere um cabeçalho secreto, continue conferindo.")}</p>}
    </>
  );
}
