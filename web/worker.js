importScripts("wasm_exec.js");
const go = new Go();
const ready = WebAssembly.instantiateStreaming(fetch("preview.wasm"), go.importObject)
  .then(({instance}) => { go.run(instance); });
onmessage = async ({data}) => {
  try {
    await ready;
    postMessage(JSON.parse(previewSchedule(data)));
  } catch (e) {
    postMessage({error: String(e)});
  }
};
