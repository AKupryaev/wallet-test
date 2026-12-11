# Decisions

## Go HTTP service

The API uses `graphql-go/graphql` over Go's standard HTTP server. This keeps
the deployed service small and avoids a framework dependency for a compact
GraphQL API.

## Ledger and concurrency

Amounts remain `DOUBLE PRECISION` to match the supplied schema and fixture.
Calculations round to cents. Writes lock affected account rows in ascending
ID order inside serializable transactions, preventing concurrent replicas
from overspending the same balance.

## Balances and statistics

Completed ledger rows define the balance. A top-level held debit reduces the
available amount until it is completed or failed. Monthly values are grouped
by UTC calendar month. Since the API's requested monthlyStats shape has no
currency field, values from different currencies are reported as nominal
amounts without conversion.

## Migrations and replicas

The application applies ordered SQL files at startup while holding a
PostgreSQL advisory lock. The lock makes simultaneous startup safe without a
separate migration container. Nginx distributes requests over two Go service
containers, and the PostgreSQL ledger remains the shared source of truth.

## Container image

Docker builds a static Go binary in a builder stage and copies it with SQL
migrations into a small Alpine runtime image. The process runs as an
unprivileged user.
