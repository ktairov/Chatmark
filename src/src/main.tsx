import React from "react";
import ReactDOM from "react-dom/client";
import { App } from "./App";
import "katex/dist/katex.min.css";
import "./theme.css";
import "./styles.css";
import "./toast.css";
import "./sidebar-menu.css";
import "./folder-drag.css";
import "./markdown.css";
import "./theme-controls.css";

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
