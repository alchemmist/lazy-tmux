import { renderToString } from "react-dom/server";
import { StaticRouter, useRoutes } from "react-router-dom";
import { routes } from "./routes";

export const paths = routes[0].children!.map(route => route.path ?? "");

function Pages() {
  return useRoutes(routes);
}

// Rendering the document lets React hoist each route's title, canonical URL
// and meta tags into the head alongside Vite's production asset references.
export function render(path: string, head: string) {
  return "<!doctype html>" + renderToString(
    <html lang="en">
      <head dangerouslySetInnerHTML={{ __html: head }} />
      <body><div id="root"><StaticRouter location={path}><Pages /></StaticRouter></div></body>
    </html>,
  );
}
