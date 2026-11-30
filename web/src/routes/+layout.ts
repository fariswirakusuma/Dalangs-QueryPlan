// A purely client-side app: the wasm worker and the agent runtime only exist in
// the browser, so prerendering the shell and skipping SSR is the honest choice.
export const prerender = true;
export const ssr = false;
