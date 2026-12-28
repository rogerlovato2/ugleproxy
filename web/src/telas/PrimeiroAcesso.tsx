import { type FormEvent, useState } from "react";
import { type ErroApi, pedir } from "../api";
import { lerCodigo } from "../codigo";
import { FormAcesso } from "../componentes/Acesso";
import { AvisoErro, Campo, Titulo } from "../componentes/basicos";
import { t } from "../i18n";

type Props = { codigo: string; setCodigo: (c: string) => void; pronto: () => void };

export function PrimeiroAcesso({ codigo, setCodigo, pronto }: Props) {
  const [erro, setErro] = useState<ErroApi | null>(null);
  if (!codigo) return <FaltaCodigo erro={erro} usar={(c) => { setErro(null); setCodigo(c); }} />;
  return (
    <CriarSenha codigo={codigo} pronto={pronto} recusado={(e) => {
      // Só o código errado volta para o passo do código.
      setErro(e);
      setCodigo("");
    }} />
  );
}

function FaltaCodigo({ erro, usar }: { erro: ErroApi | null; usar: (codigo: string) => void }) {
  const [falta, setFalta] = useState("");
  const enviar = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const input = e.currentTarget.elements.namedItem("codigo") as HTMLInputElement;
    const codigo = lerCodigo(input.value);
    if (codigo) return usar(codigo);
    setFalta(t("Isso não parece o link nem o código. Copie de novo, inteiro."));
    input.focus();
  };
  return (
    <div className="assistente">
      <Titulo aba={t("Primeiro acesso")}>{t("Abra o link da instalação")}</Titulo>
      <p className="abertura">{t("No fim da instalação, o servidor mostrou um link que termina com um código de uso único. Ele prova que foi você quem instalou.")}</p>
      <AvisoErro erro={erro} />
      <form onSubmit={enviar} noValidate>
        <Campo rotulo={t("Link ou código")} name="codigo" type="password" autoComplete="off" erro={falta} dica={t("Cole aqui o link inteiro ou só a parte depois de #codigo=.")} />
        <div className="rodape"><button className="botao forte">{t("Continuar")}</button></div>
      </form>
    </div>
  );
}

function CriarSenha({ codigo, pronto, recusado }: { codigo: string; pronto: () => void; recusado: (e: ErroApi) => void }) {
  return (
    <div className="assistente">
      <Titulo aba={t("Primeiro acesso")}>{t("Crie sua conta")}</Titulo>
      <p className="abertura">{t("Com ela você entra no painel e cuida de tudo por aqui.")}</p>
      <FormAcesso comNome botao={t("Criar conta")} esperando={t("Criando")} enviar={async (dados) => {
        try {
          await pedir("POST", "/api/senha", { codigo, ...dados });
          pronto();
        } catch (e) {
          if ((e as ErroApi).status !== 403) throw e;
          recusado(e as ErroApi);
        }
      }} />
    </div>
  );
}
