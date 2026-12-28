#!/usr/bin/env node
'use strict';
const { spawn } = require('node:child_process');
const { optionalDependencies } = require('../package.json');
const name = `aprefs-${process.platform}-${process.arch}`;
const bundled = name === 'aprefs-win32-arm64';
if (!bundled && !optionalDependencies[name]) {
  console.error(`aprefs: unsupported platform ${process.platform}/${process.arch}`);
  process.exit(1);
}
let binary;
if (bundled) {
  binary = require('node:path').join(__dirname, 'standalone-win32-arm64.exe');
} else try {
  const pkg = require(`${name}/package.json`);
  if (pkg.version !== optionalDependencies[name] || pkg.name !== name) throw Error();
  binary = require.resolve(`${name}/bin/aprefs${process.platform === 'win32' ? '.exe' : ''}`);
} catch {
  console.error(`aprefs: missing or mismatched ${name}. Reinstall with npm install -g aprefs --include=optional.`);
  process.exit(1);
}
const child = spawn(binary, process.argv.slice(2), { stdio: 'inherit' });
const signals = ['SIGINT', 'SIGTERM', 'SIGHUP'];
for (const signal of signals) process.on(signal, () => child.kill(signal));
child.on('error', error => {
  console.error(`aprefs: ${error.message}`);
  process.exitCode = 1;
});
child.on('exit', (code, signal) => {
  if (signal) {
    process.removeAllListeners(signal);
    process.kill(process.pid, signal);
  } else process.exitCode = code;
});
