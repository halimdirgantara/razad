// vite build replaces everything in web/build, including the .placeholder file
// that is tracked in git. Write it back with identical content so a finished
// build leaves `git status` clean instead of showing a deleted file.
import { mkdir, writeFile } from 'node:fs/promises';

const isi =
	'This file only exists so go:embed finds a non-empty web/build in a fresh clone.\n' +
	'Run `make web` (or `cd web && npm run build`) to produce the real UI.\n';

await mkdir('build', { recursive: true });
await writeFile('build/.placeholder', isi);
