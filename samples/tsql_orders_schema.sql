CREATE TABLE [customers] (
  [customer_id] BIGINT IDENTITY(1,1) NOT NULL PRIMARY KEY CLUSTERED,
  [customer_name] NVARCHAR(120) NOT NULL,
  [region] NVARCHAR(40) NOT NULL
);

CREATE TABLE [orders] (
  [order_id] BIGINT IDENTITY(1,1) NOT NULL PRIMARY KEY CLUSTERED,
  [customer_id] BIGINT NOT NULL,
  [order_date] DATETIME2 NOT NULL,
  [status] NVARCHAR(20) NOT NULL,
  [total_cents] BIGINT NOT NULL,
  CONSTRAINT [fk_orders_customer] FOREIGN KEY ([customer_id]) REFERENCES [customers] ([customer_id])
);
