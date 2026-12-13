# School Money backend

### How to run?

```sh
cp config/config.example.yaml config/config.local.yaml
docker compose up --build
```

- API: http://localhost:8080
- Swagger UI: http://localhost:8080/swagger/index.html
- S3 (SeaweedFS): http://localhost:8333

### File storage

SeaweedFS starts with two buckets: `uploads` is private and its objects expire 15 minutes after they are written; `avatars` can be read by anyone, but only the backend can write to it. The backend's S3 credentials and the access rules are in `seaweedfs/s3.json`.

### Admin account

On startup the server makes sure the account from the `admin` section of `config/config.local.yaml` exists and has the `admin` role. The startup fails if that section is missing or incomplete. The password is only used when the account is first created; changing it in the config later has no effect.

### Authentication

Login and signup set an `access_token` cookie (short-lived) and a `refresh_token` cookie. Protected endpoints such as `GET /me` return `401` when the access token is missing or expired; call `POST /auth/refresh` and retry.

### Ledger

Money is kept in accounts (`internal/database/ledger`). Amounts are whole grosze stored as `int64`, and every account has a fictional Polish IBAN. An account doesn't know who owns it: a wallet or a fundraiser stores its account ID.

Money only moves through `Transfer`, `Deposit` and `Withdraw`, and every movement is saved as a row in `transfers`. `Transfer` moves money between two accounts. `Deposit` adds money to one account (a top-up) and `Withdraw` takes it out of one (a payment or a payout). A deposit's row has no source account and a withdrawal's has no destination. Every movement locks the accounts it touches and fails with `ErrInsufficientFunds` instead of overdrawing; the database also rejects negative balances. An account's balance always equals the money it received minus the money it sent.

To move money together with other writes, use the ledger inside your transaction: `db.Transaction(func(tx *gorm.DB) error { l := ledger.New(tx); ... })`. If the transaction rolls back, its transfers roll back too. A transfer that fails inside it is undone on its own (it runs in a savepoint), so the transaction can carry on.

### Tests

```sh
go test ./...
```

Database tests start a `postgres:18` container with testcontainers, so Docker must be running. `go test -short ./...` skips them.
