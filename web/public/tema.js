// Arquivo separado e carregado antes de tudo: a política de conteúdo recusa script na
// página, e o tema escolhido precisa valer antes do primeiro desenho.
try {
  const tema = localStorage.getItem("tema");
  if (tema === "light" || tema === "dark") document.documentElement.dataset.tema = tema;
} catch {
  // Sem localStorage, vale o tema do sistema.
}
