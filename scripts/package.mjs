import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdirSync, readFileSync, writeFileSync, copyFileSync, chmodSync, rmSync } from 'node:fs';
import { resolve, join } from 'node:path';
import { fileURLToPath } from 'node:url';

process.chdir(fileURLToPath(new URL('..', import.meta.url)));
const pkg = JSON.parse(readFileSync('npm/package.json'));
const goVersion = readFileSync('internal/app/cli.go', 'utf8').match(/const Version = "([^"]+)"/)?.[1];
if (goVersion !== pkg.version) throw Error(`Go Version (${goVersion}) must match npm version (${pkg.version})`);
const out = resolve('dist');
rmSync(out, { recursive: true, force: true });
mkdirSync(out, { recursive: true });
const hashes = [];
function checksum(name) {
  const hash = createHash('sha256').update(readFileSync(join(out, name))).digest('hex');
  hashes.push(`${hash}  ${name}`);
}
function pack(dir) {
  const args = ['pack', '--ignore-scripts', '--silent', '--pack-destination', out];
  const name = execFileSync('npm', args, { cwd: dir, shell: process.platform === 'win32', encoding: 'utf8' }).trim();
  checksum(name);
}
for (const [name, version] of Object.entries(pkg.optionalDependencies)) {
  if (version !== pkg.version) throw Error('Package versions must match');
  const [, os, cpu] = name.split('-');
  if (process.argv.includes('--host') && (os !== process.platform || cpu !== process.arch)) continue;
  const dir = join(out, name);
  mkdirSync(join(dir, 'bin'), { recursive: true });
  const ext = os === 'win32' ? '.exe' : '';
  const binary = join(dir, 'bin', `aprefs${ext}`);
  const env = { ...process.env, GOOS: os === 'win32' ? 'windows' : os,
    GOARCH: cpu === 'x64' ? 'amd64' : cpu, CGO_ENABLED: '0' };
  execFileSync('go', ['build', '-trimpath', '-buildvcs=false', '-ldflags=-s -w -buildid=', '-o', binary, './cmd/aprefs'], { env, stdio: 'inherit' });
  chmodSync(binary, 0o755);
  const standalone = `${name}${ext}`.replace(/^aprefs-/, 'standalone-');
  copyFileSync(binary, join(out, standalone));
  checksum(standalone);
  writeFileSync(join(dir, 'package.json'), JSON.stringify({ name, version, os: [os], cpu: [cpu], license: pkg.license, repository: pkg.repository, files: ['bin'] }, null, 2));
  copyFileSync('LICENSE', join(dir, 'LICENSE'));
  pack(dir);
}
const main = join(out, 'aprefs');
mkdirSync(join(main, 'bin'), { recursive: true });
for (const path of ['LICENSE', 'README.md', 'npm/package.json', 'npm/bin/aprefs.js']) copyFileSync(path, join(main, path.replace(/^npm\//, '')));
chmodSync(join(main, 'bin/aprefs.js'), 0o755);
pack(main);
writeFileSync(join(out, 'SHA256SUMS'), hashes.sort().join('\n') + '\n');
console.log(`Built ${hashes.length} artifacts in ${out}`);
