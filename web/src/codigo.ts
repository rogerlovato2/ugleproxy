/** Aceita o fragmento, o link inteiro ou só o código. Devolve "" quando não há código. */
export function lerCodigo(texto: string): string {
  const limpo = texto.trim();
  const codigo = limpo.includes("#") ? (/#codigo=(.*)$/.exec(limpo)?.[1] ?? "") : limpo;
  return /^[\w-]{8,200}$/.test(codigo) ? codigo : "";
}

/** O código do convite tem sempre 22 caracteres: com menos, o link foi cortado. */
export const lerConvite = (fragmento: string) => /^#convite=([\w-]{22})$/.exec(fragmento)?.[1] ?? "";

export type Link = { codigo: string; convite: string; cortado: boolean };

/** Lê o código da instalação ou do convite e tira o fragmento da barra de endereço, com ou sem código válido. */
export function tomarLink(): Link {
  const convite = lerConvite(location.hash);
  const link = { codigo: lerCodigo(location.hash || "#"), convite, cortado: !convite && location.hash.startsWith("#convite=") };
  if (location.href.includes("#")) history.replaceState(null, "", location.pathname);
  return link;
}
