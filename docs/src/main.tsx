import { createRoot, hydrateRoot } from "react-dom/client";
import { BrowserRouter, useRoutes } from "react-router-dom";
import { routes } from "./routes";
import "@gravity-ui/uikit/styles/styles.css";
import "./styles.css";
function Pages() { return useRoutes(routes); }
const root = document.getElementById("root")!;
const app = <BrowserRouter><Pages /></BrowserRouter>;
if (root.hasChildNodes()) hydrateRoot(root, app); else createRoot(root).render(app);
