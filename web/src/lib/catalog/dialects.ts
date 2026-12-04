// Human labels for the five supported engines plus the declared-only profiles.
export const DIALECT_LABELS: Record<string, string> = {
	postgres: 'PostgreSQL',
	mysql: 'MySQL (InnoDB)',
	duckdb: 'DuckDB (columnar)',
	sqlite: 'SQLite',
	tsql: 'SQL Server',
	clickhouse: 'ClickHouse',
	bigquery: 'BigQuery',
	snowflake: 'Snowflake'
};

export function dialectLabel(name: string): string {
	return DIALECT_LABELS[name] ?? (name ? name.toUpperCase() : 'unknown');
}
