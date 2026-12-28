import "@fontsource-variable/figtree/wght.css";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { tomarLink } from "./codigo";
import "./estilo.css";

// Antes de desenhar: o código da instalação ou do convite sai da barra de endereço na hora.
const link = tomarLink();

createRoot(document.getElementById("raiz")!).render(<App linkInicial={link} />);
