# Мастер-данные

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](identity.en.md)

## Какому аккаунту в биллинге соответствует клиент CRM?

У мастер-записи клиента есть фрагмент с идентификаторами двух систем. По ключу CRM запрос находит общую запись и извлекает ключ биллинга. Соответствие задано при загрузке данных.

### 1. Данные

Выполните блок один раз в демобазе.

```text
WRITE {
  CREATE NODE AS customer SET customer_key = 'C-1';
  CREATE NODE AS crm SET origin = 'CRM', external_id = 'CRM-17';
  CREATE NODE AS billing SET origin = 'billing', external_id = 'B-92';
  CREATE NODE AS unrelated SET origin = 'billing', external_id = 'B-12';
  CREATE FRAGMENT FOR customer AS f_customer;
  ADD crm TO f_customer; ADD billing TO f_customer;
  RETURN customer
}
```

### 2. Запрос

```text
FROM NODE AS n WHERE n.origin = 'CRM' AND n.external_id = 'CRM-17'
MATCH FRAGMENT f CONTAINING n DIRECTLY
MATCH MEMBER NODE account IN FRAGMENT f
WHERE account.origin = 'billing'
RETURN account.external_id AS billing_id
```

### 3. Результат

| billing_id |
| --- |
| B-92 |
