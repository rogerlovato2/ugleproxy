import { type FormEvent, useState } from "react";
import { type Certificado, pedir, type Site, type TesteDestino, type Zona } from "../api";
import { atende, contar, dataLonga, frase } from "../formato";
import { useConferencia, useConsulta, useEnvio, useNaTela } from "../ganchos";
import { cobertura, Opcao } from "./AdicionarSite";
import { Aviso, AvisoErro, Campo, campoDe, Rodape } from "./basicos";
import { ResultadoDestino } from "./Destino";
import { Confirmar, Fechar, Janela } from "./Janela";
import { NOMES } from "../opcoes";
import { OpcoesAvancadas } from "./OpcoesAvancadas";

type Props = { site: Site; admin: boolean; fechar: () => void; mudou: () => void; verEtapas: () => void };
type Modo = "destino" | "certificado" | "opcoes" | "remover";

export function EditarSite(props: Props) {
  const [modo, setModo] = useState<Modo>("destino");
  const { site, fechar, mudou } = props;
  switch (modo) {
    case "destino": return <MudarDestino {...props} abrir={setModo} />;
    case "opcoes": return <OpcoesAvancadas site={site} fechar={fechar} mudou={mudou} />;
    case "certificado": return <TrocarCertificado {...props} />;
    case "remover": return (
      <Confirmar titulo={<>Remover <bdi>{site.endereco}</bdi>?</>} botao="Remover site" esperando="Removendo" perigo fechar={fechar} fazer={() => pedir("DELETE", `/api/sites/${site.id}`)} depois={mudou}>
        Quem abrir esse endereço não vai mais encontrar o site. O certificado dele é apagado, se nenhum outro site usar e se ele não foi cadastrado à mão. {site.destino.url && `O que roda em ${site.destino.url} não muda.`}
        {site.opcoes.length > 0 && <Aviso tipo="alerta"><strong>As opções avançadas dele se perdem: {site.opcoes.map((o) => NOMES[o]).join(", ")}.</strong> Se for publicar de novo, ligue tudo antes, em Proteger antes de publicar.</Aviso>}
      </Confirmar>
    );
  }
}

function MudarDestino({ site, admin, fechar, mudou, verEtapas, abrir }: Props & { abrir: (m: Modo) => void }) {
  const [destino, setDestino] = useState(site.destino.url);
  const [falta, setFalta] = useState("");
  const [conferindo, setConferindo] = useState(false);
  const envio = useEnvio();
  const naTela = useNaTela();
  const teste = useConferencia((d) => pedir<TesteDestino>("POST", "/api/destino/testar", { endereco: site.endereco, destino: d }));
  const ruim = teste.erro?.status === 422 ? frase(teste.erro.causa.erro) + " " + frase(teste.erro.causa.acao) : falta;
  const igual = destino.trim() === site.destino.url;
  const ocupado = conferindo || envio.ocupado;

  const salvar = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (ocupado) return;
    const input = campoDe(e.currentTarget, "destino");
    if (igual) return fechar();
    setFalta(destino.trim() ? "" : "Digite onde o site está rodando.");
    if (!destino.trim()) return input.focus();
    const viu = !!teste.r;
    setConferindo(true);
    const t = await teste.conferir(destino);
    if (!naTela.current) return;
    setConferindo(false);
    if (t.erro?.status === 422) input.focus();
    if (!t.r || (!t.r.ok && !viu)) return;
    const novo = t.r.destino;
    await envio.enviar(() => pedir("PUT", `/api/sites/${site.id}`, { destino: novo }), mudou);
  };

  return (
    <Janela titulo={<>Editar <bdi>{site.endereco}</bdi></>} fechar={fechar}>
      {!admin && site.opcoes.length > 0 && <Aviso tipo="ok">Este site tem opções avançadas ligadas: {site.opcoes.map((o) => NOMES[o]).join(", ")}. Só um administrador vê e muda. Trocar o destino não mexe nelas.</Aviso>}
      {!site.destino.url ? (
        <>
          <p className="abertura">Este site não envia para um destino principal: {site.opcoes.includes("pagina") ? "ele mostra uma página fixa" : "só abre os caminhos com regra"}. {admin ? "Para mudar isso, use Opções avançadas." : "Só um administrador muda isso."}</p>
          <div className="rodape"><Fechar>Fechar</Fechar></div>
        </>
      ) : <form onSubmit={salvar} noValidate>
        <Campo rotulo="Onde ele está rodando" name="destino" inputMode="url" autoComplete="off" readOnly={ocupado} value={destino} erro={ruim}
          dica={`IP e porta do servidor na sua rede. ${admin ? "Para trocar o endereço do site, remova e publique de novo." : "Para trocar o endereço do site, peça a um administrador."}`}
          onChange={(e) => { setDestino(e.target.value); setFalta(""); teste.limpar(); }}
          onBlur={() => { if (destino.trim() && !igual) void teste.conferir(destino); }} />
        <ResultadoDestino teste={teste} repetir={() => { teste.limpar(); void teste.conferir(destino); }} />
        <AvisoErro erro={envio.erro} />
        <Rodape>
          <Fechar />
          <button className="botao forte" aria-disabled={ocupado}>{ocupado ? "Salvando" : teste.r && !teste.r.ok ? "Salvar mesmo assim" : "Salvar destino"}</button>
        </Rodape>
      </form>}
      <div className="outras" onMouseDown={(e) => e.preventDefault()}>
        {admin && <button type="button" className="link" onClick={() => abrir("opcoes")}>Opções avançadas</button>}
        {admin && <button type="button" className="link" onClick={() => abrir("certificado")}>Trocar certificado</button>}
        <button type="button" className="link" onClick={verEtapas}>Ver etapas e DNS</button>
        {admin && <button type="button" className="link perigo" onClick={() => abrir("remover")}>Remover site</button>}
      </div>
    </Janela>
  );
}

/** Leva o site para outro certificado: um que já existe ou o de todos os subdomínios. */
function TrocarCertificado({ site, fechar, mudou }: Props) {
  const { dados, erro, recarregar } = useConsulta<{ certificados: Certificado[] }>("/api/certificados", 60_000);
  const zona = useConsulta<Zona>(`/api/zona?trocar=1&endereco=${encodeURIComponent(site.endereco)}`, 60_000);
  const [escolha, setEscolha] = useState("");
  const envio = useEnvio();
  const carregou = dados && (zona.dados || zona.erro);

  const atual = dados?.certificados.find((c) => c.id === site.certificado_id);
  const prontos = (dados?.certificados ?? []).filter((c) => c.id !== site.certificado_id && c.fim && Date.parse(c.fim) > Date.now() && atende(c.nomes, site.endereco));
  // Mesma regra do painel: no próprio domínio da conta, o asterisco vale para o que vem antes dele.
  const dominio = !zona.dados?.zona ? "" : zona.dados.zona === site.endereco ? site.endereco : site.endereco.split(".").slice(1).join(".");
  const temTodos = [atual, ...prontos].some((c) => c && c.origem !== "enviado" && c.nomes[0]!.startsWith("*.") && atende(c.nomes, site.endereco));
  const opcoes = [
    ...prontos.map((c) => ({ valor: String(c.id), titulo: c.nomes[0]!, texto: `Já existe${c.sites.length ? `, usado por ${contar(c.sites.length, "site", "sites")}` : " e nenhum site usa"}. Vale até ${dataLonga(c.fim!)}${c.origem === "enviado" ? " e não renova sozinho" : ""}.` })),
    ...(temTodos || !dominio ? [] : [{ valor: "todos", titulo: "Todos os subdomínios", texto: `Emite um novo. ${cobertura(["", dominio])}` }]),
  ];
  // Fixa a primeira ao abrir, porque a lista relida pode vir em outra ordem, e de novo se a escolhida sumir.
  if (carregou && opcoes[0] && !opcoes.some((o) => o.valor === escolha)) setEscolha(opcoes[0].valor);
  const trocar = (e: FormEvent) => {
    e.preventDefault();
    void envio.enviar(() => pedir("PUT", `/api/sites/${site.id}/certificado`, escolha === "todos" ? { certificado: "todos" } : { certificado_id: Number(escolha) }), mudou);
  };
  return (
    <Janela titulo={<>Trocar o certificado de <bdi>{site.endereco}</bdi></>} fechar={fechar}>
      <p className="abertura">{atual ? <>Hoje ele usa <b><bdi>{atual.nomes[0]}</bdi></b>. </> : ""}{site.pausado ? "O site segue em pausa." : "O site continua no ar durante a troca."}</p>
      {!carregou && !erro && <div className="osso baixo" role="status"><span className="so-leitor">Buscando os certificados</span></div>}
      {!dados && <AvisoErro erro={erro} />}
      {carregou && (
        <form onSubmit={trocar}>
          {opcoes.length > 0 ? (
            <fieldset>
              <legend>Certificado novo</legend>
              {opcoes.map((o) => <Opcao key={o.valor} nome="certificado" marcada={escolha === o.valor} escolher={() => setEscolha(o.valor)} titulo={o.titulo} texto={o.texto} />)}
            </fieldset>
          ) : !zona.dados?.sem_resposta && <Aviso tipo="ok">Nenhum outro certificado atende este endereço agora.</Aviso>}
          <div role="status">{zona.dados?.sem_resposta && <Aviso tipo="alerta"><strong>A Cloudflare não respondeu.</strong> Por isso a opção de emitir um certificado novo pode não aparecer aqui. <button type="button" className="link" onClick={zona.recarregar}>Perguntar de novo</button></Aviso>}</div>
          <AvisoErro erro={zona.erro} />
          <AvisoErro erro={envio.erro} />
          <div className="rodape"><Fechar />{opcoes.length > 0 && <button className="botao forte" aria-disabled={envio.ocupado}>{envio.ocupado ? "Pedindo" : "Trocar certificado"}</button>}</div>
        </form>
      )}
      {!carregou && <div className="rodape"><Fechar />{erro && <button type="button" className="botao forte" onClick={recarregar}>Tentar de novo</button>}</div>}
    </Janela>
  );
}
