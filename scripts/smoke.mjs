import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

const { version } = JSON.parse(readFileSync('npm/package.json'));
const home = mkdtempSync(join(tmpdir(), 'aprefs-'));
const host = `${process.platform}-${process.arch}`;
const windows = process.platform === 'win32';
const env = { ...process.env, HOME: home, USERPROFILE: home, CODEX_HOME: join(home, '.codex'), CLAUDE_CONFIG_DIR: join(home, '.claude') };
const opts = { cwd: home, env, encoding: 'utf8' };
const launcher = join(home, 'node_modules/aprefs/bin/aprefs.js');
const cli = (...args) => execFileSync(process.execPath, [launcher, ...args], opts);
try {
  const native = resolve(`dist/standalone-${host}${windows ? '.exe' : ''}`);
  assert.equal(execFileSync(native, ['--version'], opts).trim(), version);
  const missing = spawnSync(process.execPath, [resolve('npm/bin/aprefs.js'), '--version'], opts);
  assert.match(missing.stderr, /include=optional/);
  const tarballs = ['aprefs', `aprefs-${host}`].map(name => resolve(`dist/${name}-${version}.tgz`));
  writeFileSync(join(home, 'package.json'), '{}');
  execFileSync('npm', ['install', '--offline', '--no-audit', '--no-fund', '--ignore-scripts', ...tarballs.map(p => windows ? `"${p}"` : p)], { ...opts, shell: windows, stdio: 'inherit' });
  assert.equal(cli('--version').trim(), version);
  assert.match(cli('--help'), /Your agent preferences/);
  const src = join(home, 'my rules.md');
  writeFileSync(src, 'Be clear.');
  cli('apply', src, '--agent', 'codex', '--yes');
  assert.equal(JSON.parse(cli('status', '--json')).Agents[0].Action, 'in sync');
  assert.equal(spawnSync(process.execPath, [launcher, 'unknown'], opts).status, 2);
  cli('uninstall', '--yes');
  console.log(`Verified standalone and local npm installation on ${host}`);
} finally {
  rmSync(home, { recursive: true, force: true });
}
