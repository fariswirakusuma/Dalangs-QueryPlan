SELECT region, channel, COUNT(*) AS events, SUM(amount_cents) AS gross
FROM fact_events
WHERE status = 'paid'
  AND event_ts >= '2026-01-01'
GROUP BY region, channel;
