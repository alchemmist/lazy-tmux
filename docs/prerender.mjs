import { mkdir, readFile, writeFile } from 'node:fs/promises';
import { createServer } from 'vite';
const template = await readFile('dist/index.html', 'utf8');
const server = await createServer({ server: { middlewareMode: true }, appType: 'custom' });
try {
  const { paths, render } = await server.ssrLoadModule('/src/prerender.tsx');
  const head = template.match(/<head>([\s\S]*?)<\/head>/)[1];
  for (const path of paths) {
    await mkdir(`dist/${path}`, {recursive:true});
    await writeFile(`dist/${path}/index.html`, render('/' + path, head));
  }
} finally { await server.close(); }
