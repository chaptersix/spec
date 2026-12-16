const { WASI } = require('node:wasi');
const fs = require('node:fs');
const wasi = new WASI({ version: 'preview1' });
const moduleBytes = fs.readFileSync('build/schedule.wasm');
const instance = new WebAssembly.Instance(new WebAssembly.Module(moduleBytes), wasi.getImportObject());
wasi.start(instance);
