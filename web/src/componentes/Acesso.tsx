import { type FormEvent, type ReactNode, useState } from "react";
import type { ErroApi } from "../api";
import { faltaNaSenha } from "../formato";
import { t } from "../i18n";
import { AvisoErro, Campo } from "./basicos";

type Dados = { nome: string; usuario: string; senha: string };
type Props = { comNome?: boolean; usuario?: string; botao: string; esperando: string; voltar?: ReactNode; inicial?: ErroApi | null; enviar: (d: Dados) => Promise<void> };

/** Usuário e senha novos, no primeiro acesso e no convite. enviar trata o erro que muda de tela e repassa os outros. */
export function FormAcesso({ comNome, usuario: sugerido, botao, esperando, voltar, inicial = null, enviar }: Props) {
  const [ocupado, setOcupado] = useState(false);
  const [erros, setErros] = useState<{ nome?: string; usuario?: string; senha?: string; outra?: string }>({});
  const [erro, setErro] = useState<ErroApi | null>(inicial);

  const criar = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (ocupado) return;
    const campos = e.currentTarget.elements;
    const valor = (nome: string) => (campos.namedItem(nome) as HTMLInputElement | null)?.value ?? "";
    const [nome, usuario, senha] = [valor("nome"), valor("usuario"), valor("senha")];
    const curta = faltaNaSenha(senha);
    const novos = comNome && !nome.trim() ? { nome: t("Digite seu nome.") }
      : [...usuario.trim()].length < 3 ? { usuario: t("Escolha um usuário com 3 caracteres ou mais.") }
      : curta ? { senha: curta }
      : valor("outra") !== senha ? { outra: t("As duas senhas estão diferentes.") } : {};
    setErros(novos);
    setErro(null);
    const primeiro = Object.keys(novos)[0];
    if (primeiro) return (campos.namedItem(primeiro) as HTMLInputElement).focus();
    setOcupado(true);
    try {
      await enviar({ nome, usuario, senha });
    } catch (e) {
      setErro(e as ErroApi);
      setOcupado(false);
    }
  };

  return (
    <form onSubmit={criar} noValidate>
      {comNome && <Campo rotulo={t("Seu nome")} name="nome" autoComplete="name" autoCapitalize="words" erro={erros.nome} />}
      <Campo rotulo={t("Usuário")} name="usuario" autoComplete="username" defaultValue={sugerido} erro={erros.usuario} dica={t("Pode ser seu email. Você o digita para entrar.")} />
      <Campo rotulo={t("Crie uma senha")} name="senha" type="password" autoComplete="new-password" erro={erros.senha} dica={t("Pelo menos 12 caracteres. Uma frase comprida é fácil de lembrar.")} />
      <Campo rotulo={t("Repita a senha")} name="outra" type="password" autoComplete="new-password" erro={erros.outra} />
      <AvisoErro erro={erro} />
      <div className="rodape">{voltar}<button className="botao forte" aria-disabled={ocupado}>{ocupado ? esperando : botao}</button></div>
    </form>
  );
}
