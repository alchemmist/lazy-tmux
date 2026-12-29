"""Offline checks for the wiki's inline-link and ATX-heading conventions."""

import re
import tempfile
import unittest
from pathlib import Path
from urllib.parse import unquote, urlsplit


ROUTER = Path('docs/README.md')
ENTRY = Path('AGENTS.md')
REQUIRED = {ENTRY, ROUTER, Path('docs/entities.md'), Path('docs/symptoms.md'),
            Path('docs/maintenance.md')}


def prose(path):
    fence = None
    for number, line in enumerate(path.read_text(encoding='utf-8').splitlines(), 1):
        marker = re.match(r'^\s*(`{3,}|~{3,})', line)
        if fence:
            if line.strip().startswith(fence) and not line.strip().strip(fence[0]):
                fence = None
        elif marker:
            fence = marker[1]
        else:
            yield number, line


def anchors(lines):
    for _, line in lines:
        match = re.match(r'^#{1,6}\s+(.+)', line)
        if match:
            yield re.sub(r'[^\w -]', '', match[1].strip().lower()).replace(' ', '-')


def check(root):
    root = root.resolve()
    pages = {p.relative_to(root): list(prose(p)) for p in (root / 'docs').glob('*.md')}
    if (root / ENTRY).is_file():
        pages[ENTRY] = list(prose(root / ENTRY))
    errors = [f'missing {p}' for p in sorted(REQUIRED - pages.keys())]
    links = {page: set() for page in pages}
    for page, lines in sorted(pages.items()):
        for number, line in lines:
            text = re.sub(r'`[^`]*`', '', line)
            for raw in re.findall(r'\]\(([^\s()]+)\)', text):
                url = urlsplit(raw)
                if url.scheme or url.netloc:
                    continue
                path = root / page
                if url.path:
                    path = (path.parent / unquote(url.path)).resolve()
                if not path.is_relative_to(root) or not path.exists():
                    errors.append(f'{page}:{number}: missing or outside repository: {raw}')
                    continue
                target = path.relative_to(root)
                if target in pages:
                    links[page].add(target)
                    if url.fragment and unquote(url.fragment) not in anchors(pages[target]):
                        errors.append(f'{page}:{number}: unknown anchor: {raw}')
    if ROUTER not in links.get(ENTRY, set()):
        errors.append('AGENTS.md must link to docs/README.md')
    reached = {ENTRY}
    pending = [ROUTER]
    while pending:
        page = pending.pop()
        if page not in reached:
            reached.add(page)
            pending.extend(links.get(page, ()))
    errors.extend(f'unreachable: {p}' for p in sorted(pages.keys() - reached))
    return errors


class WikiTest(unittest.TestCase):
    def test_repository(self):
        errors = check(Path(__file__).resolve().parents[1])
        self.assertFalse(errors, '\n'.join(errors))

    def test_fixtures(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            self.assertIn('missing AGENTS.md', check(root))
            (root / 'docs').mkdir()
            (root / ENTRY).write_text('[wiki](docs/README.md)')
            (root / ROUTER).write_text('[names](entities.md#by-name) [errors](symptoms.md)')
            (root / 'docs/entities.md').write_text('# By name\n[policy](maintenance.md)')
            (root / 'docs/maintenance.md').write_text('[router](README.md)')
            (root / 'docs/symptoms.md').write_text(
                '[external](https://example.org) `[skip](bad)`\n```sh\n[skip](bad)\n```')
            self.assertEqual(check(root), [])
            (root / 'docs/entities.md').write_text('[source](../absent.go)')
            self.assertEqual(check(root), [
                'docs/README.md:1: unknown anchor: entities.md#by-name',
                'docs/entities.md:1: missing or outside repository: ../absent.go',
                'unreachable: docs/maintenance.md',
            ])


if __name__ == '__main__':
    unittest.main()
