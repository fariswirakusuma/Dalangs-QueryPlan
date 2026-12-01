/// <reference types="vite/client" />

// Globals installed by vite.config.ts, web/static/wasm_exec.js, and the Go
// Wasm module itself. Only Go / dalangsCall exist inside the Web Worker.
declare global {
	var __WASM_BUILD_ID__: string;
	var Go: new () => {
		importObject: WebAssembly.Imports;
		run(instance: WebAssembly.Instance): Promise<void>;
	};
	var dalangsCall: (payload: string) => string;
}

export {};
