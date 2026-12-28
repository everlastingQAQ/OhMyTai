// Compile src/ to dist/ with tsc and copy the static files. No bundler.
import { execFileSync } from 'node:child_process';
import { copyFileSync, cpSync, mkdirSync, rmSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const dist = join(root, 'dist');
const tsc = createRequire(import.meta.url).resolve('typescript/bin/tsc');

rmSync(dist, { recursive: true, force: true });
mkdirSync(dist, { recursive: true });
execFileSync(process.execPath, [tsc, '-p', join(root, 'tsconfig.build.json')], { stdio: 'inherit' });
copyFileSync(join(root, 'index.html'), join(dist, 'index.html'));
copyFileSync(join(root, 'desktop.html'), join(dist, 'desktop.html'));
copyFileSync(join(root, 'flyout.html'), join(dist, 'flyout.html'));
copyFileSync(join(root, 'src', 'styles.css'), join(dist, 'styles.css'));
for (const dir of ['fonts', 'sky']) cpSync(join(root, 'src', dir), join(dist, dir), { recursive: true });
for (const css of ['desktop.css', 'edits.css', 'suggest.css', 'language.css', 'flyout.css']) copyFileSync(join(root, 'src', 'desktop', css), join(dist, 'desktop', css));
console.log('built', dist);
