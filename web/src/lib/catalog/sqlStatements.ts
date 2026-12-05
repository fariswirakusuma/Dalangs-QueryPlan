// Splits an editor script into the statements the workbench can run one at a
// time. The plan path analyzes one statement; the baseline batch grounds all of
// them. Comments are stripped so a script of only comments yields no statement.
// shortcut: no dollar-quoted strings or backslash escapes, upgrade if presets
// start shipping function bodies or MySQL strings with \' escapes.

const QUOTES = new Set(["'", '"', '`']);

export function splitStatements(sql: string): string[] {
	const out: string[] = [];
	let current = '';
	let depth = 0;
	let quote: string | null = null;

	for (let i = 0; i < sql.length; i++) {
		const char = sql[i];

		if (quote) {
			current += char;
			if (char === quote) {
				// A doubled quote is an escaped quote inside the string.
				if (sql[i + 1] === quote) current += sql[++i];
				else quote = null;
			}
			continue;
		}

		if (char === '-' && sql[i + 1] === '-') {
			while (i < sql.length && sql[i] !== '\n') i++;
			current += ' ';
			continue;
		}
		if (char === '/' && sql[i + 1] === '*') {
			i += 2;
			while (i < sql.length && !(sql[i] === '*' && sql[i + 1] === '/')) i++;
			i++;
			current += ' ';
			continue;
		}
		if (QUOTES.has(char)) {
			quote = char;
			current += char;
			continue;
		}
		if (char === '(') depth++;
		else if (char === ')') depth = Math.max(0, depth - 1);
		else if (char === ';' && depth === 0) {
			const statement = current.trim();
			if (statement) out.push(statement);
			current = '';
			continue;
		}
		current += char;
	}

	const last = current.trim();
	if (last) out.push(last);
	return out;
}
