// Query state: the SQL in the editor plus the scenarios the visitor saved.
//
// A scenario is a label and a query string. Loading one replaces the editor
// text; saving one snapshots it. Nothing here talks to the Wasm worker.

export interface QueryScenario {
	label: string;
	sql: string;
}

export class QueryTabsStore {
	sql = $state('');
	scenarios = $state<QueryScenario[]>([]);

	/** New catalog, new example: never leave the previous query behind. */
	reset(sql: string): void {
		this.sql = sql;
		this.scenarios = [{ label: 'Example', sql }];
	}

	save(label?: string): void {
		const sql = this.sql.trim();
		if (!sql) return;
		const fallback = `Query ${this.scenarios.length + 1}`;
		const next = (label ?? fallback).trim() || fallback;
		this.scenarios = [...this.scenarios, { label: next, sql: this.sql }];
	}

	delete(index: number): void {
		this.scenarios = this.scenarios.filter((_, position) => position !== index);
	}

	load(index: number): void {
		const scenario = this.scenarios[index];
		if (scenario) this.sql = scenario.sql;
	}
}
