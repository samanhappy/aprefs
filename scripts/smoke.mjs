import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

const { version } = JSON.parse(readFileSync('npm/package.json'));
const home = mkdtempSync(join(tmpdir(), 'aprefs-'));
const host = `${process.platform}-${process.arch}`;
const windows = process.platform === 'win32';
const env = {
  ...process.env,
  HOME: home,
  USERPROFILE: home,
  CODEX_HOME: join(home, '.codex'),
  CLAUDE_CONFIG_DIR: join(home, '.claude'),
  GEMINI_CLI_HOME: '',
  OPENCODE_CONFIG_DIR: '',
  XDG_CONFIG_HOME: '',
  OPENCODE_DISABLE_CLAUDE_CODE: '',
  OPENCODE_DISABLE_CLAUDE_CODE_PROMPT: '',
  COPILOT_HOME: '',
  DSH_HOME: '',
  DSH_AGENTS_HOME: '',
  QODER_CONFIG_DIR: '',
};
const opts = { cwd: home, env, encoding: 'utf8' };
const launcher = join(home, 'node_modules/aprefs/bin/aprefs.js');
const cli = (...args) => execFileSync(process.execPath, [launcher, ...args], opts);
try {
  const native = resolve(`dist/standalone-${host}${windows ? '.exe' : ''}`);
  assert.equal(execFileSync(native, ['--version'], opts).trim(), version);
  const missing = spawnSync(process.execPath, [resolve('npm/bin/aprefs.js'), '--version'], opts);
  const embedded = host === 'win32-arm64';
  assert.match(missing.stderr, embedded ? /ENOENT/ : /include=optional/);
  const packages = embedded ? ['aprefs'] : ['aprefs', `aprefs-${host}`];
  const tarballs = packages.map(name => resolve(`dist/${name}-${version}.tgz`));
  writeFileSync(join(home, 'package.json'), '{}');
  execFileSync('npm', ['install', '--offline', '--no-audit', '--no-fund', '--ignore-scripts', ...tarballs.map(p => windows ? `"${p}"` : p)], { ...opts, shell: windows, stdio: 'inherit' });
  assert.deepEqual(readFileSync(join(home, 'node_modules/aprefs/bin/standalone-win32-arm64.exe')),
    readFileSync(resolve('dist/standalone-win32-arm64.exe')));
  assert.equal(cli('--version').trim(), version);
  assert.match(cli('--help'), /Your agent preferences/);
  assert.match(cli('skills', '--help'), /update \[name\]/);
  assert.match(cli('skills', 'auto'), /Auto-update\s+off/);
  const src = join(home, 'my rules.md');
  writeFileSync(src, 'Be clear.');
  cli('apply', src, '--agent', 'codex', '--agent', 'antigravity', '--agent', 'gemini-cli', '--yes');
  const status = JSON.parse(cli('status', '--json'));
  assert.equal(status.Agents.length, 3);
  assert.ok(status.Agents.every(a => a.Action === 'in sync'));
  assert.equal(spawnSync(process.execPath, [launcher, 'unknown'], opts).status, 2);
  cli('uninstall', '--yes');
  console.log(`Verified standalone and local npm installation on ${host}`);
} finally {
  rmSync(home, { recursive: true, force: true });
}
