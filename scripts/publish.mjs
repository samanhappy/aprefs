import { execFileSync, spawnSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

process.chdir(fileURLToPath(new URL('..', import.meta.url)));

const args = process.argv.slice(2);
const dryRun = args.includes('--dry-run');
const provenance = args.includes('--provenance');
let distTag = '';
for (let i = 0; i < args.length; i++) {
  if (args[i] === '--tag') {
    distTag = args[i + 1] ?? '';
    i++;
  }
}

const pkg = JSON.parse(readFileSync('npm/package.json', 'utf8'));
const version = pkg.version;
const tag = distTag || (version.includes('-') ? 'next' : 'latest');

const platformPackages = Object.keys(pkg.optionalDependencies ?? {});
const publishOrder = [...platformPackages, pkg.name];
const isWin = process.platform === 'win32';

function isPublished(name, ver) {
  const res = spawnSync('npm', ['view', `${name}@${ver}`, 'version', '--silent'], {
    encoding: 'utf8',
    shell: isWin,
  });
  return res.status === 0 && res.stdout.trim() === ver;
}

for (const name of publishOrder) {
  const tarball = resolve('dist', `${name}-${version}.tgz`);
  if (!existsSync(tarball)) {
    throw new Error(`Missing tarball: ${tarball}. Run "node scripts/package.mjs" first.`);
  }
}

for (const name of publishOrder) {
  const tarball = resolve('dist', `${name}-${version}.tgz`);
  if (!dryRun && isPublished(name, version)) {
    console.log(`Skipping ${name}@${version} (already published on npm)`);
    continue;
  }

  const npmArgs = ['publish', tarball, '--access', 'public', '--tag', tag];
  if (provenance) npmArgs.push('--provenance');
  if (dryRun) npmArgs.push('--dry-run');

  console.log(`Publishing ${name}@${version} (tag=${tag}${dryRun ? ', dry-run' : ''})...`);
  execFileSync('npm', npmArgs, { stdio: 'inherit', shell: isWin });
}

console.log(`${dryRun ? 'Dry-run verified' : 'Published'} ${publishOrder.length} packages for aprefs@${version}`);
