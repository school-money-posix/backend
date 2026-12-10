# School Money backend

### How to run?

```sh
cp config/config.example.yaml config/config.local.yaml
docker compose up --build
```

- API: http://localhost:8080
- Swagger UI: http://localhost:8080/swagger/index.html

### Admin account

On startup the server makes sure the account from the `admin` section of `config/config.local.yaml` exists and has the `admin` role. The startup fails if that section is missing or incomplete. The password is only used when the account is first created; changing it in the config later has no effect.

### Authentication

Login and signup set an `access_token` cookie (short-lived) and a `refresh_token` cookie. Protected endpoints such as `GET /me` return `401` when the access token is missing or expired; call `POST /auth/refresh` and retry.
