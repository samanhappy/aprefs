import { readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

process.chdir(fileURLToPath(new URL('..', import.meta.url)));

const SEMVER_RE = /^\d+\.\d+\.\d+(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$/;
const CLI_PATH = 'internal/app/cli.go';
const PKG_PATH = 'npm/package.json';
const VERSION_LINE_RE = /const Version = "([^"]+)"/;

function usage() {
  console.error('Usage: node scripts/bump-version.mjs [--check] <version>');
  process.exit(2);
}

const args = process.argv.slice(2);
const checkOnly = args.includes('--check');
const positional = args.filter(arg => arg !== '--check');
if (positional.length !== 1) usage();

const target = positional[0].replace(/^v/, '');
if (!SEMVER_RE.test(target)) {
  console.error(`Invalid semver version: ${positional[0]}`);
  process.exit(2);
}

const cliSource = readFileSync(CLI_PATH, 'utf8');
const cliMatch = cliSource.match(VERSION_LINE_RE);
if (!cliMatch) {
  console.error(`Could not find Version constant in ${CLI_PATH}`);
  process.exit(1);
}

const pkg = JSON.parse(readFileSync(PKG_PATH, 'utf8'));
const optDeps = pkg.optionalDependencies ?? {};

if (checkOnly) {
  const mismatches = [];
  if (cliMatch[1] !== target) mismatches.push(`${CLI_PATH} (${cliMatch[1]})`);
  if (pkg.version !== target) mismatches.push(`${PKG_PATH}#version (${pkg.version})`);
  for (const [name, version] of Object.entries(optDeps)) {
    if (version !== target) mismatches.push(`${PKG_PATH}#optionalDependencies.${name} (${version})`);
  }
  if (mismatches.length > 0) {
    console.error(`Version mismatch for ${target}:\n- ${mismatches.join('\n- ')}`);
    process.exit(1);
  }
  console.log(`All version declarations match ${target}`);
  process.exit(0);
}

const nextCliSource = cliSource.replace(VERSION_LINE_RE, `const Version = "${target}"`);
writeFileSync(CLI_PATH, nextCliSource);

pkg.version = target;
for (const name of Object.keys(optDeps)) {
  optDeps[name] = target;
}
writeFileSync(PKG_PATH, JSON.stringify(pkg, null, 2) + '\n');

console.log(`Updated ${CLI_PATH} and ${PKG_PATH} (${Object.keys(optDeps).length} platform packages) to ${target}`);
