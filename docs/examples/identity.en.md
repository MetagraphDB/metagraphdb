# Master data

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](identity.md)

## Which billing account matches a CRM customer?

A customer record groups two system IDs. The query follows a CRM ID to its parent and reads the billing ID from that fragment. The mapping is supplied with the data.

### 1. Sample data

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run the write block once.

```text
WRITE {
  CREATE NODE AS customer SET customer_key = 'C-1';
  CREATE NODE AS crm SET origin = 'CRM', external_id = 'CRM-17';
  CREATE NODE AS billing SET origin = 'billing', external_id = 'B-92';
  CREATE NODE AS unrelated SET origin = 'billing', external_id = 'B-12';
  ADD (customer) >> (crm); ADD (customer) >> (billing);
  RETURN customer
}
```

### 2. Query

```text
FROM NODE AS n WHERE n.origin = 'CRM' AND n.external_id = 'CRM-17'
MATCH (n) << (customer) >> (account)
WHERE account.origin = 'billing'
RETURN account.external_id AS billing_id
```

### 3. Result

| billing_id |
| --- |
| B-92 |
