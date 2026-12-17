// OAuth 2.1 redirect target for the MCP sign-in popup. The authorization code
// is handed to the opener via a same-origin postMessage, then stripped from
// the address bar so it does not linger in history.
(() => {
	const params = new URLSearchParams(window.location.search);
	const payload = {
		type: 'dalangs-mcp-oauth',
		code: params.get('code'),
		state: params.get('state'),
		error: params.get('error'),
		errorDescription: params.get('error_description')
	};
	try {
		window.history.replaceState(null, '', window.location.pathname);
	} catch {
		// Never post cross-origin if history rewriting is unavailable.
	}
	if (window.opener) {
		window.opener.postMessage(payload, window.location.origin);
	}
	const status = document.getElementById('status');
	if (status) status.textContent = 'You can close this window.';
	window.close();
})();
