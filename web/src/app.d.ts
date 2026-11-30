/// <reference types="vite/client" />

// Globals installed by web/static/wasm_exec.js and the Go module itself. They
// only exist inside the Web Worker, never on the main thread.
declare global {
	var Go: new () => {
		importObject: WebAssembly.Imports;
		run(instance: WebAssembly.Instance): Promise<void>;
	};
	var dalangsCall: (payload: string) => string;
}

export {};
