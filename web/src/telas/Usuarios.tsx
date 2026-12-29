import { type FormEvent, type ReactNode, useEffect, useRef, useState } from "react";
import { type Conta, type ConviteFeito, type ErroApi, type LinkConvite, type Mudanca, PAPEIS, type Papel, pedir, type Registros, type Site, type Sites } from "../api";
import { Acao, Aviso, AvisoErro, BotaoCopiar, Campo, campoDe, FalhaDeCarga, interrogacao, Ir, Quebravel, Selecao, SemAtualizar, Titulo } from "../componentes/basicos";
import { Confirmar, Fechar, Fim, Janela } from "../componentes/Janela";
import { OssosDeVisitas } from "../componentes/Visitas";
import { contar, quando } from "../formato";
import { useConsulta, useEnvio, useNaTela } from "../ganchos";
import { t } from "../i18n";
import { fraseMudanca } from "../registro";

const PODE: Record<Papel, string> = {
  administrador: "Tudo: sites, usuários, certificados e configurações do sistema.",
  gestor: "Adiciona e muda os sites que você liberar. Não vê tokens nem usuários.",
  leitura: "Acompanha o painel e o tráfego dos sites que você liberar. Não muda nada.",
};
type Aberta = { nome: "convidar" } | { nome: "pessoa" | "convite"; id: number } | { nome: "link"; de: string; feito: LinkConvite };

export function Usuarios({ eu }: { eu: Conta }) {
  const pessoas = useConsulta<{ usuarios: Conta[] }>("/api/usuarios", 30_000);
  const convites = useConsulta<{ convites: ConviteFeito[] }>("/api/convites", 30_000);
  const sites = useConsulta<Sites>("/api/sites", 30_000);
  const [aberta, setAberta] = useState<Aberta | null>(null);
  const [mudancas, setMudancas] = useState(0);
  const erro = pessoas.erro ?? convites.erro ?? sites.erro;
  const recarregar = () => {
    pessoas.recarregar();
    convites.recarregar();
    sites.recarregar();
  };
  const fechar = () => setAberta(null);
  const mudou = () => {
    fechar();
    recarregar();
    setMudancas((n) => n + 1);
  };
  const comLink = (de: string) => (feito: LinkConvite) => {
    mudou();
    setAberta({ nome: "link", de, feito });
  };

  const carregou = pessoas.dados && convites.dados && sites.dados;
  if (!carregou && erro) return <FalhaDeCarga erro={erro} tentar={recarregar} />;
  const lista = pessoas.dados?.usuarios ?? [];
  const pendentes = convites.dados?.convites ?? [];
  const doSistema = sites.dados?.sites ?? [];
  const pessoa = aberta?.nome === "pessoa" ? lista.find((p) => p.id === aberta.id) : undefined;
  const convite = aberta?.nome === "convite" ? pendentes.find((c) => c.id === aberta.id) : undefined;
  const ultimoAdmin = lista.filter((p) => p.papel === "administrador" && p.ativo).length === 1;
  return (
    <>
      <div className="topo-tela">
        <div><Titulo aba={t("Usuários")}>{t("Usuários")}</Titulo><p className="fraco">{t("Quem cuida do ugleproxy com você.")}</p></div>
        {carregou && <button type="button" className="botao forte" onClick={() => setAberta({ nome: "convidar" })}>{t("Convidar pessoa")}</button>}
      </div>
      <SemAtualizar erro={erro} em={pessoas.em} />
      {!carregou && <><p className="so-leitor" role="status">{t("Carregando as pessoas.")}</p><div className="painel ossos altos" aria-hidden="true">{[1, 2, 3].map((i) => <div key={i} className="osso" />)}</div></>}
      {carregou && (
        <ul className="painel linhas">
          {lista.map((p) => <LinhaPessoa key={p.id} p={p} eu={p.id === eu.id} sites={doSistema} convite={pendentes.find((c) => c.usuario_id === p.id)} editar={() => setAberta({ nome: "pessoa", id: p.id })} />)}
          {pendentes.filter((c) => !c.usuario_id).map((c) => (
            <Linha key={`c${c.id}`} nome={c.nome} sub={t("ainda não entrou")} papel={c.papel} sites={sitesDe(c, doSistema)} acesso={<EstadoConvite c={c} />} editar={() => setAberta({ nome: "convite", id: c.id })} />
          ))}
        </ul>
      )}
      <section className="painel bloco" aria-labelledby="titulo-papeis">
        <div className="topo-painel"><h2 id="titulo-papeis">{t("O que cada papel pode fazer")}</h2></div>
        <dl className="papeis">{(Object.keys(PODE) as Papel[]).map((p) => <div key={p}><dt>{t(PAPEIS[p])}</dt><dd className="fraco">{t(PODE[p])}</dd></div>)}</dl>
      </section>
      <Registro key={mudancas} />
      {aberta?.nome === "convidar" && <Convidar sites={doSistema} fechar={fechar} pronto={comLink} />}
      {aberta?.nome === "link" && <LinkDoConvite de={aberta.de} feito={aberta.feito} fechar={fechar} />}
      {pessoa && <Pessoa key={pessoa.id} p={pessoa} eu={pessoa.id === eu.id} ultimo={ultimoAdmin && pessoa.papel === "administrador" && pessoa.ativo} sites={doSistema} convite={pendentes.find((c) => c.usuario_id === pessoa.id)}
        verConvite={(id) => setAberta({ nome: "convite", id })} fechar={fechar} mudou={mudou} pronto={comLink(pessoa.nome)} />}
      {convite && <Pendente key={convite.id} c={convite} fechar={fechar} mudou={mudou} pronto={comLink(convite.nome)} />}
    </>
  );
}

function sitesDe({ papel, sites }: { papel: Papel; sites: number[] }, todos: Site[]): string {
  if (papel === "administrador") return t("todos os sites");
  const nomes = todos.filter((s) => sites.includes(s.id)).map((s) => s.endereco);
  if (!nomes.length) return t("nenhum site liberado");
  return nomes.length > 2 ? contar(nomes.length, t("site liberado"), t("sites liberados")) : nomes.join(` ${t("e")} `);
}

const venceu = (c: ConviteFeito) => Date.parse(c.vence) < Date.now();
const EstadoConvite = ({ c }: { c: ConviteFeito }) => (
  <>
    <span className="marca alerta">{venceu(c) ? t("Convite vencido") : c.usuario_id ? t("Acesso redefinido") : t("Convite enviado")}</span>
    <small>{venceu(c) ? t("venceu") : t("vence")} {vence(c.vence)}</small>
  </>
);
/** O convite vale 2 dias: "amanhã" e "depois de amanhã" não dizem a hora em que ele para. */
const vence = (data: string) => {
  const q = quando(data);
  return /^\d/.test(q) ? t("em %s", q) : q;
};

function LinhaPessoa({ p, eu, sites, convite, editar }: { p: Conta; eu: boolean; sites: Site[]; convite?: ConviteFeito; editar: () => void }) {
  const entra = p.celular ? t("entra com senha e código") : t("entra só com a senha");
  return (
    <Linha nome={p.nome} sub={eu ? t("você") : p.usuario} papel={p.papel} sites={sitesDe(p, sites)} editar={editar} acesso={
      !p.ativo ? <><span className="marca neutra">{t("Desativada")}</span><small>{t("não consegue entrar")}</small></>
        : convite ? <EstadoConvite c={convite} />
        : <><span className="maiuscula">{p.ultimo_acesso ? quando(p.ultimo_acesso) : t("nunca entrou")}</span><small>{entra}</small></>
    } />
  );
}

const Linha = ({ nome, sub, papel, sites, acesso, editar }: { nome: string; sub: string; papel: Papel; sites: string; acesso: ReactNode; editar: () => void }) => (
  <li className="linha">
    <div><b><bdi>{nome}</bdi></b><small><bdi>{sub}</bdi></small></div>
    <div><b>{t(PAPEIS[papel])}</b><small>{sites}</small></div>
    <div>{acesso}</div>
    <button type="button" className="botao" aria-label={t("Editar %s", nome)} onClick={editar}>{t("Editar")}</button>
  </li>
);

/** Papel e sites, no convite e na edição. */
function Acesso({ papel, mudarPapel, escolhidos, mudarSites, sites, travado }: { papel: Papel; mudarPapel: (p: Papel) => void; escolhidos: number[]; mudarSites: (s: number[]) => void; sites: Site[]; travado?: boolean }) {
  const todos = sites.length > 0 && sites.every((s) => escolhidos.includes(s.id));
  return (
    <>
      <Selecao rotulo={t("Papel")} value={papel} disabled={travado} dica={t(PODE[papel].replace("você liberar", "forem liberados"))} onChange={(e) => mudarPapel(e.target.value as Papel)}>
        {(["gestor", "leitura", "administrador"] as const).map((p) => <option key={p} value={p}>{t(PAPEIS[p])}</option>)}
      </Selecao>
      {papel !== "administrador" && (
        <fieldset>
          <legend>{t("Sites liberados")}</legend>
          {sites.length > 1 && <label className="opcao"><input type="checkbox" checked={todos} onChange={() => mudarSites(todos ? [] : sites.map((s) => s.id))} /><span>{t("Todos os de hoje")}</span></label>}
          <div className="escolher">
            {sites.map((s) => (
              <label key={s.id} className="opcao">
                <input type="checkbox" checked={escolhidos.includes(s.id)} onChange={(e) => mudarSites(e.target.checked ? [...escolhidos, s.id] : escolhidos.filter((id) => id !== s.id))} />
                <span><bdi>{s.endereco}</bdi></span>
              </label>
            ))}
          </div>
          {!sites.length && <p className="dica">{t("Nenhum site ainda. Você libera depois, em Editar.")}</p>}
        </fieldset>
      )}
    </>
  );
}

function Convidar({ sites, fechar, pronto }: { sites: Site[]; fechar: () => void; pronto: (de: string) => (l: LinkConvite) => void }) {
  const [papel, setPapel] = useState<Papel>("gestor");
  const [escolhidos, setEscolhidos] = useState<number[]>([]);
  const [falta, setFalta] = useState("");
  const { ocupado, erro, enviar } = useEnvio();
  const criar = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const campo = campoDe(e.currentTarget, "nome");
    const nome = campo.value.trim();
    setFalta(nome ? "" : t("Digite o nome da pessoa."));
    if (!nome) return campo.focus();
    void enviar(() => pedir<LinkConvite>("POST", "/api/convites", { nome, papel, sites: papel === "administrador" ? [] : escolhidos }), pronto(nome));
  };
  return (
    // Presa durante o envio: o link só aparece uma vez.
    <Janela titulo={t("Convidar pessoa")} fechar={fechar} presa={ocupado}>
      <p className="abertura">{t("Você recebe um link para mandar a ela. A senha, só ela escolhe.")}</p>
      <form onSubmit={criar} noValidate>
        <Campo rotulo={t("Nome")} name="nome" autoComplete="off" autoCapitalize="words" maxLength={100} erro={falta} />
        <Acesso papel={papel} mudarPapel={setPapel} escolhidos={escolhidos} mudarSites={setEscolhidos} sites={sites} />
        <Fim erro={erro}><Fechar ocupado={ocupado} /><button className="botao forte" aria-disabled={ocupado}>{ocupado ? t("Criando") : t("Criar link")}</button></Fim>
      </form>
    </Janela>
  );
}

function LinkDoConvite({ de, feito, fechar }: { de: string; feito: LinkConvite; fechar: () => void }) {
  const texto = useRef<HTMLElement>(null);
  return (
    <Janela titulo={<>{t("Link para")} <bdi>{de}</bdi></>} fechar={fechar} perda={t("O link não aparece de novo. Se você não copiou, vai precisar renovar o convite.")}>
      <p className="abertura">{t("Copie e mande só para essa pessoa. Quem abrir primeiro cria o acesso.")}</p>
      <div className="link-convite"><code ref={texto}><Quebravel texto={feito.link} /></code><BotaoCopiar nome={t("Link")} valor={feito.link} alvo={texto} /></div>
      <p className="dica">{t("Vale até %s e serve uma vez. Este link não aparece de novo.", quando(feito.vence))}</p>
      <div className="rodape"><button type="button" className="botao forte" onClick={fechar}>{t("Já copiei")}</button></div>
    </Janela>
  );
}

type PropsPessoa = { p: Conta; eu: boolean; ultimo: boolean; sites: Site[]; convite?: ConviteFeito; verConvite: (id: number) => void; fechar: () => void; mudou: () => void; pronto: (l: LinkConvite) => void };

function Pessoa({ p, eu, ultimo, sites, convite, verConvite, fechar, mudou, pronto }: PropsPessoa) {
  const [papel, setPapel] = useState(p.papel);
  const [escolhidos, setEscolhidos] = useState(p.sites);
  const [modo, setModo] = useState<"" | "situacao" | "redefinir" | "remover">("");
  const { ocupado, erro, enviar } = useEnvio();
  // Um site removido com a janela aberta não pode ir no pedido.
  const validos = escolhidos.filter((id) => sites.some((s) => s.id === id));
  const gravar = (ativo: boolean, novoPapel = papel, novos = validos) => pedir("PUT", `/api/usuarios/${p.id}`, { papel: novoPapel, ativo, sites: novoPapel === "administrador" ? [] : novos });
  const nome = <bdi>{p.nome}</bdi>;
  const voltar = () => setModo("");
  const convitesDele = eu ? t("Os convites pendentes que você fez são cancelados.") : t("Os convites pendentes que a pessoa fez são cancelados.");
  if (modo === "situacao") {
    return (
      <Confirmar titulo={<Acao verbo={p.ativo ? t("Desativar") : t("Reativar")} pergunta>{nome}</Acao>} botao={p.ativo ? t("Desativar") : t("Reativar")} esperando={t("Salvando")} perigo={p.ativo} fechar={voltar} fazer={() => gravar(!p.ativo, p.papel, p.sites)} depois={mudou}>
        {eu ? t("Você sai do painel agora e só outro administrador pode reativar seu acesso. Os convites pendentes que você fez são cancelados. Os sites continuam no ar.") : p.ativo ? t("A pessoa sai do painel agora e não consegue entrar até ser reativada. Os convites pendentes que ela fez são cancelados. Os sites continuam no ar.") : t("A pessoa volta a entrar com a mesma senha, o mesmo papel e os mesmos sites.")}
      </Confirmar>
    );
  }
  if (modo === "redefinir") {
    return (
      <Confirmar titulo={<>{t("Redefinir o acesso de")} {nome}{interrogacao()}</>} botao={t("Redefinir acesso")} esperando={t("Redefinindo")} perigo presa fechar={voltar} fazer={() => pedir<LinkConvite>("POST", `/api/usuarios/${p.id}/redefinir`)} depois={pronto}>
        {t("Para quem perdeu a senha ou o celular. A pessoa sai do painel agora e só volta por um link novo, que você vai receber. Os convites pendentes que ela fez são cancelados. O papel e os sites não mudam.")}
      </Confirmar>
    );
  }
  if (modo === "remover") {
    return (
      <Confirmar titulo={<Acao verbo={t("Remover")} pergunta>{nome}</Acao>} botao={t("Remover pessoa")} esperando={t("Removendo")} perigo fechar={voltar} fazer={() => pedir("DELETE", `/api/usuarios/${p.id}`)} depois={mudou}>
        {eu ? t("Você sai do painel agora e não consegue mais entrar.") : t("A pessoa sai do painel agora e não consegue mais entrar.")} {t("Não dá para desfazer: para voltar, só com outro convite.")}{p.papel === "administrador" && ` ${convitesDele}`} {t("Os sites continuam no ar.")}
      </Confirmar>
    );
  }
  const igual = papel === p.papel && (papel === "administrador" || (validos.length === p.sites.length && validos.every((id) => p.sites.includes(id))));
  return (
    <Janela titulo={nome} fechar={fechar}>
      <p className="abertura"><bdi>{p.usuario}</bdi>. {p.ultimo_acesso ? t("Entrou %s.", vence(p.ultimo_acesso)) : t("Nunca entrou.")} {p.celular ? t("Usa o código no celular.") : t("Não usa o código no celular.")}</p>
      {ultimo && <Aviso tipo="alerta"><strong>{t("É a única pessoa administradora ativa.")}</strong> {t("Para mudar o papel, desativar ou remover, torne outra pessoa administradora antes.")}</Aviso>}
      <form onSubmit={(e) => { e.preventDefault(); if (igual) fechar(); else void enviar(() => gravar(p.ativo), mudou); }}>
        <Acesso papel={papel} mudarPapel={setPapel} escolhidos={validos} mudarSites={setEscolhidos} sites={sites} travado={ultimo} />
        {!igual && <p className="dica" role="status">{eu ? t("Ao salvar, você sai do painel e entra de novo com o papel novo.") : t("Ao salvar, a pessoa sai do painel e entra de novo com o que mudou.")}{p.papel === "administrador" && papel !== "administrador" && ` ${convitesDele}`}</p>}
        <Fim erro={erro}><Fechar>{ultimo ? t("Fechar") : t("Cancelar")}</Fechar>{!ultimo && <button className="botao forte" aria-disabled={ocupado}>{ocupado ? t("Salvando") : t("Salvar")}</button>}</Fim>
      </form>
      {(!ultimo || eu) && (
        <div className="outras">
          {eu && <Ir para="/configuracoes" className="link">{t("Trocar minha senha ou celular")}</Ir>}
          {convite && <button type="button" className="link" onClick={() => verConvite(convite.id)}>{t("Ver convite")}</button>}
          {!eu && p.ativo && !convite && <button type="button" className="link" onClick={() => setModo("redefinir")}>{t("Redefinir acesso")}</button>}
          {!ultimo && <button type="button" className="link" onClick={() => setModo("situacao")}>{p.ativo ? t("Desativar") : t("Reativar")}</button>}
          {!ultimo && <button type="button" className="link perigo" onClick={() => setModo("remover")}>{t("Remover pessoa")}</button>}
        </div>
      )}
    </Janela>
  );
}

function Pendente({ c, fechar, mudou, pronto }: { c: ConviteFeito; fechar: () => void; mudou: () => void; pronto: (l: LinkConvite) => void }) {
  const [cancelando, setCancelando] = useState(false);
  const { ocupado, erro, enviar } = useEnvio();
  if (cancelando) {
    return (
      <Confirmar titulo={<>{t("Cancelar o convite de")} <bdi>{c.nome}</bdi>{interrogacao()}</>} botao={t("Cancelar convite")} esperando={t("Cancelando")} perigo fechar={() => setCancelando(false)} fazer={() => pedir("DELETE", `/api/convites/${c.id}`)} depois={mudou}>
        {t("O link para de funcionar agora.")} {c.usuario_id ? t("A pessoa continua sem conseguir entrar até você redefinir o acesso dela de novo.") : t("Para chamar a pessoa depois, faça outro convite.")}
      </Confirmar>
    );
  }
  return (
    <Janela titulo={<>{t("Convite de")} <bdi>{c.nome}</bdi></>} fechar={fechar} presa={ocupado}>
      <p className="abertura">{venceu(c) ? t("Venceu %s: o link não funciona mais.", vence(c.vence)) : t("Enviado %s. Vence %s.", vence(c.criado), vence(c.vence))} {t("O link não pode ser mostrado de novo. Se a pessoa o perdeu, renove: um link novo sai por mais 2 dias e o anterior para de funcionar.")}</p>
      <Fim erro={erro}>
        <Fechar ocupado={ocupado}>{t("Fechar")}</Fechar>
        <button type="button" className="botao" onClick={() => !ocupado && setCancelando(true)}>{t("Cancelar convite")}</button>
        <button type="button" className="botao forte" aria-disabled={ocupado} onClick={() => enviar(() => pedir<LinkConvite>("POST", `/api/convites/${c.id}/renovar`), pronto)}>{ocupado ? t("Renovando") : t("Renovar convite")}</button>
      </Fim>
    </Janela>
  );
}

/** Uma nova montagem busca do começo: é assim que uma mudança feita aqui aparece. */
function Registro() {
  const [linhas, setLinhas] = useState<Mudanca[] | null>(null);
  const [proxima, setProxima] = useState(0);
  const [buscando, setBuscando] = useState(false);
  const [erro, setErro] = useState<ErroApi | null>(null);
  const naTela = useNaTela();
  const buscar = async (antes: number) => {
    setBuscando(true);
    setErro(null);
    try {
      const pagina = await pedir<Registros>("GET", antes ? `/api/registro?antes=${antes}` : "/api/registro");
      if (!naTela.current) return;
      setLinhas((atual) => (antes ? [...(atual ?? []), ...pagina.registro] : pagina.registro));
      setProxima(pagina.proxima);
    } catch (e) {
      setErro(e as ErroApi);
    }
    setBuscando(false);
  };
  useEffect(() => void buscar(0), []);
  return (
    <section className="painel bloco" aria-labelledby="titulo-registro">
      <div className="topo-painel"><h2 id="titulo-registro">{t("Quem mudou o quê")}</h2></div>
      {!linhas && !erro && <OssosDeVisitas quantos={4} />}
      {linhas?.length === 0 && <p className="sem-visitas">{t("As mudanças feitas no painel aparecem aqui.")}</p>}
      {!!linhas?.length && <ul className="visitas">{linhas.map((m) => <li key={m.id}><b><bdi><Quebravel texto={fraseMudanca(m)} /></bdi></b><small>{quando(m.quando)}</small></li>)}</ul>}
      <div className="fim-lista">
        <AvisoErro erro={erro} />
        {(!!proxima || (!linhas && erro)) && <button type="button" className="botao" aria-disabled={buscando} onClick={() => !buscando && buscar(proxima)}>{buscando ? t("Buscando") : linhas ? t("Ver mais antigas") : t("Tentar de novo")}</button>}
        {linhas && !proxima && linhas.length > 0 && <p className="dica">{t("O registro guarda as mudanças por 1 ano.")}</p>}
      </div>
    </section>
  );
}
