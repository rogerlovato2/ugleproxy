import { type FormEvent, useState } from "react";
import { type Entrada, type ErroApi, pedir } from "../api";
import { AvisoErro, Campo, Titulo } from "../componentes/basicos";
import { t } from "../i18n";

export function Entrar({ expirou, pronto }: { expirou: boolean; pronto: () => void }) {
  const [ocupado, setOcupado] = useState(false);
  const [falta, setFalta] = useState<{ usuario?: string; senha?: string }>({});
  const [erro, setErro] = useState<ErroApi | null>(null);
  const [faltaCodigo, setFaltaCodigo] = useState(false);

  const entrar = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (ocupado) return;
    const campos = e.currentTarget.elements;
    const usuario = campos.namedItem("usuario") as HTMLInputElement;
    const senha = campos.namedItem("senha") as HTMLInputElement;
    setErro(null);
    setFalta({ usuario: usuario.value.trim() ? undefined : t("Digite o usuário."), senha: senha.value ? undefined : t("Digite a senha.") });
    if (!usuario.value.trim()) return usuario.focus();
    if (!senha.value) return senha.focus();
    setOcupado(true);
    try {
      const r = await pedir<Entrada>("POST", "/api/entrar", { usuario: usuario.value, senha: senha.value });
      if (!r.falta_codigo) return pronto();
      setOcupado(false);
      setFaltaCodigo(true);
    } catch (e) {
      setErro(e as ErroApi);
      setOcupado(false);
      senha.select();
    }
  };

  if (faltaCodigo) return <CodigoDoCelular pronto={pronto} voltar={(e) => { setErro(e); setFaltaCodigo(false); }} />;
  return (
    <div className="assistente">
      <Titulo aba={t("Entrar")}>{expirou ? t("Entre de novo para continuar") : t("Entrar no painel")}</Titulo>
      <p className="abertura">{expirou ? t("Sua sessão terminou: depois de entrar, você volta para onde estava.") : t("Digite seu usuário e sua senha.")}</p>
      <form onSubmit={entrar} noValidate>
        <Campo rotulo={t("Usuário")} name="usuario" autoComplete="username" erro={falta.usuario} />
        <Campo rotulo={t("Senha")} name="senha" type="password" autoComplete="current-password" erro={falta.senha} />
        <AvisoErro erro={erro} />
        <div className="rodape"><button className="botao forte" aria-disabled={ocupado}>{ocupado ? t("Entrando") : t("Entrar")}</button></div>
      </form>
      <details className="guia">
        <summary>{t("Esqueci a senha")}</summary>
        <p>{t("Quem tem acesso ao servidor pode trocar a do primeiro administrador. Lá, o comando")} <code>ugleproxy redefinir-senha</code> {t("apaga a senha e o código no celular dele e mostra um código. Para criar outra, abra o endereço do painel com")} <code>#codigo=CODIGO</code> {t("no fim, com o código mostrado no lugar de CODIGO. Seus sites continuam no ar.")}</p>
      </details>
    </div>
  );
}

function CodigoDoCelular({ pronto, voltar }: { pronto: () => void; voltar: (erro: ErroApi | null) => void }) {
  const [ocupado, setOcupado] = useState(false);
  const [falta, setFalta] = useState("");
  const [erro, setErro] = useState<ErroApi | null>(null);

  const enviar = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (ocupado) return;
    const codigo = e.currentTarget.elements.namedItem("codigo") as HTMLInputElement;
    setErro(null);
    setFalta(codigo.value.trim() ? "" : t("Digite o código."));
    if (!codigo.value.trim()) return codigo.focus();
    setOcupado(true);
    try {
      await pedir("POST", "/api/entrar/codigo", { codigo: codigo.value });
      pronto();
    } catch (e) {
      const falha = e as ErroApi;
      if (falha.status === 401) return voltar(falha);
      setErro(falha);
      setOcupado(false);
      codigo.select();
    }
  };

  return (
    <div className="assistente">
      <Titulo aba={t("Entrar")}>{t("Digite o código do celular")}</Titulo>
      <p className="abertura">{t("Abra o aplicativo de códigos no celular e digite os 6 números do ugleproxy.")}</p>
      <form onSubmit={enviar} noValidate>
        <Campo rotulo={t("Código")} name="codigo" autoComplete="one-time-code" erro={falta} dica={t("Sem o celular, use um dos seus códigos de recuperação.")} />
        <AvisoErro erro={erro} />
        <div className="rodape">
          <button type="button" className="botao quieto" onClick={() => voltar(null)}>{t("Voltar")}</button>
          <button className="botao forte" aria-disabled={ocupado}>{ocupado ? t("Entrando") : t("Entrar")}</button>
        </div>
      </form>
    </div>
  );
}
