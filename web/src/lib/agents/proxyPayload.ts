// CloudFront OAC to a Lambda Function URL with AuthType AWS_IAM requires the
// viewer to send x-amz-content-sha256 for POST; CloudFront forwards it in the
// signed origin request. Only the default proxy gets it: an extra header on a
// third-party BYOK/MCP origin would break its CORS preflight.

/** Lowercase hex SHA-256 of the exact body bytes, via WebCrypto. */
export async function sha256Hex(body: string): Promise<string> {
	const subtle = globalThis.crypto?.subtle;
	if (!subtle) {
		throw new Error('WebCrypto SubtleCrypto is unavailable; cannot hash the proxy request body');
	}
	const digest = await subtle.digest('SHA-256', new TextEncoder().encode(body));
	let hex = '';
	for (const byte of new Uint8Array(digest)) hex += byte.toString(16).padStart(2, '0');
	return hex;
}
