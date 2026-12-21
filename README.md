# Wallet API

GraphQL wallet service written in Go 1.27.5. It uses PostgreSQL for durable ledger
data and runs two service replicas behind nginx.

## Validation

GitHub Actions verifies committed Go dependencies, runs `go vet`, race-enabled
Go tests, builds the service, scans for known vulnerabilities with `govulncheck`,
and runs GraphQL query and transaction smoke tests against Docker Compose.
The dependency upgrade includes pgx v5.9.2 and golang.org/x/text v0.41.0.

## Run

```bash
docker compose up --build
```

The API is available at `http://localhost:3000/graphql`. Database migrations
and sample data are applied automatically on startup. Each migration runs
under a PostgreSQL advisory lock, so concurrent replica startup is safe.

## Query balances

```graphql
query {
  user(name: "Alice") {
    name
    accounts {
      currency
      balance
      available
      transactions { amount createdAt }
    }
    monthlyStats { month income expense count }
  }
}
```

The same query works for `Bob` and `Charlie`. Balances use completed
transactions. Top-level held debits lower the available amount. Monthly
periods use UTC calendar months.

## Mutations

```graphql
mutation { deposit(accountId: 101, amount: 25.50) { transactionId status } }
mutation { withdraw(accountId: 101, amount: 5.25) { transactionId status } }
mutation { transfer(fromAccountId: 101, toAccountId: 102, amount: 10) { transactionId status } }
```

Amounts must be positive with at most two decimal places. Transfers require
matching currencies. PostgreSQL row locks serialize balance-changing writes
across both replicas.

## Health

`GET /healthz` returns HTTP 204 when PostgreSQL is reachable.

## Seed query results

These are the responses returned by the query above after the seed
migrations were applied.

### Alice

```json
{"data":{"user":{"name":"Alice","accounts":[{"currency":"USD","balance":5723.68,"available":5273.01,"transactions":[{"amount":9.97,"createdAt":"2026-12-01T08:00:00Z"},{"amount":500,"createdAt":"2026-03-20T12:00:00Z"},{"amount":2500.1,"createdAt":"2026-03-12T09:00:00Z"},{"amount":64.5,"createdAt":"2026-03-07T10:00:00Z"},{"amount":100,"createdAt":"2026-02-28T22:00:00Z"},{"amount":1100,"createdAt":"2026-02-20T12:00:00Z"},{"amount":75.25,"createdAt":"2026-02-15T10:00:00Z"},{"amount":33.33,"createdAt":"2026-02-12T10:00:00Z"},{"amount":33.33,"createdAt":"2026-02-11T10:00:00Z"},{"amount":33.33,"createdAt":"2026-02-10T10:00:00Z"},{"amount":49.99,"createdAt":"2026-02-03T11:00:00Z"},{"amount":12.34,"createdAt":"2026-02-01T04:30:00Z"},{"amount":0.3,"createdAt":"2026-02-01T00:00:00Z"},{"amount":20,"createdAt":"2026-01-31T23:59:59.999Z"},{"amount":50,"createdAt":"2026-01-25T11:00:00Z"},{"amount":199.99,"createdAt":"2026-01-20T14:00:00Z"},{"amount":2500.1,"createdAt":"2026-01-15T09:00:00Z"},{"amount":1000,"createdAt":"2026-01-10T12:00:00Z"},{"amount":45.67,"createdAt":"2026-01-06T03:00:00Z"},{"amount":0.2,"createdAt":"2026-01-02T10:05:00Z"},{"amount":0.1,"createdAt":"2026-01-02T10:00:00Z"},{"amount":2500.1,"createdAt":"2025-12-15T09:00:00Z"}]},{"currency":"USD","balance":501.23,"available":301.23,"transactions":[{"amount":500,"createdAt":"2026-03-20T12:00:00Z"},{"amount":1.23,"createdAt":"2026-02-01T00:00:01Z"},{"amount":1000,"createdAt":"2026-01-10T12:00:00Z"}]},{"currency":"EUR","balance":972.62,"available":972.62,"transactions":[{"amount":0.1,"createdAt":"2026-03-26T10:00:00Z"},{"amount":0.7,"createdAt":"2026-03-25T10:00:00Z"},{"amount":19.99,"createdAt":"2026-03-03T10:00:00Z"},{"amount":19.99,"createdAt":"2026-02-24T10:00:00Z"},{"amount":19.99,"createdAt":"2026-02-23T10:00:00Z"},{"amount":19.99,"createdAt":"2026-02-22T10:00:00Z"},{"amount":1012,"createdAt":"2026-02-20T12:00:00Z"}]},{"currency":"GBP","balance":0,"available":0,"transactions":[]}],"monthlyStats":[{"count":1,"expense":0,"income":2500.1,"month":"2025-12"},{"count":1,"expense":9.97,"income":0,"month":"2026-12"},{"count":7,"expense":564.6,"income":3020.79,"month":"2026-03"},{"count":14,"expense":1272.3,"income":1238.77,"month":"2026-02"},{"count":9,"expense":1265.66,"income":3550.4,"month":"2026-01"}]}}}
```

### Bob

```json
{"data":{"user":{"name":"Bob","accounts":[{"currency":"USD","balance":620.57,"available":560.57,"transactions":[{"amount":400,"createdAt":"2026-04-20T10:00:00Z"},{"amount":400,"createdAt":"2026-04-05T10:00:00Z"},{"amount":10,"createdAt":"2026-03-19T10:00:00Z"},{"amount":0.1,"createdAt":"2026-03-17T10:00:00Z"},{"amount":0.1,"createdAt":"2026-03-16T10:00:00Z"},{"amount":0.1,"createdAt":"2026-03-15T10:00:00Z"},{"amount":400,"createdAt":"2026-03-10T10:00:00Z"},{"amount":88.88,"createdAt":"2026-03-01T07:59:59.999Z"},{"amount":500,"createdAt":"2026-02-18T12:00:00Z"},{"amount":75.25,"createdAt":"2026-02-15T10:00:00Z"},{"amount":125,"createdAt":"2026-02-02T10:00:00Z"},{"amount":250,"createdAt":"2026-01-20T10:00:00Z"},{"amount":1800,"createdAt":"2026-01-15T09:00:00Z"}]},{"currency":"EUR","balance":309.4,"available":309.4,"transactions":[{"amount":0.1,"createdAt":"2026-03-26T10:00:00Z"},{"amount":0.7,"createdAt":"2026-03-25T10:00:00Z"},{"amount":50,"createdAt":"2026-03-01T10:00:00Z"},{"amount":200,"createdAt":"2026-02-19T10:00:00Z"},{"amount":460,"createdAt":"2026-02-18T12:00:00Z"}]},{"currency":"EUR","balance":150,"available":116.67,"transactions":[{"amount":50,"createdAt":"2026-03-01T10:00:00Z"},{"amount":200,"createdAt":"2026-02-19T10:00:00Z"}]}],"monthlyStats":[{"count":6,"expense":775.25,"income":785,"month":"2026-02"},{"count":2,"expense":250,"income":1800,"month":"2026-01"},{"count":2,"expense":400,"income":400,"month":"2026-04"},{"count":10,"expense":539.88,"income":60.1,"month":"2026-03"}]}}}
```

### Charlie

```json
{"data":{"user":{"name":"Charlie","accounts":[{"currency":"USD","balance":1047.23,"available":927.23,"transactions":[{"amount":120,"createdAt":"2026-03-02T10:00:00Z"},{"amount":120,"createdAt":"2026-02-06T10:00:00Z"},{"amount":125,"createdAt":"2026-02-02T10:00:00Z"},{"amount":77.77,"createdAt":"2026-01-22T10:00:00Z"},{"amount":250,"createdAt":"2026-01-20T10:00:00Z"},{"amount":1000,"createdAt":"2026-01-01T01:00:00Z"}]},{"currency":"GBP","balance":0,"available":0,"transactions":[]}],"monthlyStats":[{"count":1,"expense":0,"income":120,"month":"2026-03"},{"count":2,"expense":245,"income":0,"month":"2026-02"},{"count":3,"expense":77.77,"income":1250,"month":"2026-01"}]}}}
```

## Mutation smoke check

Deposit, withdrawal, and transfer each returned `COMPLETED`. Transaction IDs
were 71, 72, and 73. A fourth completed transfer (ID 74) returned the test
amount to the source account, restoring the original balances. The check used
Acme Payroll account 701 and Corner Store account 801, so the Alice, Bob, and
Charlie query results above remain unchanged.
