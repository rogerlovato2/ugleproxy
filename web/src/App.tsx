import { type ReactNode, useCallback, useEffect, useEffectEvent, useRef, useState } from "react";
import { ErroApi, type Conta, type Inicio, pedir, type Trancado } from "./api";
import { type Link, tomarLink } from "./codigo";
import { AdicionarSite, type Rascunho } from "./componentes/AdicionarSite";
import { Aviso, FalhaDeCarga, TextoCausa } from "./componentes/basicos";
import { Idiomas, Logo, Menu, Temas } from "./componentes/Menu";
import { t, useIdioma } from "./i18n";
import { navegar, podeAbrir, telaDe, useCaminho } from "./rota";
import { Certificados } from "./telas/Certificados";
import { Configuracoes, SemAcesso } from "./telas/Configuracoes";
import { Convite, ConviteCortado } from "./telas/Convite";
import { Entrar } from "./telas/Entrar";
import { Painel } from "./telas/Painel";
import { PrimeiroAcesso } from "./telas/PrimeiroAcesso";
import { Sites } from "./telas/Sites";
import { Trafego } from "./telas/Trafego";
import { Usuarios } from "./telas/Usuarios";

const VAZIO: Rascunho = { endereco: "", destino: "" };
const SEM_LINK: Link = { codigo: "", convite: "", cortado: false };

export function App({ linkInicial }: { linkInicial: Link }) {
  useIdioma(); // Troca de idioma re-renderiza o painel inteiro.
  const [inicio, setInicio] = useState<Inicio | null>(null);
  const [conta, setConta] = useState<Conta | null>(null);
  const [erro, setErro] = useState<ErroApi | null>(null);
  const [naoSaiu, setNaoSaiu] = useState<ErroApi | null>(null);
  const [trancado, setTrancado] = useState<Trancado | null>(null);
  const [expirou, setExpirou] = useState(false);
  const [link, setLink] = useState(linkInicial);
  // Fica aqui para sobreviver à troca de tela e à sessão que termina no meio.
  const [rascunho, setRascunho] = useState(VAZIO);
  const [adicionando, setAdicionando] = useState(false);
  const [vez, setVez] = useState(0);
  const dono = useRef(0);
  const caminho = useCaminho();

  const carregar = useCallback(async () => {
    try {
      const i = await pedir<Inicio>("GET", "/api/inicio");
      const c = i.sessao ? await pedir<Conta>("GET", "/api/conta") : null;
      if (c) {
        // Quem entrou depois da sessão que terminou pode ser outra pessoa.
        if (dono.current !== c.id) {
          setRascunho(VAZIO);
          setAdicionando(false);
        }
        dono.current = c.id;
      }
      setErro(null);
      setConta(c);
      setInicio(i);
    } catch (e) {
      // No 401 o evento sessao-terminou já abre a entrada.
      if ((e as ErroApi).status !== 401) setErro(e as ErroApi);
    }
  }, []);
  useEffect(() => void carregar(), [carregar]);

  const terminou = useEffectEvent(() => {
    // Na entrada, o 401 é o tempo do código do celular que acabou: não havia sessão.
    if (conta) setExpirou(true);
    // Sem rascunho não há janela a retomar: o site já foi aceito e está na lista.
    if (!rascunho.endereco && !rascunho.destino && !rascunho.opcoes) setAdicionando(false);
    setConta(null);
    setErro(null);
    setInicio({ falta_senha: false, entrada: true, sessao: false });
  });
  useEffect(() => {
    const aoTerminar = () => terminou();
    // Link colado em uma aba que já está no painel: a página não recarrega.
    const outroLink = () => {
      const novo = tomarLink();
      if (novo.codigo || novo.convite || novo.cortado) setLink(novo);
      // A senha pode ter sido redefinida com esta aba já aberta.
      if (novo.codigo) void carregar();
    };
    addEventListener("sessao-terminou", aoTerminar);
    addEventListener("hashchange", outroLink);
    return () => {
      removeEventListener("sessao-terminou", aoTerminar);
      removeEventListener("hashchange", outroLink);
    };
  }, [carregar]);

  const entrou = () => {
    // Só quem teve a sessão interrompida volta para onde estava.
    if (!expirou) navegar("/", true);
    setExpirou(false);
    setLink(SEM_LINK);
    // Quem entrou agora pode ser outra pessoa, com outro papel.
    setInicio(null);
    void carregar();
  };
  const sair = async () => {
    // Sem contato com o painel a sessão continua aberta: melhor avisar que fingir que saiu.
    setNaoSaiu(null);
    try {
      await pedir("POST", "/api/sair");
    } catch (e) {
      if ((e as ErroApi).status !== 401) return setNaoSaiu(e as ErroApi);
    }
    navegar("/", true);
    setRascunho(VAZIO);
    setAdicionando(false);
    setExpirou(false);
    setConta(null);
    setInicio({ falta_senha: false, entrada: true, sessao: false });
  };

  // A resposta pode chegar depois de a pessoa fechar e começar outro site: só o rascunho aceito sai.
  const publicado = (naJanela: boolean) => {
    setRascunho((atual) => (atual === rascunho ? VAZIO : atual));
    setVez((v) => v + 1);
    // Ao fechar o andamento, a lista atrás mostra o site.
    if (naJanela) navegar("/sites");
  };

  // Antes de tudo: daqui nenhuma tela conversa mais com o painel.
  if (trancado) return <Fora><SemAcesso lista={trancado} voltou={() => { setTrancado(null); void carregar(); }} /></Fora>;
  if (link.convite) {
    return (
      <Fora>
        <Convite key={link.convite} convite={link.convite} desistir={() => setLink(SEM_LINK)} pronto={() => { navegar("/", true); entrou(); }} />
      </Fora>
    );
  }
  if (link.cortado) return <Fora><ConviteCortado desistir={() => setLink(SEM_LINK)} /></Fora>;
  // Com o painel aberto, uma releitura que falha não tira da tela o que a pessoa está vendo.
  if (erro && !(conta && inicio)) return <Fora><FalhaDeCarga erro={erro} tentar={carregar} /></Fora>;
  if (!inicio) return <main className="abrindo"><p className="so-leitor" role="status">{t("Abrindo o painel")}</p></main>;
  if (!conta) {
    // Com o administrador sem senha, as outras pessoas continuam entrando: só o código leva ao primeiro acesso.
    const primeiro = inicio.falta_senha && (link.codigo || !inicio.entrada);
    return <Fora>{primeiro ? <PrimeiroAcesso codigo={link.codigo} setCodigo={(codigo) => setLink({ ...SEM_LINK, codigo })} pronto={entrou} /> : <Entrar expirou={expirou} pronto={entrou} />}</Fora>;
  }

  const { papel } = conta;
  const pedida = telaDe(caminho);
  const tela = podeAbrir(papel, pedida) ? pedida : "painel";
  const admin = papel === "administrador";
  const adicionar = () => setAdicionando(true);
  const telas = {
    painel: () => <Painel conta={conta} adicionar={adicionar} />,
    sites: () => <Sites admin={admin} adicionar={adicionar} vez={vez} />,
    trafego: () => <Trafego />,
    usuarios: () => <Usuarios eu={conta} />,
    certificados: () => <Certificados />,
    configuracoes: () => <Configuracoes conta={conta} mudouConta={carregar} trancou={setTrancado} />,
  };
  return (
    <div className="app">
      <Menu conta={conta} tela={tela} sair={sair} />
      <main>
        <div role="alert">{naoSaiu && <Aviso tipo="erro"><strong>{t("Você ainda não saiu.")}</strong> <TextoCausa causa={naoSaiu.causa} /></Aviso>}</div>
        <div role="alert">{erro && <Aviso tipo="alerta"><strong>{t("Esta tela pode estar com os seus dados antigos.")}</strong> <TextoCausa causa={erro.causa} /> <button type="button" className="link" onClick={carregar}>{t("Tentar de novo")}</button></Aviso>}</div>
        {telas[tela]()}
      </main>
      {adicionando && papel !== "leitura" && <AdicionarSite admin={admin} rascunho={rascunho} mudar={setRascunho} publicado={publicado} fechar={() => setAdicionando(false)} />}
    </div>
  );
}

/** Telas de quem ainda não entrou. */
const Fora = ({ children }: { children: ReactNode }) => (
  <div className="fora">
    <header><Logo /><div className="ajustes"><Idiomas /><Temas /></div></header>
    <main>{children}</main>
  </div>
);
