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
